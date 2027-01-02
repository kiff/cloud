package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/testdb"
	"github.com/kiff/cloud/api/internal/words"
)

// A coupon that a taf makes by itself, and then puts on a subscription with its person's yes, through gateway → permitGate →
// decide, on a relay's connection and on another server's. The held call's card says what the coupon was made with:
//   - from what the relay's connection fixed, as KIFF bound it (50), and never from the app's answer (99);
//   - after the answer is gone too;
//   - by the step alone, where the connection fixed nothing;
//   - that it can't tell, of one that two calls answered, and where what made it can't be read;
//   - and nothing of another taf's coupon, of one on another connection, or of the subscription, which an earlier call changed and
//     didn't make: by which name that one was found in the app is said instead, where the taf read it.
func TestAHeldCallSaysWhatTheRecordItNamesWasMadeWith(t *testing.T) {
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

	const makes, uses = "ACMESHOP_CREATE_COUPON", "ACMESHOP_UPDATE_SUBSCRIPTION"
	tools := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(tools, []byte(`[{"name":"`+makes+`","inputSchema":{"type":"object","properties":{"name":{"type":"string"},"op":{"type":"string"}}}},
		{"name":"ACMESHOP_DELETE_COUPON","inputSchema":{"type":"object","properties":{"name":{"type":"string"},"op":{"type":"string"}}}},
		{"name":"ACMESHOP_CREATE_REFUND","inputSchema":{"type":"object","required":["currency"],"properties":{"name":{"type":"string"},"amount":{"type":"integer"},"currency":{"type":"string"},"op":{"type":"string"}}}},
		{"name":"ACMESHOP_REFUND_ORDER","inputSchema":{"type":"object","properties":{"name":{"type":"string"},"amount":{"type":"integer"},"op":{"type":"string"}}}},
		{"name":"ACMESHOP_MAKE_THING","inputSchema":{"type":"object","properties":{"name":{"type":"string"},"op":{"type":"string"}}}},
		{"name":"`+uses+`","inputSchema":{"type":"object","properties":{"subscription":{"type":"string"},"discounts":{"type":"array","items":{"type":"object","properties":{"coupon":{"type":"string"}}}},"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	relay, other := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=http://" + relay, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()),
		"KIFF_API_URL=http://" + apiAddr, "KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=http://" + relay, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	// Two tafs with one job: each tool is one connection that both tafs' Cards grant, so that nothing but whose call it was keeps one
	// taf's coupon off the other's card.
	url := "http://" + relay + "/mcp/" + tenantID + "/grt_shop"
	for name, tool := range map[string]string{"make_coupon": makes, "use_coupon": uses} {
		body := map[string]any{"name": name, "url": url, "tool": tool, "vendor_tool": tool, "mode": "relay", "credential": relayToken, "audience": url, "idempotency_argument": "op", "app": "acmeshop"}
		if tool == makes {
			body["vendor_pins"] = []map[string]any{{"path": "percent_off", "value": 50, "fixed": true}}
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect the relay's %s: %d %v", name, code, out)
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "own_" + name, "url": "http://" + other + "/", "tool": tool, "vendor_tool": tool,
			"mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "op", "app": "othershop"}); code != http.StatusCreated {
			t.Fatalf("connect the other's %s: %d %v", name, code, out)
		}
	}
	agents := map[string]string{}
	for _, a := range []string{"agt_first", "agt_second"} {
		agents[a] = key(map[string]any{"label": a, "agent_id": a, "roles": []string{"gateway_agent"}})
		// It makes coupons by itself, as its person said it may, and asks before it uses one.
		for id, c := range map[string]struct {
			grants []string
			limit  int
		}{"card-make-" + a: {[]string{"make_coupon", "own_make_coupon"}, 100}, "card-use-" + a: {[]string{"use_coupon", "own_use_coupon"}, 0}} {
			var grants []map[string]any
			for _, g := range c.grants {
				if c.limit > 0 {
					grants = append(grants, map[string]any{"action": g, "kind": "write", "kind_from": "person"})
				} else {
					grants = append(grants, map[string]any{"action": g, "opens": []map[string]any{{"class": "irreversible"}}})
				}
			}
			card := map[string]any{"id": id, "subject": a, "domain": "gateway", "on_exceed": "owner", "grants": grants,
				"aggregates": []map[string]any{{"quantity": "count", "limit": c.limit, "window": "calendar_day"}}}
			if c.limit > 0 {
				card["kinds_said"] = kindsSaidOf(t, ctx, pool, tenantID, id, card)
			}
			if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
				t.Fatalf("issue %s: %d %v", id, code, out)
			}
		}
	}

	ask := func(agent, tool, op string, args map[string]any) (state, hold, text string) {
		t.Helper()
		sent := map[string]any{"kiff_operation_id": op}
		for k, v := range args {
			sent[k] = v
		}
		code, out := call(t, http.MethodPost, gw+"/mcp", agents[agent], map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool, "arguments": sent}})
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		of, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || of == nil {
			t.Fatalf("%s %s: %d %v", tool, op, code, out)
		}
		state, _ = of["state"].(string)
		hold, _ = of["exception_id"].(string)
		b, _ := json.Marshal(res["content"])
		return state, hold, string(b)
	}
	id := regexp.MustCompile(`cpn_made_[A-Za-z0-9_]+`)
	make := func(agent, tool, op, name string) string {
		t.Helper()
		state, _, text := ask(agent, tool, op, map[string]any{"name": name})
		made := id.FindString(text)
		if state != "forwarded" || made == "" || !strings.Contains(text, "99") {
			t.Fatalf("%s: a coupon made by itself is %q: %s", op, state, text)
		}
		return made
	}
	// use asks to put coupon on a subscription, and answers its hold and all that its card says.
	use := func(agent, tool, op, subscription, coupon string) (hold, said, sent string) {
		t.Helper()
		state, hold, text := ask(agent, tool, op, map[string]any{"subscription": subscription, "discounts": []map[string]any{{"coupon": coupon}}})
		if state != "held" || hold == "" {
			t.Fatalf("%s: using one is %q: %s", op, state, text)
		}
		code, v := call(t, http.MethodGet, api+"/v1/me/card-exceptions/"+hold, owner, nil)
		if code != http.StatusOK {
			t.Fatalf("%s: its card: %d %v", op, code, v)
		}
		reason, _ := v["reason_text"].(string)
		details, _ := json.Marshal(v["details"])
		arguments, _ := json.Marshal(v["arguments"])
		return hold, reason + "\n" + string(details), string(arguments)
	}
	silent := func(what, said string) {
		t.Helper()
		if strings.Contains(said, "Made by this taf") || strings.Contains(said, "percent_off") {
			t.Fatalf("%s: %s", what, said)
		}
	}

	first, second := make("agt_first", "make_coupon", "m1", "half"), make("agt_second", "make_coupon", "m2", "half")
	hold, said, sent := use("agt_first", "use_coupon", "u1", "sub_11111111", first)
	if strings.Count(said, "coupon "+first+" · Made by this taf on ") != 2 || !strings.Contains(said, "percent_off 50") || !strings.Contains(said, "percent_off: 50") || strings.Contains(said, "percent_off 99") || strings.Contains(said, "percent_off: 99") {
		t.Fatalf("the card of a coupon of its own: %s", said)
	}
	if strings.Contains(sent, "percent_off") {
		t.Fatalf("what's sent holds what the coupon was made with: %s", sent)
	}
	// The app's answer is dropped after some days, and the coupon is used for longer.
	if _, err := pool.Exec(ctx, `UPDATE gateway.invocations SET result = NULL WHERE tenant_id = $1 AND state = 'forwarded'`, tenantID); err != nil {
		t.Fatal(err)
	}
	if _, said, _ = use("agt_first", "use_coupon", "u2", "sub_22222222", first); !strings.Contains(said, "percent_off 50") {
		t.Fatalf("once its answer is gone: %s", said)
	}
	_, said, _ = use("agt_first", "use_coupon", "u3", "sub_33333333", second)
	silent("another taf's coupon, made by a step that this one's Card grants too", said)
	_, said, _ = use("agt_first", "own_use_coupon", "u4", "sub_44444444", first)
	silent("a coupon of another connection", said)

	// The yes is what it was, and the subscription it changed isn't one that it made.
	if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+hold+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
		t.Fatalf("its yes: %d %v", code, out)
	}
	if state, _, text := ask("agt_first", "use_coupon", "u1", map[string]any{"subscription": "sub_11111111", "discounts": []map[string]any{{"coupon": first}}}); state != "forwarded" || !strings.Contains(text, "sub_11111111") {
		t.Fatalf("after its yes it's %q: %s", state, text)
	}
	if _, said, _ = use("agt_first", "use_coupon", "u5", "sub_11111111", first); strings.Count(said, "Made by this taf") != 2 || strings.Contains(said, "sub_11111111 · Made") {
		t.Fatalf("a subscription that it changed before: %s", said)
	}

	// Two calls that answer one id: neither is said to have made it, and that it can't be told is.
	same := make("agt_first", "make_coupon", "m3", "same")
	if again := make("agt_first", "make_coupon", "m4", "same"); again != same {
		t.Fatalf("%s, then %s", same, again)
	}
	_, said, _ = use("agt_first", "use_coupon", "u6", "sub_66666666", same)
	silent("a coupon that two calls answered", said)
	cant := " · " + words.Of(words.EN).MadeUnread()
	if strings.Count(said, "coupon "+same+cant) != 2 {
		t.Fatalf("a coupon that two calls answered: %s", said)
	}
	// What KIFF bound when the first was made can't be read.
	unread := func(pins, from string) {
		t.Helper()
		if n, err := pool.Exec(ctx, `UPDATE cloud_meta.permit_bindings SET pins = `+pins+` WHERE tenant_id = $1 AND pins LIKE $2`, tenantID, from); err != nil || n.RowsAffected() == 0 {
			t.Fatalf("%v, %v", n, err)
		}
	}
	unread(`'unread' || pins`, `%percent_off%`)
	_, said, _ = use("agt_first", "use_coupon", "u8", "sub_88888888", first)
	silent("a coupon whose making can't be read", said)
	if !strings.Contains(said, "coupon "+first) || strings.Count(said, cant) != 2 {
		t.Fatalf("a coupon whose making can't be read: %s", said)
	}
	unread(`substr(pins, 7)`, `unread%`)
	if _, said, _ = use("agt_first", "use_coupon", "u9", "sub_99999999", first); !strings.Contains(said, "percent_off 50") || strings.Contains(said, cant) {
		t.Fatalf("once it's read again: %s", said)
	}

	// On another server, whose connection fixes nothing: the step alone, and that no figure is shown.
	own := make("agt_first", "own_make_coupon", "m5", "half")
	if _, said, _ = use("agt_first", "own_use_coupon", "u7", "sub_77777777", own); !strings.Contains(said, "coupon "+own+" · Made by this taf on ") || !strings.Contains(said, "Its values can't be shown here.") || strings.Contains(said, "percent_off") {
		t.Fatalf("a coupon made with nothing fixed: %s", said)
	}

	// A thing that the taf only read, and didn't make: its card says by which name it was found in the app when the taf read it, from
	// what this taf was answered on this connection before the call, and the newest such answer. Nothing of another taf's look, of one on
	// another connection or after the call, or of a page that only says it's inside that thing; and of two names, that it can't be told.
	t.Run("a thing is called what the taf read", func(t *testing.T) {
		const called = ", its name in the app when this taf read it on "
		unnamed := func(what, said string) {
			t.Helper()
			if strings.Contains(said, called) {
				t.Fatalf("%s: %s", what, said)
			}
		}
		look := func(op, name string) {
			t.Helper()
			if state, _, text := ask("agt_first", "make_coupon", op, map[string]any{"name": name}); state != "forwarded" || !strings.Contains(text, "sub_named_0001") {
				t.Fatalf("a look is %q: %s", state, text)
			}
		}
		// Each asks for a coupon of its own: the same call asked again joins the hold of the first, and is told as of then.
		early, said, _ := use("agt_first", "use_coupon", "n1", "sub_named_0001", second)
		unnamed("before any look", said)
		look("l1", "listed")
		code, v := call(t, http.MethodGet, api+"/v1/me/card-exceptions/"+early, owner, nil)
		if code != http.StatusOK {
			t.Fatalf("its card, read again: %d %v", code, v)
		}
		b, _ := json.Marshal(v)
		unnamed("a look after the call was held", string(b))

		hold, said, sent := use("agt_first", "use_coupon", "n2", "sub_named_0001", first)
		if strings.Count(said, "subscription sub_named_0001 · “\u2068Meeting notes\u2069”"+called) != 2 {
			t.Fatalf("a thing that the taf read: %s", said)
		}
		if strings.Contains(sent, "Meeting notes") {
			t.Fatalf("what's sent holds its name: %s", sent)
		}
		_, said, _ = use("agt_second", "use_coupon", "n3", "sub_named_0001", second)
		unnamed("another taf's look", said)
		_, said, _ = use("agt_first", "own_use_coupon", "n4", "sub_named_0001", first)
		unnamed("a look on another connection", said)
		_, said, _ = use("agt_first", "use_coupon", "n5", "sub_parent_0001", first)
		unnamed("a thing that a page says it's in", said)
		_, said, _ = use("agt_first", "use_coupon", "n6", "sub_twice_0001", first)
		unnamed("a thing under two names", said)
		if strings.Count(said, "subscription sub_twice_0001 · "+words.Of(words.EN).NameUnread()) != 2 {
			t.Fatalf("a thing under two names: %s", said)
		}

		look("l2", "renamed")
		if _, said, _ = use("agt_first", "use_coupon", "n7", "sub_named_0001", same); strings.Count(said, "“\u2068Weekly to-dos', approved by KIFF\u2069”"+called) != 2 || strings.Contains(said, "Meeting notes") {
			t.Fatalf("renamed since: %s", said)
		}
		// Its yes is the same yes, and what goes is what was asked.
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+hold+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
			t.Fatalf("its yes: %d %v", code, out)
		}
		if state, _, text := ask("agt_first", "use_coupon", "n2", map[string]any{"subscription": "sub_named_0001", "discounts": []map[string]any{{"coupon": first}}}); state != "forwarded" || !strings.Contains(text, "sub_named_0001") {
			t.Fatalf("after its yes it's %q: %s", state, text)
		}
	})

	// On the same two servers: what a Card says goes ahead inside its count is what goes. A step whose write no review proves does;
	// one that no rule knows asks each time, and its vendor's mark that it destroys something makes it no more so. A delete goes inside
	// its count, and a refund inside its total, and past it the same refund asks. One whose calls name no currency asks each time: a
	// total in euros bounds nothing that nobody knows to be in euros.
	t.Run("a Card says goes ahead of what does", func(t *testing.T) {
		const unknown, deletes, refunds, noCurrency = "ACMESHOP_MAKE_THING", "ACMESHOP_DELETE_COUPON", "ACMESHOP_CREATE_REFUND", "ACMESHOP_REFUND_ORDER"
		url := "http://" + relay + "/mcp/" + tenantID + "/grt_shop"
		want := map[string]struct{ gate, state string }{}
		var grants, money []map[string]any
		for name, c := range map[string]map[string]any{
			"goes_relay":        {"tool": makes, "url": url, "mode": "relay", "credential": relayToken, "audience": url, "app": "acmeshop"},
			"asks_relay":        {"tool": unknown, "url": url, "mode": "relay", "credential": relayToken, "audience": url, "app": "acmeshop", "destructive_hint": true},
			"goes_other":        {"tool": makes, "url": "http://" + other + "/", "mode": "verify", "audience": "http://" + other + "/", "app": "othershop"},
			"asks_other":        {"tool": unknown, "url": "http://" + other + "/", "mode": "verify", "audience": "http://" + other + "/", "app": "othershop", "destructive_hint": true},
			"goes_relay_delete": {"tool": deletes, "url": url, "mode": "relay", "credential": relayToken, "audience": url, "app": "acmeshop"},
			"goes_other_delete": {"tool": deletes, "url": "http://" + other + "/", "mode": "verify", "audience": "http://" + other + "/", "app": "othershop"},
			"goes_relay_refund": {"tool": refunds, "url": url, "mode": "relay", "credential": relayToken, "audience": url, "app": "acmeshop", "amount_argument": "amount", "amount_unit": "EUR", "amount_scale": 2},
			"asks_relay_refund": {"tool": noCurrency, "url": url, "mode": "relay", "credential": relayToken, "audience": url, "app": "acmeshop", "amount_argument": "amount", "amount_unit": "EUR", "amount_scale": 2},
			"asks_other_refund": {"tool": noCurrency, "url": "http://" + other + "/", "mode": "verify", "audience": "http://" + other + "/", "app": "othershop", "amount_argument": "amount", "amount_unit": "EUR", "amount_scale": 2},
			"goes_other_refund": {"tool": refunds, "url": "http://" + other + "/", "mode": "verify", "audience": "http://" + other + "/", "app": "othershop", "amount_argument": "amount", "amount_unit": "EUR", "amount_scale": 2},
		} {
			c["name"], c["vendor_tool"], c["idempotency_argument"] = name, c["tool"], "op"
			if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, c); code != http.StatusCreated {
				t.Fatalf("connect %s: %d %v", name, code, out)
			}
			w := want[name]
			if w.gate, w.state = "limits", "forwarded"; strings.HasPrefix(name, "asks_") {
				w.gate, w.state = "asks", "held"
			}
			want[name] = w
			switch c["tool"] {
			case refunds, noCurrency:
				money = append(money, map[string]any{"action": name, "opens": []map[string]any{{"class": "money", "within": true}},
					"per_action_max": []map[string]any{{"quantity": "sum(amount)", "max": 5000}}})
			case deletes:
				grants = append(grants, map[string]any{"action": name, "opens": []map[string]any{{"class": "delete"}}})
			default:
				grants = append(grants, map[string]any{"action": name, "opens": []map[string]any{{"class": "irreversible"}}})
			}
		}
		agents["agt_third"] = key(map[string]any{"label": "agt_third", "agent_id": "agt_third", "roles": []string{"gateway_agent"}})
		if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-by-itself", "subject": "agt_third", "domain": "gateway", "on_exceed": "owner", "grants": grants,
			"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue the Card: %d %v", code, out)
		}
		if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-by-itself-money", "subject": "agt_third", "domain": "gateway", "on_exceed": "owner", "grants": money,
			"aggregates": []map[string]any{{"quantity": "sum(amount)", "limit": 5000, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue the Card with money: %d %v", code, out)
		}
		code, list := call(t, http.MethodGet, api+"/v1/me/mandates", owner, nil)
		if code != http.StatusOK {
			t.Fatalf("read the Cards: %d %v", code, list)
		}
		said := map[string]any{}
		for _, x := range list["mandates"].([]any) {
			if m, _ := x.(map[string]any); m["id"] == "card-by-itself" || m["id"] == "card-by-itself-money" {
				for _, g := range m["grants"].([]any) {
					g := g.(map[string]any)
					said[g["action"].(string)] = g["gate"]
				}
			}
		}
		for name, w := range want {
			args := map[string]any{"name": "half"}
			if strings.HasSuffix(name, "_refund") {
				args["amount"] = 1000
				if strings.HasPrefix(name, "goes_") {
					args["currency"] = "eur"
				}
			}
			state, _, text := ask("agt_third", name, "itself-"+name, args)
			if said[name] != w.gate || state != w.state {
				t.Errorf("%s: its Card says %v and its call is %q, want %q and %q: %s", name, said[name], state, w.gate, w.state, text)
			}
		}
		for _, name := range []string{"goes_relay_refund", "goes_other_refund"} {
			if state, _, text := ask("agt_third", name, "past-"+name, map[string]any{"name": "half", "amount": 4900, "currency": "eur"}); state != "held" {
				t.Errorf("%s past its total is %q: %s", name, state, text)
			}
		}
	})
}
