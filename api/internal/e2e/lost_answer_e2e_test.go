package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/testdb"
)

// A change whose answer was lost, and a second one like it, through gateway → permitGate → decide, for a tool of a relay, which
// says itself that the app's answer was lost, and for one on another server, whose connection closes:
//   - the first is kept as not known;
//   - the second, asked by another taf on another connection of the same app, waits, and reaches nothing;
//   - the person is asked once, of the first, and a yes to the second itself is refused;
//   - after a No the second goes once; after a Yes it never does, and its taf is told that it's done;
//   - another change goes at once, and so does the same one asked for once the first is known;
//   - a look holds nothing and asks nobody, and its taf hears what the relay said of it; but a tool that's only marked as one,
//     which KIFF takes for a change, is held as any change.
func TestAChangeWhoseAnswerWasLostIsntSentTwice(t *testing.T) {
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

	// A change that reaches nobody, so that its Card lets it go.
	const label, look = "ACMECRM_ADD_LABEL", "ACMECRM_FIND_LABEL"
	tools := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(tools, []byte(`[{"name":"`+label+`","inputSchema":{"type":"object","properties":{"id":{"type":"string"},"label":{"type":"string"},"amount":{"type":"integer"},"op":{"type":"string"}}}},
		{"name":"`+look+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"id":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	relay, other := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools)
	base := "http://" + relay + "/mcp/" + tenantID + "/"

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
	agents := map[string]string{}
	for _, a := range []string{"agt_first", "agt_second"} {
		agents[a] = key(map[string]any{"label": a, "agent_id": a, "roles": []string{"gateway_agent"}})
		// Each taf has a connection of its own to the relay's app, and one to the other server's.
		url := base + "grt_" + a
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "said_" + a, "url": url, "tool": label, "vendor_tool": label,
			"mode": "relay", "credential": relayToken, "audience": url, "idempotency_argument": "op", "app": "acmecrm"}); code != http.StatusCreated {
			t.Fatalf("connect the relay's: %d %v", code, out)
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "cut_" + a, "url": "http://" + other + "/", "tool": label, "vendor_tool": label,
			"mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "op", "app": "othercrm"}); code != http.StatusCreated {
			t.Fatalf("connect the other's: %d %v", code, out)
		}
		// The same app's, where KIFF counts an amount on a record.
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "counted_" + a, "url": url, "tool": label, "vendor_tool": label,
			"mode": "relay", "credential": relayToken, "audience": url, "idempotency_argument": "op", "app": "acmecrm", "amount_argument": "amount", "resource_argument": "id"}); code != http.StatusCreated {
			t.Fatalf("connect the one with an amount: %d %v", code, out)
		}
		for name, c := range map[string]map[string]any{
			"looksaid_": {"url": url, "mode": "relay", "credential": relayToken, "audience": url, "app": "acmecrm"},
			"lookcut_":  {"url": "http://" + other + "/", "mode": "verify", "audience": "http://" + other + "/", "app": "othercrm"},
			// Marked a look, and destructive too: KIFF takes it for a change, and each call asks.
			"marked_": {"url": url, "mode": "relay", "credential": relayToken, "audience": url, "app": "acmecrm", "destructive_hint": true},
		} {
			c["name"], c["tool"], c["vendor_tool"], c["idempotency_argument"], c["read_only"] = name+a, look, look, "op", true
			if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, c); code != http.StatusCreated {
				t.Fatalf("connect %s: %d %v", name, code, out)
			}
		}
		// The person says that it's an ordinary change, as they read it on its Card.
		id := "card-" + a
		card := map[string]any{"id": id, "subject": a, "domain": "gateway",
			"grants": []map[string]any{{"action": "said_" + a, "kind": "write", "kind_from": "person"}, {"action": "cut_" + a, "kind": "write", "kind_from": "person"}, {"action": "counted_" + a, "kind": "write", "kind_from": "person"},
				{"action": "looksaid_" + a, "kind": "read", "kind_from": "person"}, {"action": "lookcut_" + a, "kind": "read", "kind_from": "person"},
				{"action": "marked_" + a, "opens": []map[string]any{{"class": "irreversible"}}}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
		card["kinds_said"] = kindsSaidOf(t, ctx, pool, tenantID, id, card)
		if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue %s's Card: %d %v", a, code, out)
		}
	}

	reached := func(addr string) int64 {
		t.Helper()
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c struct{ Received int64 }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Received
	}
	// change asks for one, and answers KIFF's state of the call, the hold it waits by, and what the taf reads.
	change := func(agent, tool, op string, args map[string]any) (state, hold, text string) {
		t.Helper()
		sent := map[string]any{"kiff_operation_id": op}
		for k, v := range args {
			sent[k] = v
		}
		code, out := call(t, http.MethodPost, gw+"/mcp", agents[agent], map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": tool + "_" + agent, "arguments": sent}})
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
	list := func(path, of string) []map[string]any {
		t.Helper()
		code, out := call(t, http.MethodGet, api+path, owner, nil)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", path, code, out)
		}
		var all []map[string]any
		raw, _ := out[of].([]any)
		for _, x := range raw {
			all = append(all, x.(map[string]any))
		}
		return all
	}

	for _, c := range []struct {
		tool, addr           string
		args, again, another map[string]any // the first, one like it, and another change
		happened             bool
	}{
		{"said", relay, map[string]any{"id": "lost-said-1", "label": "vip"}, map[string]any{"id": "lost-said-1", "label": "vip"}, map[string]any{"id": "lost-said-1", "label": "late"}, false},
		{"cut", other, map[string]any{"id": "lost-cut-1", "label": "vip"}, map[string]any{"id": "lost-cut-1", "label": "vip"}, map[string]any{"id": "lost-cut-1", "label": "late"}, true},
		// The same amount on the same record is one change, whatever else is worded otherwise.
		{"counted", relay, map[string]any{"id": "lost-said-2", "amount": 500, "label": "broken"}, map[string]any{"id": "lost-said-2", "amount": 500, "label": "it came broken"},
			map[string]any{"id": "lost-said-2", "amount": 600, "label": "broken"}, false},
		// The app keeps it until its owner approves it there: a second one like it waits, whatever became of the first.
		{"said", relay, map[string]any{"id": "lost-waits-1", "label": "vip"}, map[string]any{"id": "lost-waits-1", "label": "vip"}, map[string]any{"id": "lost-waits-1", "label": "late"}, false},
		{"counted", relay, map[string]any{"id": "lost-waits-2", "amount": 500, "label": "broken"}, map[string]any{"id": "lost-waits-2", "amount": 500, "label": "it came broken"},
			map[string]any{"id": "lost-waits-2", "amount": 600, "label": "broken"}, true},
	} {
		args := c.args
		op := c.tool + "-" + args["id"].(string)
		waits := strings.HasPrefix(args["id"].(string), "lost-waits-")
		if state, _, text := change("agt_first", c.tool, op+"-1", args); state != "unknown" || strings.Contains(text, "waits for its owner's approval") != waits {
			t.Fatalf("%s: the first is kept as %q: %s", c.tool, state, text)
		}
		before := reached(c.addr)
		if waiting := list("/v1/me/did-this-happen", "calls"); len(waiting) != 0 {
			t.Fatalf("%s: asked of a change nobody asked for again: %v", c.tool, waiting)
		}
		// Another change goes at once.
		if state, _, text := change("agt_second", c.tool, op+"-other", c.another); state != "forwarded" {
			t.Fatalf("%s: another change is %q: %s", c.tool, state, text)
		}
		before++
		args = c.again
		state, hold, text := change("agt_second", c.tool, op+"-2", args)
		if state != "held" || hold == "" {
			t.Fatalf("%s: one like it is %q: %s", c.tool, state, text)
		}
		if state, _, _ := change("agt_second", c.tool, op+"-2", args); state != "held" || reached(c.addr) != before {
			t.Fatalf("%s: its retry is %q, and the tool has %d calls, not %d", c.tool, state, reached(c.addr), before)
		}
		// One question, of the first.
		if held := list("/v1/me/card-exceptions?status=held", "exceptions"); len(held) != 0 {
			t.Fatalf("%s: a second question: %v", c.tool, held)
		}
		asked := list("/v1/me/did-this-happen", "calls")
		if len(asked) != 1 || asked[0]["agent"] != "agt_first" || asked[0]["amount_words"] != "" || strings.Contains(asked[0]["words"].(string), ":") {
			t.Fatalf("%s: the question: %v", c.tool, asked)
		}
		if said := asked[0]["status_words"].(string); strings.Contains(said, "waits for your approval at") != waits || strings.Contains(said, "lost") == waits {
			t.Fatalf("%s: where the first one is: %q", c.tool, said)
		}
		if code, out := approved(t, api, owner, tenantID, "/v1/me/card-exceptions/"+hold+"/approve-once", map[string]any{}); code != http.StatusConflict {
			t.Fatalf("%s: a yes to the second itself: %d %v", c.tool, code, out)
		}
		proposal := asked[0]["proposal"].(string)
		for again := range 2 { // answered again, the first answer stands
			if again > 0 {
				time.Sleep(1100 * time.Millisecond) // a request signed in the same second is the same request
			}
			if code, out := approved(t, api, owner, tenantID, "/v1/me/did-this-happen/"+proposal, map[string]any{"happened": c.happened}); code != http.StatusOK {
				t.Fatalf("%s: the answer: %d %v", c.tool, code, out)
			}
		}
		if left := list("/v1/me/did-this-happen", "calls"); len(left) != 0 {
			t.Fatalf("%s: still asked: %v", c.tool, left)
		}
		want := "forwarded"
		if c.happened {
			want = "refused"
		} else {
			before++
		}
		for range 2 {
			state, _, text = change("agt_second", c.tool, op+"-2", args)
			if state != want || reached(c.addr) != before {
				t.Fatalf("%s: after the answer it's %q, and the tool has %d calls, not %d: %s", c.tool, state, reached(c.addr), before, text)
			}
		}
		if c.happened && !strings.Contains(text, "the first one went through") {
			t.Fatalf("%s: its taf isn't told that it's done: %s", c.tool, text)
		}
		// The first is known: asking again is a second change.
		if state, _, text := change("agt_first", c.tool, op+"-3", args); state != "forwarded" || reached(c.addr) != before+1 {
			t.Fatalf("%s: a second change is %q: %s", c.tool, state, text)
		}
	}

	// A look whose answer was lost. The relay's own words reach its taf, and where nobody said anything KIFF says to ask again.
	for _, c := range []struct{ tool, addr, id, state, says string }{
		{"looksaid", relay, "lost-said-look", "forwarded", "Sent, and its end isn't known: answer_lost."},
		{"lookcut", other, "lost-cut-look", "unknown", "It only reads, so ask again"},
	} {
		args := map[string]any{"id": c.id}
		if state, _, text := change("agt_first", c.tool, c.tool+"-1", args); state != c.state || !strings.Contains(text, c.says) {
			t.Fatalf("%s: a lost look is %q: %s", c.tool, state, text)
		}
		before := reached(c.addr)
		if state, _, text := change("agt_first", c.tool, c.tool+"-2", args); state != "forwarded" || !strings.Contains(text, "Labelled") || reached(c.addr) != before+1 {
			t.Fatalf("%s: the look asked for again is %q: %s", c.tool, state, text)
		}
		if asked := list("/v1/me/did-this-happen", "calls"); len(asked) != 0 {
			t.Fatalf("%s: asked of a look: %v", c.tool, asked)
		}
	}

	// Its mark says that it only looks, and KIFF doesn't take the mark alone. The first got its yes and its answer was lost, so
	// the second is asked as "Did this happen?", and no yes to it can send it twice.
	args := map[string]any{"id": "lost-said-marked"}
	state, hold, text := change("agt_first", "marked", "marked-1", args)
	if state != "held" || hold == "" {
		t.Fatalf("a tool that its vendor marks destructive is %q: %s", state, text)
	}
	if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+hold+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
		t.Fatalf("its yes: %d %v", code, out)
	}
	if state, _, text = change("agt_first", "marked", "marked-1", args); state != "unknown" || strings.Contains(text, "only reads") {
		t.Fatalf("its lost answer is kept as %q: %s", state, text)
	}
	before := reached(relay)
	if state, hold, text = change("agt_second", "marked", "marked-2", args); state != "held" || hold == "" {
		t.Fatalf("a second one like it is %q: %s", state, text)
	}
	if asked := list("/v1/me/did-this-happen", "calls"); len(asked) != 1 || asked[0]["agent"] != "agt_first" {
		t.Fatalf("its question: %v", asked)
	}
	if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+hold+"/approve-once", owner, map[string]any{}); code != http.StatusConflict || reached(relay) != before {
		t.Fatalf("a yes to the second itself: %d %v, and the tool has %d calls, not %d", code, out, reached(relay), before)
	}
}
