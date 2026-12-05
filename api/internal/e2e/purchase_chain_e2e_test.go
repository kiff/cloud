package e2e

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/testdb"
)

// An owner-approved purchase runs its whole chain on this code: the pay is
// held, the owner's phone signs its case's purchase line, and the retried
// pay is executed from the case: leased, the card made on planque's relay
// under KIFF's case-minted permit, recorded, and the case's pay sent under
// its own permit, which planque's stand-in answers submitted. The taf's own
// pay is never sent, and each case permit is minted once.
//
// It runs with planque's v1 checkout block and with v2 (KIFF_CHECKOUT_V2_ONLY
// on): either way the case's pay permit signs the case's own total and
// currency as the pins planque pays against.
func TestAnOwnerApprovedPurchaseRunsItsChain(t *testing.T) {
	for _, v2 := range []bool{false, true} {
		name := "v1"
		if v2 {
			name = "v2"
		}
		t.Run(name, func(t *testing.T) { ownerApprovedChain(t, v2) })
	}
}

func ownerApprovedChain(t *testing.T, v2 bool) {
	if os.Getenv("KIFF_E2E") != "1" {
		t.Skip("set KIFF_E2E=1 (and KIFF_TEST_POSTGRES_URL) to run the end-to-end test")
	}
	dbURL := testdb.URL(t)
	if dbURL == "" {
		t.Skip("set " + testdb.EnvVar)
	}
	ctx := context.Background()
	root, _ := filepath.Abs("../../..")
	bins := t.TempDir()
	apiBin := build(t, bins, filepath.Join(root, "api"), "cmd/api", "-tags", "e2e")
	gwBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/gateway")
	toolBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/testtool")
	pool, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)

	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	priv, _ := x509.MarshalPKCS8PrivateKey(k)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	relay := freeAddr(t)
	toolArgs := []string{"-addr", relay, "-checkout-key", base64.RawURLEncoding.EncodeToString(priv), "-tenant", tenantID}
	v2Only := "off"
	if v2 {
		toolArgs, v2Only = append(toolArgs, "-checkout-v2"), "on"
	}
	start(t, toolBin, nil, "http://"+relay+"/calls", toolArgs...)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text", "KIFF_CHECKOUT_V2_ONLY=" + v2Only,
		"KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID, "KIFF_PURCHASE_ACCOUNTS=" + tenantID + "=platform", "KIFF_PURCHASE_CARD_FILL=test", "KIFF_K4_TENANTS=" + tenantID, "KIFF_E2E_PLANQUE_STEP_KEY=" + base64.RawURLEncoding.EncodeToString(pub)}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text", "KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_e2e", "roles": []string{"gateway_agent"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "pay_relay", "url": relayURL, "tool": "browse_pay",
		"mode": "verify", "audience": relayURL, "idempotency_argument": "planque_op", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's pay: %d %v", code, out)
	}
	// The same pay connected sealed, by the owner: no relay, no permit.
	ownerKey := key(map[string]any{"label": "owner", "roles": []string{"admin"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, map[string]any{"name": "pay_direct", "url": "http://" + relay + "/", "tool": "browse_pay"}); code != http.StatusCreated {
		t.Fatalf("connect the sealed pay: %d %v", code, out)
	}
	// The owner decides each purchase on the phone, on either connection.
	rule := map[string]any{"mode": "ask_each_time", "currency": "EUR",
		"per_purchase": 5000, "per_day": 20000, "purchases_per_hour": 3, "purchases_per_day": 10, "deliver_to": map[string]any{"name": "E2E", "line1": "1 rue Test", "postal_code": "75001", "city": "Paris", "country": "FR"}, "categories": []string{"stationery_stores_office_and_school_supply_stores"}}
	card := map[string]any{"id": "card-e2e-ask", "subject": "agt_e2e", "domain": "gateway",
		"grants": []map[string]any{{"action": "pay_relay", "opens": []map[string]any{{"class": "money"}}, "purchase": rule},
			{"action": "pay_direct", "opens": []map[string]any{{"class": "money"}}, "purchase": rule}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	// The owner's phone: a device sign-in bound to its key, approved in the
	// browser session.
	phoneKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	phonePub, _ := x509.MarshalPKIXPublicKey(&phoneKey.PublicKey)
	// Its approval key, behind Face ID on a real phone: what signs an answer.
	approvalKey, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	approvalPub, _ := x509.MarshalPKIXPublicKey(&approvalKey.PublicKey)
	code, started := call(t, http.MethodPost, api+"/v1/auth/device/start", "", map[string]any{"public_key": base64.StdEncoding.EncodeToString(phonePub),
		"approval_public_key": base64.StdEncoding.EncodeToString(approvalPub), "device_name": "E2E phone", "platform": "ios", "kind": "iphone"})
	if code != http.StatusOK {
		t.Fatalf("device start: %d %v", code, started)
	}
	if code, out := call(t, http.MethodPost, api+"/v1/auth/device/approve", owner, map[string]any{"user_code": started["user_code"]}); code != http.StatusOK {
		t.Fatalf("device approve: %d %v", code, out)
	}
	code, tok := call(t, http.MethodPost, api+"/v1/auth/device/token", "", map[string]any{"device_code": started["device_code"]})
	phone, _ := tok["access_token"].(string)
	if code != http.StatusOK || phone == "" {
		t.Fatalf("device token: %d %v", code, tok)
	}

	payOn := func(tool, op string) (map[string]any, string) {
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{"url": "https://shop.example/checkout", "ref": "c7", "kiff_operation_id": op}}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("pay: %d %v", code, out)
		}
		var texts []string
		for _, c := range res["content"].([]any) {
			texts = append(texts, fmt.Sprint(c.(map[string]any)["text"]))
		}
		return res, strings.Join(texts, " | ")
	}
	pay := func(op string) (map[string]any, string) { return payOn("pay_relay", op) }
	counts := func() map[string]float64 {
		resp, err := http.Get("http://" + relay + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c map[string]float64
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c
	}

	// The sealed pay can't be a purchase case: refused before anything is
	// decided, held or sent; no case, no card, nothing reaches the shop.
	if res, text := payOn("pay_direct", "op-direct"); res["isError"] != true || !strings.Contains(text, "relay") {
		t.Fatalf("the sealed pay: %v %s", res, text)
	}
	if c := counts(); c["calls"] != 0 || c["cards"] != 0 || c["purchases"] != 0 {
		t.Fatalf("the sealed pay reached planque: %v", c)
	}
	var opened int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM purchase.cases WHERE tenant_id = $1`, tenantID).Scan(&opened)
	if opened != 0 {
		t.Fatalf("the sealed pay opened %d cases", opened)
	}

	// Held for the owner.
	if _, text := pay("op-buy"); !strings.Contains(strings.ToLower(text), "held") && !strings.Contains(strings.ToLower(text), "owner") {
		t.Fatalf("the pay wasn't held: %s", text)
	}
	var caseID, digest string
	var version int
	if err := pool.QueryRow(ctx, `SELECT case_id, version, digest FROM purchase.cases WHERE tenant_id = $1 AND state = 'held'`, tenantID).Scan(&caseID, &version, &digest); err != nil {
		t.Fatalf("the held case: %v", err)
	}
	code, held := call(t, http.MethodGet, api+"/v1/me/card-exceptions?status=held", owner, nil)
	items, _ := held["exceptions"].([]any)
	if code != http.StatusOK || len(items) != 1 {
		t.Fatalf("the hold: %d %v", code, held)
	}
	exc := items[0].(map[string]any)
	excID := exc["id"].(string)
	av := 0
	if v, ok := exc["accounting_version"].(float64); ok {
		av = int(v)
	}
	// The phone signs the case's purchase line.
	a := auth.Answer{TenantID: tenantID, ExceptionID: excID, Answer: "approve-once", AccountingVersion: av,
		SignedAt: time.Now().UTC().Format(time.RFC3339), Purchase: purchase.AnswerLine(caseID, version, digest)}
	sum := sha256.Sum256(a.Message())
	sig, _ := ecdsa.SignASN1(rand.Reader, approvalKey, sum[:])
	if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+excID+"/approve-once", phone,
		map[string]any{"signature": map[string]any{"signed_at": a.SignedAt, "value": base64.StdEncoding.EncodeToString(sig)}}); code != http.StatusOK {
		t.Fatalf("the phone's approval: %d %v", code, out)
	}

	// The retried pay is executed from its case.
	res, text := pay("op-buy")
	if isErr, _ := res["isError"].(bool); isErr || !strings.Contains(text, "Submitted") {
		t.Fatalf("the approved pay: %v %s", res, text)
	}
	c := counts()
	if c["cards"] != 1 || c["purchases"] != 1 || c["calls"] != 2 {
		t.Fatalf("planque got %v: want one describe, one card, one case pay", c)
	}
	var state, assignment string
	_ = pool.QueryRow(ctx, `SELECT state, pay_assignment FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2`, tenantID, caseID).Scan(&state, &assignment)
	if state != "executing" || !strings.HasPrefix(assignment, "as_e2e_") {
		t.Fatalf("the case: %s, assignment %q", state, assignment)
	}
	// Asked again for the pay, the case's own agent gets the same permit, and
	// no second pay is sent.
	holder := res["_meta"].(map[string]any)["dev.kiff/call"].(map[string]any)["invocation"].(string)
	var kept string
	_ = pool.QueryRow(ctx, `SELECT permit FROM purchase.minted WHERE tenant_id = $1 AND op = $2`, tenantID, holder+":pay").Scan(&kept)
	code, again := call(t, http.MethodPost, api+"/v1/purchases/"+caseID+"/pay", agentKey, map[string]any{"version": version, "holder": holder})
	if code != http.StatusOK || kept == "" || again["permit"] != kept {
		t.Fatalf("the pay asked again: %d, same permit %v", code, again["permit"] == kept)
	}
	if c := counts(); c["purchases"] != 1 {
		t.Fatalf("a second pay was sent: %v", c)
	}
	// Each case permit once, under its own op; the opening pay got none.
	var cards, pays, others int
	_ = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE op LIKE '%:card'), count(*) FILTER (WHERE op LIKE '%:pay'),
		count(*) FILTER (WHERE op NOT LIKE '%:card' AND op NOT LIKE '%:pay' AND op NOT LIKE '%:describe') FROM cloud_meta.permit_bindings
		WHERE tenant_id = $1 AND permit_jti IS NOT NULL`, tenantID).Scan(&cards, &pays, &others)
	if cards != 1 || pays != 1 || others != 0 {
		t.Fatalf("the permits: %d card, %d pay, %d others", cards, pays, others)
	}
	// The case's pay permit signs the case's own total and currency.
	var total int64
	var currency, pins string
	_ = pool.QueryRow(ctx, `SELECT (body->'price'->>'total')::bigint, currency FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2`, tenantID, caseID).Scan(&total, &currency)
	_ = pool.QueryRow(ctx, `SELECT pins FROM cloud_meta.permit_bindings WHERE tenant_id = $1 AND op = $2`, tenantID, holder+":pay").Scan(&pins)
	if want := fmt.Sprintf(`[{"path":"checkout_currency","value":%q},{"path":"checkout_total_minor","value":"%d"}]`, currency, total); total <= 0 || pins != want {
		t.Fatalf("the pay's pins: %s, want %s", pins, want)
	}
}
