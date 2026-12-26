package e2e

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/testdb"
)

// A relay's pay, with purchases on, goes gateway → planque's describe →
// the API's permit gate and decision on this code. A pay whose checkout
// planque signed opens its case, is decided within the Card's limits and
// reaches the tool. One whose block was changed after planque signed it
// is refused, opens no case, and the pay never reaches the tool.
// relayToken is the stand-in planque's transport credential for its relay tools.
const relayToken = "relay-e2e-transport"

func TestAPayOpensItsCaseFromPlanquesSignedCheckout(t *testing.T) {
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
	// The API trusts the stand-in planque's key only in its e2e build.
	apiBin := build(t, bins, filepath.Join(root, "api"), "cmd/api", "-tags", "e2e")
	gwBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/gateway")
	toolBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/testtool")
	pool, tenantID := newTenant(t, ctx, dbURL)
	// Each test signs in as its own owner, so each finds its own account.
	owner := "e2e-owner-" + strings.ToLower(tenantID)

	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	priv, _ := x509.MarshalPKCS8PrivateKey(k)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)

	relay := freeAddr(t)
	// The stand-in planque takes only the relay's transport credential, as planque does: KIFF's describe and its pay
	// each carry it (30 Nov: the describe went with no bearer, planque answered 401, and no relay's pay could be described).
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-checkout-key", base64.RawURLEncoding.EncodeToString(priv), "-tenant", tenantID, "-token", relayToken)
	// A relay grant's audience: <planque base>/mcp/<account>/<grant>, the
	// grant the stand-in signs its blocks for.
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text",
		"KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID, "KIFF_PURCHASE_ACCOUNTS=" + tenantID + "=platform", "KIFF_PURCHASE_CARD_FILL=test", "KIFF_E2E_PLANQUE_STEP_KEY=" + base64.RawURLEncoding.EncodeToString(pub)}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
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
	// Registered as planque registers a browser's pay: a relay tool with its transport credential.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "pay_relay", "url": relayURL, "tool": "browse_pay",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "planque_op", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's pay: %d %v", code, out)
	}
	card := map[string]any{"id": "card-e2e-pay", "subject": "agt_e2e", "domain": "gateway",
		"grants": []map[string]any{{"action": "pay_relay", "opens": []map[string]any{{"class": "money"}}, "purchase": map[string]any{"mode": "within_limits", "currency": "EUR",
			"per_purchase": 5000, "per_day": 20000, "purchases_per_hour": 3, "purchases_per_day": 10, "deliver_to": map[string]any{"name": "E2E", "line1": "1 rue Test", "postal_code": "75001", "city": "Paris", "country": "FR"}, "categories": []string{"stationery_stores_office_and_school_supply_stores"}, "ways": []string{"shop_system", "card_on_page"}}}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueBuyingAlone(t, pool, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	pay := func(ref, op string) (bool, string) {
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "pay_relay", "arguments": map[string]any{"url": "https://shop.example/checkout", "ref": ref, "kiff_operation_id": op}}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("pay %s: %d %v", ref, code, out)
		}
		var texts []string
		for _, c := range res["content"].([]any) {
			texts = append(texts, fmt.Sprint(c.(map[string]any)["text"]))
		}
		isErr, _ := res["isError"].(bool)
		return !isErr, strings.Join(texts, " | ")
	}
	calls := func() int {
		resp, err := http.Get("http://" + relay + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c struct{ Calls int }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Calls
	}
	cases := func() (n int, state string) {
		_ = pool.QueryRow(ctx, `SELECT count(DISTINCT case_id), coalesce(max(state), '') FROM purchase.cases WHERE tenant_id = $1`, tenantID).Scan(&n, &state)
		return
	}

	// planque's signed checkout opens the case, inside the Card's limits.
	// KIFF pays what a Card decides for no account here, so the purchase
	// asks its owner: never leased, no card, and nothing but its describe
	// reaches the tool.
	if ok, text := pay("c7", "op-pay-1"); ok || !strings.Contains(strings.ToLower(text), "held") {
		t.Fatalf("the pay: %v %s", ok, text)
	}
	if n := calls(); n != 1 {
		t.Fatalf("the tool received %d calls, want the describe only", n)
	}
	if n, state := cases(); n != 1 || state != "held" {
		t.Fatalf("the case: %d, %q", n, state)
	}
	// Only the describe was permitted; no pay or card permit was minted.
	var describes, others int
	_ = pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE op LIKE '%:describe'), count(*) FILTER (WHERE op NOT LIKE '%:describe') FROM cloud_meta.permit_bindings
		WHERE tenant_id = $1 AND permit_jti IS NOT NULL`, tenantID).Scan(&describes, &others)
	if describes != 1 || others != 0 {
		t.Fatalf("the permits: %d describes, %d others", describes, others)
	}

	// A taf's own pay carrying a purchase, whatever it holds, is refused at
	// the gateway before anything is decided or sent.
	code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "pay_relay", "arguments": map[string]any{"url": "https://shop.example/checkout", "ref": "c7", "kiff_operation_id": "op-own",
			"purchase": map[string]any{"lease": map[string]any{"case": "pc_any", "version": 1}, "card_id": "ic_any"}}}})
	if e, _ := out["error"].(map[string]any); code != http.StatusOK || e == nil || e["code"] != float64(-32602) {
		t.Fatalf("a taf's own purchase: %d %v", code, out)
	}
	if n := calls(); n != 1 {
		t.Fatalf("a taf's own purchase reached the tool: %d calls", n)
	}

	// A block changed after planque signed it: refused, no case, and only
	// the describe reached the tool.
	if ok, text := pay("tampered", "op-pay-2"); ok || !strings.Contains(text, "purchase_checkout") || !strings.Contains(text, "isn't signed by planque") {
		t.Fatalf("the tampered pay: %v %s", ok, text)
	}
	if n := calls(); n != 2 {
		t.Fatalf("the tool received %d calls, want only the tampered pay's describe more", n)
	}
	if n, _ := cases(); n != 1 {
		t.Fatalf("a tampered checkout opened a case: %d", n)
	}
}

// A relay's pay counted by planque/checkout/v2 (KIFF_CHECKOUT_V2_ONLY=on): planque's signed total in minor units opens
// its case, its binding carries that total and currency for planque to pay only that, and its nonce is taken for that
// pay. (An owner-approved v2 case's own pay, pins included, is TestAnOwnerApprovedPurchaseRunsItsChain/v2.) An expired block, one at another scale, off its site's domain, for another page, a v1 block, or one whose nonce
// another pay already used opens nothing, and the pay never reaches the tool.
func TestAV2PayIsCountedByItsSignedTotalAndCarriesIt(t *testing.T) {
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
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-checkout-key", base64.RawURLEncoding.EncodeToString(priv), "-tenant", tenantID, "-checkout-v2")
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text", "KIFF_CHECKOUT_V2_ONLY=on",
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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_v2", "roles": []string{"gateway_agent"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "pay_relay", "url": relayURL, "tool": "browse_pay",
		"mode": "verify", "audience": relayURL, "idempotency_argument": "planque_op", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's pay: %d %v", code, out)
	}
	card := map[string]any{"id": "card-e2e-v2", "subject": "agt_v2", "domain": "gateway",
		"grants": []map[string]any{{"action": "pay_relay", "opens": []map[string]any{{"class": "money"}}, "purchase": map[string]any{"mode": "within_limits", "currency": "EUR",
			"per_purchase": 5000, "per_day": 20000, "purchases_per_hour": 10, "purchases_per_day": 10, "deliver_to": map[string]any{"name": "E2E", "line1": "1 rue Test", "postal_code": "75001", "city": "Paris", "country": "FR"}, "categories": []string{"stationery_stores_office_and_school_supply_stores"}, "ways": []string{"shop_system", "card_on_page"}}}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}
	boughtBefore(t, pool, tenantID, "shop.example")

	pay := func(ref, op string) (bool, string) {
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": "pay_relay", "arguments": map[string]any{"url": "https://shop.example/checkout", "ref": ref, "kiff_operation_id": op}}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("pay %s: %d %v", ref, code, out)
		}
		var texts []string
		for _, c := range res["content"].([]any) {
			texts = append(texts, fmt.Sprint(c.(map[string]any)["text"]))
		}
		isErr, _ := res["isError"].(bool)
		return !isErr, strings.Join(texts, " | ")
	}
	cases := func() (n int) {
		_ = pool.QueryRow(ctx, `SELECT count(DISTINCT case_id) FROM purchase.cases WHERE tenant_id = $1 AND case_id <> $2`, tenantID, firstCase).Scan(&n)
		return
	}

	// planque's v2 block opens the case, counted by its signed total, and the pay is decided with that total and
	// currency pinned on its binding; its nonce is now that pay's. The Card decides it, so it's paid from its case, under
	// that case's own permits: the agent's own pay isn't sent and no permit is minted for it.
	if ok, text := pay("c7", "op-v2-1"); !ok || !strings.Contains(text, "Submitted") {
		t.Fatalf("a v2 pay: %v %s", ok, text)
	}
	var pins string
	var minted int
	_ = pool.QueryRow(ctx, `SELECT pins FROM cloud_meta.permit_bindings WHERE tenant_id = $1 AND tool = 'browse_pay' AND op NOT LIKE '%:describe'
		ORDER BY created_at LIMIT 1`, tenantID).Scan(&pins)
	if !strings.Contains(pins, `"checkout_total_minor"`) || !strings.Contains(pins, `"1200"`) || !strings.Contains(pins, `"checkout_currency"`) || !strings.Contains(pins, `"EUR"`) {
		t.Fatalf("the pay's pins: %s", pins)
	}
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM cloud_meta.permit_bindings WHERE tenant_id = $1 AND op NOT LIKE '%:describe' AND op NOT LIKE '%:card' AND op NOT LIKE '%:pay' AND permit_jti IS NOT NULL`, tenantID).Scan(&minted)
	if minted != 0 {
		t.Fatalf("%d permits minted for the agent's own pay", minted)
	}
	var total int64
	_ = pool.QueryRow(ctx, `SELECT (body->'price'->>'total')::bigint FROM purchase.cases WHERE tenant_id = $1 AND case_id <> $2`, tenantID, firstCase).Scan(&total)
	if total != 1200 {
		t.Fatalf("the case's total: %d", total)
	}
	var nonces int
	_ = pool.QueryRow(ctx, `SELECT count(*) FROM purchase.checkout_nonces WHERE tenant_id = $1`, tenantID).Scan(&nonces)
	if nonces != 1 || cases() != 1 {
		t.Fatalf("nonces %d, cases %d", nonces, cases())
	}

	// A replayed nonce: the first pay is released, and paid from its case; a second pay
	// showing the same nonce opens nothing.
	// The checkout holds the same things each time, so the one before is known to have ended.
	ended := func() {
		if _, err := pool.Exec(ctx, `UPDATE purchase.cases SET state = 'done' WHERE tenant_id = $1 AND state = 'executing'`, tenantID); err != nil {
			t.Fatal(err)
		}
	}
	ended()
	if ok, text := pay("replay-a", "op-v2-2"); !ok || !strings.Contains(text, "Submitted") {
		t.Fatalf("the first pay with that nonce: %v %s", ok, text)
	}
	ended()
	before := cases()
	for _, ref := range []string{"replay-b", "expired", "scale3", "offdomain", "wrongurl", "v1"} {
		ok, text := pay(ref, "op-v2-"+ref)
		if ok || strings.Contains(text, "Paid #") || !strings.Contains(text, "purchase_checkout") {
			t.Fatalf("%s: %v %s", ref, ok, text)
		}
	}
	// replay-b opened its case before its nonce was refused at release, and was never sent; the others opened none.
	if n := cases(); n > before+1 {
		t.Fatalf("faulty checkouts opened %d cases", n-before)
	}
}

// A relay's pay through the whole chain (gateway → permit gate → decide → open the purchase) under a Card whose rule
// doesn't name a card made on the shop's page, or names no way at all: held for the owner's way (purchase_needs_way,
// with the ways that fit), before any case or card, and only the describe reaches the tool. Another tool under the same
// Card, not a purchase, is decided as before.
func TestAPayUnderACardWithoutItsWayIsHeldForTheOwnersWay(t *testing.T) {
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
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-checkout-key", base64.RawURLEncoding.EncodeToString(priv), "-tenant", tenantID, "-token", relayToken)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	// Another server, not a relay, serving send_note.
	notes := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(notes, []byte(`[{"name":"send_note","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	other := freeAddr(t)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", notes)

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text",
		"KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID, "KIFF_PURCHASE_ACCOUNTS=" + tenantID + "=platform", "KIFF_PURCHASE_CARD_FILL=test", "KIFF_E2E_PLANQUE_STEP_KEY=" + base64.RawURLEncoding.EncodeToString(pub)}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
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
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "planque_op", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's pay: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "send_note", "url": "http://" + other + "/",
		"tool": "send_note", "mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "op"}); code != http.StatusCreated {
		t.Fatalf("connect send_note: %d %v", code, out)
	}
	// The Card, with the purchase rule's ways as given (nil: the rule names none).
	card := func(ways []string) {
		t.Helper()
		rule := map[string]any{"mode": "within_limits", "currency": "EUR", "per_purchase": 5000, "per_day": 20000, "purchases_per_hour": 10, "purchases_per_day": 10,
			"deliver_to": map[string]any{"name": "E2E", "line1": "1 rue Test", "postal_code": "75001", "city": "Paris", "country": "FR"}, "categories": []string{"stationery_stores_office_and_school_supply_stores"}}
		if ways != nil {
			rule["ways"] = ways
		}
		c := map[string]any{"id": "card-e2e-ways", "subject": "agt_e2e", "domain": "gateway",
			"grants":     []map[string]any{{"action": "pay_relay", "opens": []map[string]any{{"class": "money"}}, "purchase": rule}, {"action": "send_note", "opens": []map[string]any{{"class": "irreversible"}}}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
		if code, out := issueBuyingAlone(t, pool, api, owner, tenantID, c); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue the Card (ways %v): %d %v", ways, code, out)
		}
	}
	tool := func(name string, args map[string]any) (bool, string) {
		t.Helper()
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		var texts []string
		for _, c := range res["content"].([]any) {
			texts = append(texts, fmt.Sprint(c.(map[string]any)["text"]))
		}
		isErr, _ := res["isError"].(bool)
		return !isErr, strings.Join(texts, " | ")
	}
	calls := func(addr string) int64 {
		t.Helper()
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c struct{ Received, Calls int64 }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Received + c.Calls
	}
	held := func(ways []string, ref, op string, describes int64) {
		t.Helper()
		card(ways)
		ok, text := tool("pay_relay", map[string]any{"url": "https://shop.example/checkout", "ref": ref, "kiff_operation_id": op})
		if ok || !strings.Contains(text, "purchase_needs_way") || !strings.Contains(text, "nothing was bought") {
			t.Fatalf("a pay under ways %v: %v %s", ways, ok, text)
		}
		// The ways that fit, said in KIFF's words for the agent to ask the owner, never by their ids, which the agent
		// would repeat to the person (the ids stay in the proposal answer's ways_that_fit: the handler's test).
		if !strings.Contains(text, "which way to pay: a payment card made just for this order, on the shop's page; or the shop's page, opened for you to pay yourself;") ||
			strings.Contains(text, "card_on_page") || strings.Contains(text, "shop_page") {
			t.Fatalf("a pay under ways %v: the ways that fit aren't said in words alone: %s", ways, text)
		}
		// Only the describe reached the tool: the pay itself never did.
		if n := calls(relay); n != describes {
			t.Fatalf("ways %v: the tool received %d calls, want %d (describes only)", ways, n, describes)
		}
		var cases, others int
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM purchase.cases WHERE tenant_id = $1`, tenantID).Scan(&cases)
		_ = pool.QueryRow(ctx, `SELECT count(*) FROM cloud_meta.permit_bindings WHERE tenant_id = $1 AND permit_jti IS NOT NULL AND op NOT LIKE '%:describe'`, tenantID).Scan(&others)
		if cases != 0 || others != 0 {
			t.Fatalf("ways %v: %d cases and %d pay or card permits, want none", ways, cases, others)
		}
	}

	// Not a purchase: the same Card's other tool is decided the same whatever the ways (here it waits for the owner's
	// approval, as every call of this tool does on this Card), never held for a way.
	note := func(op string) string {
		t.Helper()
		ok, text := tool("send_note", map[string]any{"url": "https://notes.example/", "op": op})
		if strings.Contains(text, "purchase_needs_way") {
			t.Fatalf("send_note %s was held for a way: %s", op, text)
		}
		head, _, _ := strings.Cut(text, ":")
		return fmt.Sprint(ok, " ", head, " ", calls(other))
	}
	card([]string{"shop_system", "card_on_page"})
	before := note("op-note-1")

	held([]string{"shop_system"}, "c7", "op-ways-1", 1)
	if got := note("op-note-2"); got != before {
		t.Fatalf("send_note under ways [shop_system]: %q, want %q as before", got, before)
	}
	held(nil, "c7", "op-ways-2", 2)
	if got := note("op-note-3"); got != before {
		t.Fatalf("send_note under no ways: %q, want %q as before", got, before)
	}
}
