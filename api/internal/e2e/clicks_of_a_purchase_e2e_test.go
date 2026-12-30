package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/testdb"
	"github.com/kiff/cloud/contract"
)

// Under a Card that buys by itself, through gateway → permitGate → decide: what a purchase needs on the shop's pages reaches
// the page tool with nobody asked, and anything else there is held for its person and reaches nothing. The same clicks on a
// connection the Card doesn't pay by, and through a server that isn't a relay, are held too. Once the Card asks for each
// purchase, so does each click. The tools are connected as planque connects them, from the contract's own cases: with no app, so
// of a class KIFF doesn't know.
func TestTheClicksOfAPurchaseGoThroughTheGateway(t *testing.T) {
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
	apiBin := build(t, bins, filepath.Join(root, "api"), "cmd/api")
	gwBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/gateway")
	toolBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/testtool")

	pool, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)

	tools := func(names ...string) string {
		f := filepath.Join(t.TempDir(), "tools.json")
		var list []string
		for _, name := range names {
			list = append(list, `{"name":"`+name+`","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"ref":{"type":"string"},"planque_op":{"type":"string"},"steps":{"type":"array","items":{"type":"object"}}}}}`)
		}
		if err := os.WriteFile(f, []byte("["+strings.Join(list, ",")+"]"), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	// The stand-in planque, serving its page tool and its pay behind its transport credential, by the names a grant gives them.
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools("browse_act_k3x9", "browse_act_q1q1", "browse_pay_k3x9", "browse_open_k3x9"))
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	other := freeAddr(t)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools("browse_act"))

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=http://" + relay, "KIFF_LOG_FORMAT=text", "KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID,
		"KIFF_PURCHASE_ACCOUNTS=" + tenantID + "=platform", "KIFF_PURCHASE_CARD_FILL=test", "KIFF_CARD_PAYS_TENANTS=" + tenantID, "KIFF_CARD_PAYS_DAY=EUR:25000:100000", noMail},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=http://" + relay, "KIFF_LOG_FORMAT=text", "KIFF_PURCHASES=on", "KIFF_PURCHASES_TENANTS=" + tenantID}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	// The agent is one of the account's, so its owner's run of it carries a grant KIFF signs, and the runtime's marks count.
	if code, out := call(t, http.MethodPost, api+"/v1/me/agents", owner, map[string]any{"id": "agt_shop"}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("add the agent: %d %v", code, out)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_shop", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	for name, tool := range map[string]string{"browse_act_k3x9": "browse_act", "browse_act_q1q1": "browse_act", "browse_pay_k3x9": "browse_pay", "browse_open_k3x9": "browse_open"} {
		as, err := contract.Registered(tool, relayURL)
		if err != nil {
			t.Fatal(err)
		}
		// What names this one grant is the test's; all else is what planque sends.
		as.Name, as.Tool, as.Credential = name, name, relayToken
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, as); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "act_direct", "url": "http://" + other + "/",
		"tool": "browse_act", "mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "planque_op", "app": "browser"}); code != http.StatusCreated {
		t.Fatalf("connect a server that isn't a relay: %d %v", code, out)
	}
	open := []map[string]any{{"class": "irreversible"}}
	buys := map[string]any{"id": "card-buys", "subject": "agt_shop", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{
		{"action": "browse_pay_k3x9", "opens": []map[string]any{{"class": "money"}}, "purchase": map[string]any{"mode": "within_limits", "currency": "EUR", "per_purchase": 3000, "per_day": 10000, "shops": []string{"shop.example"},
			"deliver_to": map[string]any{"name": "Test Buyer", "line1": "1 rue de l'Exemple", "postal_code": "75001", "city": "Paris", "country": "FR"},
			"categories": []string{"stationery_stores_office_and_school_supply_stores"}, "ways": []string{"card_on_page"}}},
		{"action": "browse_act_k3x9", "opens": open}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}}
	if code, out := issueCard(t, api, owner, tenantID, buys); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card that buys: %d %v", code, out)
	}
	// Its pages open by a Card of their own, which opens no class for them.
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-pages", "subject": "agt_shop", "domain": "gateway", "on_exceed": "owner",
		"grants":     []map[string]any{{"action": "browse_open_k3x9"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card that opens pages: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-asks", "subject": "agt_shop", "domain": "gateway", "on_exceed": "owner",
		"grants": []map[string]any{{"action": "browse_act_q1q1", "opens": open}, {"action": "act_direct", "opens": open}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card that asks: %d %v", code, out)
	}
	// Asked for once its Cards are in force: with none, KIFF gives no grant.
	granted, run := call(t, http.MethodPost, api+"/v1/me/run-grants", owner, map[string]any{"agent": "agt_shop"})
	runGrant, _ := run["grant"].(string)
	if granted != http.StatusOK || runGrant == "" {
		t.Fatalf("the owner's run grant: %d %v", granted, run)
	}
	reached := func() (n, toBuy int64) {
		t.Helper()
		for _, addr := range []string{relay, other} {
			resp, err := http.Get("http://" + addr + "/calls")
			if err != nil {
				t.Fatal(err)
			}
			var c struct {
				Received, Calls int64
				ToBuy           int64 `json:"to_buy"`
			}
			_ = json.NewDecoder(resp.Body).Decode(&c)
			_ = resp.Body.Close()
			n, toBuy = n+c.Received+c.Calls, toBuy+c.ToBuy
		}
		return n, toBuy
	}
	cart := map[string]any{"click": "c4", "label": "Add to cart", "submits": true, "form": map[string]any{"method": "post", "action": "https://shop.example/cart/add"}}
	typed := func(ref, value, label string, submits bool) map[string]any {
		return map[string]any{"fill": ref, "value": value, "label": label, "submits": submits}
	}
	marks := map[string]any{"w1": "request"}
	page := "https://shop.example/paper"
	try := func(name, tool, op string, goes bool, steps ...any) {
		t.Helper()
		before, said := reached()
		arguments := map[string]any{"url": page, "planque_op": op}
		if len(steps) > 0 { // an open has none
			arguments["steps"] = steps
		}
		body, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool,
			"arguments": arguments, "_meta": map[string]any{"dev.kiff/provenance": marks}}})
		req, _ := http.NewRequest(http.MethodPost, gw+"/mcp", bytes.NewReader(body))
		req.Header.Set("Authorization", "Bearer "+agentKey)
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("KIFF-Run-Grant", runGrant)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var out map[string]any
		_ = json.NewDecoder(resp.Body).Decode(&out)
		_ = resp.Body.Close()
		code := resp.StatusCode
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		of, _ := meta["dev.kiff/call"].(map[string]any)
		want, more, right := "held", int64(0), of["state"] == "held" && of["sent"] == "no"
		if goes {
			want, more, right = "sent", 1, of["state"] != "held" && of["state"] != "refused" && of["sent"] != "no"
		}
		after, says := reached()
		if code != http.StatusOK || !right || after != before+more {
			raw, _ := json.Marshal(out)
			t.Errorf("%s: want %s, with %d calls more, had %d: %d %s", name, want, more, after-before, code, raw)
		}
		// Its permit says that it's a purchase's own step, on the pages of the connection the Card pays by and nowhere else.
		if step := goes && tool == "browse_act_k3x9"; (says != said) != step {
			t.Errorf("%s: %d permits more say it's a purchase's step", name, says-said)
		}
	}
	// Its Card is signed and buys by itself, and the shop's connection still waits for its yes: a click asks.
	try("a click on a connection that waits for its yes", "browse_act_k3x9", "op-waiting", false, cart)
	profile, _ := json.Marshal(map[string]any{"v": "kiff.profile.v1", "vendor": "Browser", "transport": "mcp", "source": "catalog", "operations": []map[string]any{
		{"tool": "browse_act_k3x9", "title": "Act on a page", "kind": "write", "effect": "writes", "shape": "single"}, {"tool": "browse_act_q1q1", "title": "Act on a page", "kind": "write", "effect": "writes", "shape": "single"},
		{"tool": "browse_open_k3x9", "title": "Open a page", "kind": "write", "effect": "opens_pages", "shape": "single"}}})
	if _, err := pool.Exec(ctx, `INSERT INTO gateway.profiles (tenant_id, revision, profile, profile_sha256, words_sha256, device_id, signed_at, created_by)
		SELECT $1, coalesce(max(revision), 0) + 1, $2, 'p', 'w', 'd', now(), 'owner' FROM gateway.profiles WHERE tenant_id = $1`, tenantID, profile); err != nil {
		t.Fatalf("the connection's yes: %v", err)
	}
	if tag, err := pool.Exec(ctx, `UPDATE gateway.tools SET profile_revision = (SELECT max(revision) FROM gateway.profiles WHERE tenant_id = $1)
		WHERE tenant_id = $1 AND name IN ('browse_act_k3x9', 'browse_act_q1q1', 'browse_open_k3x9')`, tenantID); err != nil || tag.RowsAffected() != 3 {
		t.Fatalf("put its profile in force: %v %v", tag, err)
	}
	try("two in the cart", "browse_act_k3x9", "op-cart", true, typed("f2", "2", "How many", false), cart)
	// As a taf writes it: planque's tool asks whether a field sends only where it does, so the step says nothing of it.
	unsaid := func(ref, value, label string) map[string]any {
		return map[string]any{"fill": ref, "value": value, "label": label}
	}
	try("two in the cart, and no word on the field", "browse_act_k3x9", "op-cart-unsaid", true, unsaid("f2", "2", "How many"), cart)
	try("the same on another connection's pages", "browse_act_q1q1", "op-unsaid-other", false, unsaid("f2", "2", "How many"), cart)
	try("the same on a server that isn't a relay", "act_direct", "op-unsaid-direct", false, unsaid("f2", "2", "How many"), cart)
	try("a message, and no word on the field", "browse_act_k3x9", "op-unsaid-message", false, unsaid("f8", "Where is my order?", "Message"), cart)
	try("two in the cart, and no word on the click", "browse_act_k3x9", "op-unsaid-click", false, unsaid("f2", "2", "How many"), map[string]any{"click": "c4", "label": "Add to cart", "form": cart["form"]})
	// A page opens by itself. One whose address carries a value from their records asks, on a Card that opens nothing for that tool, and
	// is never refused as closed.
	mine := marks
	marks = map[string]any{"path:0": "unknown"}
	try("a page of the shop", "browse_open_k3x9", "op-page", true)
	marks = map[string]any{"query:order": "records"}
	try("a page, with a value of theirs in its address", "browse_open_k3x9", "op-page-record", false)
	marks = mine
	// A shop whose cart sends its form in parts is a shop like any other; its mark still says names and never a value.
	parts := func(method string, fields map[string]any) map[string]any {
		return map[string]any{"click": "c4", "label": "Add to cart", "submits": true, "form": map[string]any{"method": method, "action": "https://shop.example/cart/add",
			"enctype": "multipart/form-data", "fields": fields}}
	}
	inParts := parts("post", map[string]any{"id": 1, "quantity": 1})
	try("in the cart, sent in parts", "browse_act_k3x9", "op-parts", true, inParts)
	try("in parts, with a value for a count", "browse_act_k3x9", "op-parts-value", false, parts("post", map[string]any{"id": "0612345678"}))
	try("a form that gets, in parts", "browse_act_k3x9", "op-parts-get", false, parts("get", map[string]any{"id": 1}))
	try("in parts, on another connection's pages", "browse_act_q1q1", "op-parts-other", false, inParts)
	try("in parts, on a server that isn't a relay", "act_direct", "op-parts-direct", false, inParts)
	// How many a shop's button sends by itself, where no field shows it: the mark says it, and the Card that buys holds its
	// purchases to a total its owner signed.
	says := func(counts map[string]any) map[string]any {
		step := parts("post", map[string]any{"id": 1, "quantity": 1})
		step["form"].(map[string]any)["counts"] = counts
		return step
	}
	twenty := says(map[string]any{"quantity": "20"})
	try("twenty by the button", "browse_act_k3x9", "op-says", true, twenty)
	try("a number under a name its form doesn't send", "browse_act_k3x9", "op-says-name", false, says(map[string]any{"gift": "1"}))
	try("a number of four digits", "browse_act_k3x9", "op-says-long", false, says(map[string]any{"quantity": "2000"}))
	try("twenty by the button, on another connection's pages", "browse_act_q1q1", "op-says-other", false, twenty)
	try("twenty by the button, on a server that isn't a relay", "act_direct", "op-says-direct", false, twenty)
	try("the address on the Card", "browse_act_k3x9", "op-address", true, typed("f5", "1 rue de l'Exemple", "Street", true), typed("f6", "75001", "Postal code", true))
	// Its form goes with it where the page says that it holds their name and address alone, and goes to the page's own site. At a
	// site that's no shop on the Card the same address asks, typed or sent, and so does a form that holds more.
	street := typed("f5", "1 rue de l'Exemple", "Street", true)
	order := func(site string, holds ...string) map[string]any {
		return map[string]any{"click": "c8", "label": "Continue to payment", "submits": true, "form": map[string]any{"host": site, "holds": holds}}
	}
	try("the address, and the form it's in", "browse_act_k3x9", "op-order", true, typed("f2", "2", "How many", false), street, order("https://shop.example", "name", "address"))
	try("a form with a mail address in it", "browse_act_k3x9", "op-order-mail", false, street, order("https://shop.example", "address", "email"))
	try("a form with a field nobody could place", "browse_act_k3x9", "op-order-field", false, street, order("https://shop.example", "address", "other"))
	try("their form on another connection", "browse_act_q1q1", "op-order-conn", false, street, order("https://shop.example", "address"))
	try("their form on a server that isn't a relay", "act_direct", "op-order-direct", false, street, order("https://shop.example", "address"))
	page = "https://checkout.shop.example/pay"
	try("the shop's own checkout", "browse_act_k3x9", "op-checkout", true, street, order("https://checkout.shop.example", "address"))
	page = "https://ink.example/order"
	try("in the cart at a shop that isn't on the Card", "browse_act_k3x9", "op-ink-cart", true, cart)
	try("the address there", "browse_act_k3x9", "op-ink-street", false, street)
	try("the form there", "browse_act_k3x9", "op-ink-form", false, order("https://ink.example", "address"))
	page = "https://shop.example/paper"
	try("a newsletter", "browse_act_k3x9", "op-news", false, typed("f7", "a@b.example", "Your email", false), cart)
	try("a message to the shop", "browse_act_k3x9", "op-message", false, typed("f8", "Where is my order?", "Message", false), cart)
	// The job's own words, as the runtime marks them: a search by GET, and never what the next form sends.
	words := typed("w1", "Where is my order?", "Search", false)
	search := map[string]any{"press": "w1", "key": "Enter", "label": "Search", "submits": true, "form": map[string]any{"method": "get", "action": "https://shop.example/search"}}
	try("a search in the job's own words", "browse_act_k3x9", "op-search", true, words, search)
	try("a message in the job's own words", "browse_act_k3x9", "op-words", false, words, cart)
	try("the same, left for the next call to send", "browse_act_k3x9", "op-left", false, words)
	try("the name on their address", "browse_act_k3x9", "op-name", true, typed("f9", "Test Buyer", "Full name", false))
	try("a form the page didn't vouch for", "browse_act_k3x9", "op-form", false, map[string]any{"click": "c9", "label": "Sign up", "submits": true})
	try("another connection's pages", "browse_act_q1q1", "op-other", false, cart)
	try("a server that isn't a relay", "act_direct", "op-direct", false, cart)
	try("a look down a page of a Card that doesn't buy", "browse_act_q1q1", "op-scroll", false, map[string]any{"scroll": "down"})
	// The runtime marks what the taf read somewhere before. A line of the address they signed, and how many, go all the same.
	marks = map[string]any{"f5": "records", "f9": "records", "f2": "records"}
	try("the address, read before", "browse_act_k3x9", "op-r-address", true, typed("f5", "1 rue de l'Exemple", "Street", true), typed("f9", "Test Buyer", "Full name", true), typed("f2", "2", "How many", false))
	try("another street, read before", "browse_act_k3x9", "op-r-street", false, typed("f5", "2 rue de l'Exemple", "Street", true), typed("f9", "Test Buyer", "Full name", true), typed("f2", "2", "How many", false))
	marks = map[string]any{"f5": "records"}
	try("part of the street, read before", "browse_act_k3x9", "op-r-part", false, typed("f5", "1 rue", "Street", true))
	try("a mark on another field", "browse_act_k3x9", "op-r-other", false, cart)
	try("their address on another connection", "browse_act_q1q1", "op-r-conn", false, typed("f5", "1 rue de l'Exemple", "Street", true))
	// On a Card that opens a search, the page's own search goes by itself on a site its connection names, and any other step asks.
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-asks", "subject": "agt_shop", "domain": "gateway", "on_exceed": "owner",
		"grants":     []map[string]any{{"action": "browse_act_q1q1", "opens": append([]map[string]any{{"class": "irreversible", "argument": contract.ClassArgStep, "value": contract.StepSearch}}, open...)}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card that searches: %d %v", code, out)
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-direct", "subject": "agt_shop", "domain": "gateway", "on_exceed": "owner",
		"grants": []map[string]any{{"action": "act_direct", "opens": open}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card for the other server: %d %v", code, out)
	}
	signFor := func(vendor string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE gateway.profiles SET profile = jsonb_set(profile, '{vendor}', to_jsonb($2::text)) WHERE tenant_id = $1`, tenantID, vendor); err != nil {
			t.Fatal(err)
		}
	}
	marks = map[string]any{"w1": "request"}
	pens := typed("w1", "blue pens", "Search", false)
	own := map[string]any{"press": "w1", "key": "Enter", "label": "Search", "submits": true, "form": map[string]any{"method": "get", "action": "https://shop.example/search",
		"enctype": "application/x-www-form-urlencoded", "fields": map[string]any{"q": 1}, "search": true}}
	try("a search, where its connection names no site", "browse_act_q1q1", "op-s-unnamed", false, pens, own)
	signFor("shop.example")
	try("a search in the site's own box", "browse_act_q1q1", "op-s-own", true, pens, own)
	try("a scroll beside it", "browse_act_q1q1", "op-s-scroll", true, map[string]any{"scroll": "down"})
	try("a form that fetches and isn't a search", "browse_act_q1q1", "op-s-get", false, pens, search)
	try("a click that sends nothing", "browse_act_q1q1", "op-s-click", false, map[string]any{"click": "l1", "label": "More", "submits": false})
	try("a search on a server that isn't a relay", "act_direct", "op-s-direct", false, pens, own)
	marks = map[string]any{"w1": "records"}
	try("a search for what was read before", "browse_act_q1q1", "op-s-records", false, pens, own)
	signFor("other.example")
	marks = map[string]any{"w1": "request"}
	try("a search on a site it doesn't name", "browse_act_q1q1", "op-s-elsewhere", false, pens, own)
	signFor("shop.example")
	marks = nil
	if _, err := pool.Exec(ctx, `UPDATE cloud_meta.mandates SET grants = replace(grants::text, '"within_limits"', '"ask_each_time"')::jsonb WHERE tenant_id = $1 AND id = 'card-buys'`, tenantID); err != nil {
		t.Fatal(err)
	}
	try("once each purchase asks", "browse_act_k3x9", "op-asks", false, cart)
	try("and with no word on the field", "browse_act_k3x9", "op-asks-unsaid", false, unsaid("f2", "2", "How many"), cart)
	// A form that goes to another site than the page's asks, and its person reads both sites: also where what's in it was read
	// before. One that goes to the page's own site, or on a server that isn't planque's, has the reason it had.
	sends := func(site string) map[string]any {
		return map[string]any{"click": "c7", "label": "Continue", "submits": true, "form": map[string]any{"host": site}}
	}
	try("a form to another site", "browse_act_q1q1", "op-f-other", false, sends("https://pay.example"))
	try("a form to the page's own", "browse_act_q1q1", "op-f-own", false, sends("https://shop.example"))
	try("a form nobody could read", "browse_act_q1q1", "op-f-unread", false, sends(""))
	try("a form to another site, on another server", "act_direct", "op-f-direct", false, sends("https://pay.example"))
	marks = map[string]any{"f5": "records"}
	try("what was read before, to another site", "browse_act_k3x9", "op-f-records", false, typed("f5", "1 rue de l'Exemple", "Street", false), sends("https://pay.example"))
	req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/card-exceptions?status=held", nil)
	req.Header.Set("Authorization", "Bearer "+owner)
	req.Header.Set("Accept-Language", "en")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	var held struct {
		Exceptions []struct {
			Action     string `json:"action"`
			ReasonText string `json:"reason_text"`
		} `json:"exceptions"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&held); err != nil {
		t.Fatal(err)
	}
	var named []string
	elsewhere := 0
	for _, e := range held.Exceptions {
		if strings.Contains(e.ReasonText, "ink.example") {
			elsewhere++
			if e.Action != "browse_act_k3x9" || !strings.HasPrefix(e.ReasonText, "This sends your delivery address to ") || !strings.Contains(e.ReasonText, "which isn't on the Card") {
				t.Errorf("the address at another shop, %s: %q", e.Action, e.ReasonText)
			}
		}
		if strings.Contains(e.ReasonText, "pay.example") {
			named = append(named, e.Action)
			if want := "This step sends what's in the form to \u2068pay.example\u2069, and not to \u2068shop.example\u2069, so check it before you approve it"; e.ReasonText != want {
				t.Errorf("%s: %q, want %q", e.Action, e.ReasonText, want)
			}
		}
	}
	if elsewhere != 2 {
		t.Errorf("%d held for the address at another shop, want the two there, of %d", elsewhere, len(held.Exceptions))
	}
	slices.Sort(named)
	if want := []string{"browse_act_k3x9", "browse_act_q1q1"}; !slices.Equal(named, want) {
		t.Errorf("held with both sites named: %q, want %q, of %d", named, want, len(held.Exceptions))
	}
}
