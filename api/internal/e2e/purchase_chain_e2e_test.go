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
	"github.com/kiff/cloud/api/internal/words"
)

// noMail has the API ready to send email, as it must be before a Card pays by itself: the key is nobody's, and these people
// have no address it could look up, so nothing is sent.
const noMail = "RESEND_API_KEY=re_e2e_no_mail"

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
		"KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID, "KIFF_PURCHASE_ACCOUNTS=" + tenantID + "=platform", "KIFF_PURCHASE_CARD_FILL=test", "KIFF_CARD_PAYS_TENANTS=" + tenantID, "KIFF_CARD_PAYS_DAY=EUR:25000:100000", noMail, "KIFF_E2E_PLANQUE_STEP_KEY=" + base64.RawURLEncoding.EncodeToString(pub)}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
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
	// Its profile is the browser's, as KIFF keeps it: the pay asks each call, but for one its Card buys by itself.
	raw, err := os.ReadFile(filepath.Join(root, "api", "internal", "profile", "testdata", "valid", "browser-pay-by-its-card.json"))
	if err != nil {
		t.Fatal(err)
	}
	profiled := strings.ReplaceAll(string(raw), `"browse_pay"`, `"pay_relay"`)
	if !strings.Contains(profiled, `"pay_relay"`) || !strings.Contains(profiled, `"ask_each_call": true`) {
		t.Fatal("the browser's profile doesn't ask for each pay any more")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO gateway.profiles (tenant_id, revision, profile, profile_sha256, words_sha256, device_id, signed_at, created_by)
		SELECT $1, coalesce(max(revision), 0) + 1, $2, 'p', 'w', 'd', now(), 'owner' FROM gateway.profiles WHERE tenant_id = $1`, tenantID, profiled); err != nil {
		t.Fatalf("the profile: %v", err)
	}
	if tag, err := pool.Exec(ctx, `UPDATE gateway.tools SET profile_revision = (SELECT max(revision) FROM gateway.profiles WHERE tenant_id = $1)
		WHERE tenant_id = $1 AND name = 'pay_relay'`, tenantID); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("point the pay at its profile: %v %v", tag, err)
	}
	// The owner decides each purchase on the phone, on either connection.
	rule := map[string]any{"mode": "ask_each_time", "currency": "EUR",
		"per_purchase": 5000, "per_day": 20000, "purchases_per_hour": 3, "purchases_per_day": 10, "deliver_to": map[string]any{"name": "E2E", "line1": "1 rue Test", "postal_code": "75001", "city": "Paris", "country": "FR"}, "categories": []string{"stationery_stores_office_and_school_supply_stores"}, "ways": []string{"shop_system", "card_on_page"}}
	card := map[string]any{"id": "card-e2e-ask", "subject": "agt_e2e", "domain": "gateway",
		"grants": []map[string]any{{"action": "pay_relay", "opens": []map[string]any{{"class": "money"}}, "purchase": rule},
			{"action": "pay_direct", "opens": []map[string]any{{"class": "money"}}, "purchase": rule}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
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

	checkoutAt, inRun := "https://shop.example/checkout", ""
	payAt := func(tool, ref, op string) (map[string]any, string) {
		code, out := callInRun(t, http.MethodPost, gw+"/mcp", agentKey, inRun, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{"url": checkoutAt, "ref": ref, "kiff_operation_id": op}}})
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
	payOn := func(tool, op string) (map[string]any, string) { return payAt(tool, "c7", op) }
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
	answered := func(excID, answer, caseID string, version, accounting int, digest string) {
		t.Helper()
		a := auth.Answer{TenantID: tenantID, ExceptionID: excID, Answer: answer, AccountingVersion: accounting,
			SignedAt: time.Now().UTC().Format(time.RFC3339), Purchase: purchase.AnswerLine(caseID, version, digest)}
		// A yes is its approval key's; a no takes nothing on, and is its device key's.
		key := phoneKey
		if answer == "approve-once" {
			key = approvalKey
		}
		sum := sha256.Sum256(a.Message())
		sig, _ := ecdsa.SignASN1(rand.Reader, key, sum[:])
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+excID+"/"+answer, phone,
			map[string]any{"signature": map[string]any{"signed_at": a.SignedAt, "value": base64.StdEncoding.EncodeToString(sig)}}); code != http.StatusOK {
			t.Fatalf("the phone's %s: %d %v", answer, code, out)
		}
	}
	answered(excID, "approve-once", caseID, version, av, digest)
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
	// Its person reads one row for it, and none for KIFF's own look at the checkout before it.
	code, activity := call(t, http.MethodGet, api+"/v1/me/activity", owner, nil)
	var listed []string
	list, _ := activity["calls"].([]any)
	for _, c := range list {
		if row, _ := c.(map[string]any); row["action_name"] == "pay_relay" {
			listed = append(listed, fmt.Sprint(row["proposal_id"]))
		}
	}
	if code != http.StatusOK || len(listed) != 1 || listed[0] != holder {
		t.Fatalf("the pay in Activity: %d %v, want %s alone", code, listed, holder)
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

	// From here the Card buys by itself up to its figure, at a shop its owner has bought from. Until the bank charged that first
	// purchase the shop isn't known, so the next one still asks.
	up := map[string]any{"mode": "asks_above", "currency": "EUR", "alone_up_to": 5000, "per_month": 20000, "ways": rule["ways"], "deliver_to": rule["deliver_to"], "categories": rule["categories"]}
	alone := map[string]any{"id": "card-e2e-ask", "subject": "agt_e2e", "domain": "gateway",
		"grants":     []map[string]any{{"action": "pay_relay", "opens": []map[string]any{{"class": "money"}}, "purchase": up}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, alone); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("a Card that buys alone up to its figure: %d %v", code, out)
	}
	// Each is an order of its own: the same call again, while its question waits, is that one question.
	decidedBy := func(op string) (string, string) {
		// The shop's checkout holds the same things each time, so the one before is known to have ended.
		if _, err := pool.Exec(ctx, `UPDATE purchase.cases SET state = 'done' WHERE tenant_id = $1 AND state = 'executing'`, tenantID); err != nil {
			t.Fatal(err)
		}
		res, text := payAt("pay_relay", op, op)
		meta, _ := res["_meta"].(map[string]any)["dev.kiff/call"].(map[string]any)
		var by, state string
		_ = pool.QueryRow(ctx, `SELECT coalesce(decided->>'decided_by', ''), state FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2`,
			tenantID, purchase.CaseIDFor(tenantID, fmt.Sprint(meta["invocation"]))).Scan(&by, &state)
		return by + " " + state, text
	}
	if by, text := decidedBy("op-new-shop"); by != " held" {
		t.Fatalf("a shop nobody was charged by yet: %q %s", by, text)
	}
	// Its person is asked about that order, with its amount, and never about a call whose amount nobody read.
	asked := func(when string) {
		t.Helper()
		var exc string
		if err := pool.QueryRow(ctx, `SELECT exception_id FROM purchase.cases WHERE tenant_id = $1 AND state = 'held' ORDER BY created_at DESC LIMIT 1`, tenantID).Scan(&exc); err != nil || exc == "" {
			t.Fatalf("%s: its hold isn't joined to its order: %q %v", when, exc, err)
		}
		code, v := call(t, http.MethodGet, api+"/v1/me/card-exceptions/"+exc, owner, nil)
		p, _ := v["purchase"].(map[string]any)
		w, _ := p["words"].(map[string]any)
		if lines, _ := w["lines"].([]any); code != http.StatusOK || w["total"] != purchase.Money(total, currency) || w["title"] == "" || w["delivery"] == "" || len(lines) == 0 {
			t.Fatalf("%s: what its person reads: %d %v", when, code, v)
		}
		breaches, _ := v["breaches"].([]any)
		if len(breaches) == 0 || breaches[0].(map[string]any)["owner_ask"] != "purchase" {
			t.Errorf("%s: it asks as a purchase: %v", when, v["breaches"])
		}
	}
	asked("a shop nobody was charged by yet")
	if _, err := pool.Exec(ctx, `UPDATE purchase.cases SET state = 'done', outcome = 'ordered', approved_once = true WHERE tenant_id = $1 AND case_id = $2`, tenantID, caseID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO purchase.card_events (event_id, tenant_id, case_id, version, card, kind, authorization_id, amount, at)
		VALUES ('evt_' || $2, $1, $2, $3, 'ic_e2e', 'capture', 'iauth_e2e', $4, now())`, tenantID, caseID, version, total); err != nil {
		t.Fatal(err)
	}
	before := counts()
	if by, text := decidedBy("op-alone"); by != "card_limits executing" || !strings.Contains(text, "Submitted") {
		t.Fatalf("a purchase the Card decides: %q %s", by, text)
	}
	if c := counts(); c["cards"] != before["cards"]+1 || c["purchases"] != before["purchases"]+1 {
		t.Fatalf("planque got %v after %v: want one card and one case pay more", c, before)
	}
	// Both its permits say who decided, and name no approval.
	rows, err := pool.Query(ctx, `SELECT m.permit FROM purchase.minted m JOIN purchase.cases k ON k.tenant_id = m.tenant_id AND m.op IN (k.lease_holder || ':card', k.lease_holder || ':pay')
		WHERE m.tenant_id = $1 AND k.decided->>'decided_by' = 'card_limits'`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	said := 0
	for rows.Next() {
		var tok string
		if err := rows.Scan(&tok); err != nil {
			t.Fatal(err)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(strings.Split(tok, ".")[1])
		if !strings.Contains(string(raw), `"decided_by":"card_limits"`) || strings.Contains(string(raw), `"approval"`) {
			t.Errorf("a permit of it: %s", raw)
		}
		said++
	}
	if said != 2 {
		t.Fatalf("%d permits of it, want its card's and its pay's", said)
	}
	// Past a figure of its Card it asks, for one purchase and then for the week: with the same order drawn, and its amount.
	signed := func(aloneUpTo, perWeek int64) {
		t.Helper()
		up["alone_up_to"], up["per_week"] = aloneUpTo, perWeek
		if code, out := issueCard(t, api, owner, tenantID, alone); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("a Card that buys alone up to %d, %d a week: %d %v", aloneUpTo, perWeek, code, out)
		}
	}
	signed(total-1, 20000)
	if by, text := decidedBy("op-above"); by != " held" {
		t.Fatalf("above its figure: %q %s", by, text)
	}
	asked("above its figure")
	// Its owner answers later than the checkout's read holds. The read is kept with the call; here it's moved an hour back. Until
	// they answer it waits on; a no is told as a no; and a yes reads the checkout again, and buys. None is refused as a read that
	// went wrong.
	late := func(op string) {
		t.Helper()
		if tag, err := pool.Exec(ctx, `UPDATE gateway.invocations SET checkout_block = jsonb_set(jsonb_set(checkout_block::jsonb, '{block,read_at}', to_jsonb($2::text)), '{block,expires}', to_jsonb($2::text))::text
			WHERE tenant_id = $1 AND operation_id = $3 AND checkout_block IS NOT NULL`, tenantID, time.Now().Add(-time.Hour).UTC().Format(time.RFC3339), op); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("%s: its checkout's read, an hour back: %v %v", op, tag, err)
		}
	}
	say := func(op, answer string) {
		t.Helper()
		var id, exc, digest string
		var version int
		if err := pool.QueryRow(ctx, `SELECT case_id, exception_id, version, digest FROM purchase.cases WHERE tenant_id = $1 AND state = 'held' ORDER BY created_at DESC LIMIT 1`, tenantID).Scan(&id, &exc, &version, &digest); err != nil {
			t.Fatalf("%s: its case: %v", op, err)
		}
		_, v := call(t, http.MethodGet, api+"/v1/me/card-exceptions/"+exc, owner, nil)
		accounting, _ := v["accounting_version"].(float64)
		answered(exc, answer, id, version, int(accounting), digest)
	}
	late("op-above")
	if by, text := decidedBy("op-above"); by != " held" || !strings.Contains(text, "HELD") {
		t.Fatalf("asked an hour ago, and not answered: %q %s", by, text)
	}
	say("op-above", "reject")
	if _, text := decidedBy("op-above"); !strings.Contains(text, "rejected") || strings.Contains(text, "checkout") {
		t.Fatalf("a no an hour later: %s", text)
	}
	signed(total, 2*total-1)
	if by, text := decidedBy("op-week"); by != " held" {
		t.Fatalf("past its week: %q %s", by, text)
	}
	asked("past its week")
	late("op-week")
	say("op-week", "approve-once")
	if by, text := decidedBy("op-week"); by != "owner executing" || !strings.Contains(text, "Submitted") {
		t.Fatalf("a yes an hour later: %q %s", by, text)
	}
	signed(5000, 20000)
	// Under its figure, and the answer to the one before was lost: 25 hours later the same things wait, unsent, for their owner's
	// word of that one. It's asked in its own place, with the shop and what it came to, and the second can't be approved by itself.
	for _, said := range []struct {
		happened bool
		by       string
	}{{true, ""}, {false, "card_limits executing"}} {
		first, second := fmt.Sprintf("op-lost-%v", said.happened), fmt.Sprintf("op-again-%v", said.happened)
		if by, text := decidedBy(first); by != "card_limits executing" {
			t.Fatalf("%s: %q %s", first, by, text)
		}
		checkoutAt = "https://shop.example/checkouts/" + second // the shop gives each cart an address of its own
		if _, text := payAt("pay_relay", second, second+"-early"); !strings.Contains(text, "was just made") {
			t.Fatalf("a minute later: %s", text)
		}
		if tag, err := pool.Exec(ctx, `UPDATE purchase.cases SET state = 'unknown', outcome = 'unknown', updated_at = now() - interval '25 hours' WHERE tenant_id = $1 AND state = 'executing'`, tenantID); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("its answer, lost: %v %v", tag, err)
		}
		before := counts()
		if by, text := decidedBy(second); by != " held" || !strings.Contains(text, "HELD") {
			t.Fatalf("the same again, while the first isn't known: %q %s", by, text)
		}
		_, out := call(t, http.MethodGet, api+"/v1/me/did-this-happen", owner, nil)
		asks, _ := out["calls"].([]any)
		if len(asks) != 1 {
			t.Fatalf("what its owner is asked: %v", out)
		}
		ask, _ := asks[0].(map[string]any)
		if ask["amount"] != float64(total) || ask["vendor"] == "" || ask["waits_by"] != "agt_e2e" {
			t.Errorf("the question: %v", ask)
		}
		for again := range 2 {
			if again > 0 {
				time.Sleep(1100 * time.Millisecond) // signed in the same second it's the same request
			}
			if code, out := approved(t, api, owner, tenantID, "/v1/me/did-this-happen/"+fmt.Sprint(ask["proposal"]), map[string]any{"happened": said.happened}); code != http.StatusOK {
				t.Fatalf("its owner's word: %d %v", code, out)
			}
		}
		by, text := decidedBy(second)
		if c := counts(); said.happened && (c["purchases"] != before["purchases"] || !strings.Contains(text, "the first one went through")) ||
			!said.happened && (c["purchases"] != before["purchases"]+1 || by != said.by) {
			t.Fatalf("after %v: %q %s, planque got %v after %v", said.happened, by, text, c, before)
		}
		if said.happened {
			continue
		}
		// The one that's bought now tells the connection server so: the first one's own call, and that nothing was ordered.
		var tok string
		if err := pool.QueryRow(ctx, `SELECT m.permit FROM purchase.minted m JOIN purchase.cases k ON k.tenant_id = m.tenant_id AND m.op = k.lease_holder || ':pay'
			WHERE m.tenant_id = $1 AND k.state = 'executing'`, tenantID).Scan(&tok); err != nil {
			t.Fatal(err)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(strings.Split(tok, ".")[1])
		if want := fmt.Sprintf(`"settled_pays":[{"op":%q,"outcome":"not_ordered"}]`, ask["proposal"]); !strings.Contains(string(raw), want) {
			t.Errorf("the pay's permit: %s, want %s", raw, want)
		}
	}
	// What was asked for once is bought once by itself: in one run the same things ask the second time, with a reason of its own to
	// the taf and to its person, inside the figure too. A later run is another request.
	up["per_month"] = 100000
	signed(5000, 100000)
	inRun = "run_e2e_1"
	if by, text := decidedBy("op-run-first"); by != "card_limits executing" {
		t.Fatalf("the first of a run: %q %s", by, text)
	}
	if by, text := decidedBy("op-run-second"); by != " held" || !strings.Contains(text, "another purchase of this run") {
		t.Fatalf("the same again in one run: %q %s", by, text)
	}
	asked("the same again in one run")
	var second string
	if err := pool.QueryRow(ctx, `SELECT exception_id FROM purchase.cases WHERE tenant_id = $1 AND state = 'held' ORDER BY created_at DESC LIMIT 1`, tenantID).Scan(&second); err != nil {
		t.Fatal(err)
	}
	_, v := call(t, http.MethodGet, api+"/v1/me/card-exceptions/"+second, owner, nil)
	order, _ := v["purchase"].(map[string]any)
	orderSays, _ := order["words"].(map[string]any)
	if want := words.Of(words.EN).HoldReasonAgain; orderSays["reason"] != want {
		t.Errorf("why its person is asked: %v, want %q", orderSays["reason"], want)
	}
	inRun = "run_e2e_2"
	if by, text := decidedBy("op-run-later"); by != "card_limits executing" {
		t.Fatalf("in a later run: %q %s", by, text)
	}
	// The Card ends, and its terms stand on another: what it bought counts there, for a purchase that KIFF decides and for its month.
	var bought int64
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(used), 0) FROM purchase.room WHERE tenant_id = $1 AND card_id = 'card-e2e-ask'`, tenantID).Scan(&bought); err != nil || bought < total {
		t.Fatalf("what the first Card bought: %d %v", bought, err)
	}
	if code, out := call(t, http.MethodPost, api+"/v1/me/mandates/card-e2e-ask/revoke", owner, nil); code != http.StatusOK {
		t.Fatalf("the Card ends: %d %v", code, out)
	}
	alone["id"], up["per_month"] = "card-e2e-next", bought+total-1
	signed(bought+total-1, bought+total-1) // a total alone, with no figure for one purchase
	inRun = "run_e2e_3"
	if by, text := decidedBy("op-next-card"); by != " held" {
		t.Fatalf("on the next Card, past what's left of its month: %q %s", by, text)
	}
	asked("on the next Card, past what's left of its month")
	up["per_month"] = bought + total
	signed(bought+total, bought+total)
	inRun = "run_e2e_4"
	if by, text := decidedBy("op-next-card-fits"); by != "card_limits executing" {
		t.Fatalf("on the next Card, inside what's left: %q %s", by, text)
	}
	up["per_month"] = 100000
	signed(5000, 100000)
	inRun = "run_e2e_5"
	// Its owner pauses the Card's buying: the next one asks.
	if _, err := pool.Exec(ctx, `INSERT INTO purchase.paused (tenant_id, card_id, reason, case_id, at) VALUES ($1, 'card-e2e-next', 'owner', '', now())`, tenantID); err != nil {
		t.Fatal(err)
	}
	if by, text := decidedBy("op-paused"); by != " held" {
		t.Fatalf("while its buying is paused: %q %s", by, text)
	}
	asked("while its buying is paused")
}
