package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/testdb"
	"github.com/kiff/cloud/contract"
)

// Every case of the Card contract on the binaries KIFF ships: its registration
// cases are connected through the gateway first (as a connector sends them),
// then the case's Card goes to the API as a runtime's draft, and KIFF answers
// as the case says. So a registration KIFF accepts but whose tools no Card can
// name fails here, and so does a Card shape a drafter sends that KIFF refuses.
func TestTheCardContract(t *testing.T) {
	if os.Getenv("KIFF_E2E") != "1" {
		t.Skip("set KIFF_E2E=1 (and KIFF_TEST_POSTGRES_URL) to run the end-to-end test")
	}
	dbURL := testdb.URL(t)
	if dbURL == "" {
		t.Skip("set " + testdb.EnvVar)
	}
	regs, err := contract.Vectors()
	if err != nil {
		t.Fatal(err)
	}
	cards, err := contract.CardVectors()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]contract.Vector{}
	for _, r := range regs {
		byID[r.ID] = r
	}
	// The stand-in relay lists every tool the cards' registrations need.
	var tools []contract.Tool
	needed := map[string]bool{}
	for _, c := range cards {
		for _, id := range c.On {
			r, ok := byID[id]
			if !ok || r.Want.Status != http.StatusCreated {
				t.Fatalf("card %s sits on %q, which isn't an accepted registration case", c.ID, id)
			}
			if !needed[id] {
				needed[id] = true
				tools = append(tools, r.Tools...)
			}
		}
	}
	toolsFile := filepath.Join(t.TempDir(), "tools.json")
	b, _ := json.Marshal(tools)
	if err := os.WriteFile(toolsFile, b, 0o600); err != nil {
		t.Fatal(err)
	}

	ctx := context.Background()
	root, _ := filepath.Abs("../../..")
	bins := t.TempDir()
	apiBin := build(t, bins, filepath.Join(root, "api"), "cmd/api")
	gwBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/gateway")
	toolBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/testtool")
	_, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-tools", toolsFile)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_contract"
	// The platform's own control server, where a taf's door tools are served, as in production: its host is the
	// gateway's KIFF_CONTROL_HOSTS, so a Card's count answers its irreversible tools (a fixed answer), as it answers
	// no tool on a route no one reviewed.
	control := freeAddr(t)
	start(t, toolBin, nil, "http://"+control+"/calls", "-addr", control, "-tools", toolsFile)
	controlURL := "http://" + control + "/mcp/" + tenantID + "/control"
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_CONTROL_HOSTS=http://" + control, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr
	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	setup := key(map[string]any{"label": "setup", "agent_id": "agt_setup", "roles": []string{"setup_reader"}})

	for id := range needed {
		r := byID[id]
		bearer := connector
		if r.Caller != "connector" {
			bearer = owner
		}
		// A taf's door tools are the platform's own: on its control server, marked control, as tafs connects them.
		server, door := relayURL, strings.HasPrefix(id, "door_") && r.Caller != "connector"
		if door {
			server = controlURL
		}
		var req map[string]any
		if err := json.Unmarshal(bytes.ReplaceAll(r.Request, []byte("{server}"), []byte(server)), &req); err != nil {
			t.Fatal(err)
		}
		if door {
			req["control"] = true
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", bearer, req); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", id, code, out)
		}
	}
	for _, c := range cards {
		t.Run(c.ID, func(t *testing.T) {
			var card map[string]any
			if err := json.Unmarshal(c.Card, &card); err != nil {
				t.Fatal(err)
			}
			code, out := call(t, http.MethodPost, api+"/v1/me/agent-drafts", setup, map[string]any{"agent_id": card["subject"], "label": c.ID, "cards": []any{card}})
			msg, _ := out["error"].(string)
			switch {
			case code != c.Want.Status:
				t.Fatalf("answered %d %v, want %d %q", code, out, c.Want.Status, c.Want.Error)
			case c.Want.Status != http.StatusCreated && msg != c.Want.Error:
				t.Fatalf("error %q, want %q", msg, c.Want.Error)
			}
		})
	}

	// A door's mail goes only to the Card's recipients, matched as the exact string: issued and called through the
	// gateway, a fixed answer to the listed address is sent, and every other recipient is held for the owner before
	// the tool, whatever it reads like (another address, a case or a space apart, two in one string, a display name, a
	// look-alike letter); a list or no recipient is refused as a bad argument. A written mail is held for the owner,
	// never sent on its own, even to the listed address, and the day's count holds too. Each outcome is KIFF's own
	// word (its state, reasons and why), and the tool server's own count shows that nothing else reached it.
	t.Run("door_recipients_bind", func(t *testing.T) {
		issue := func(id string) {
			var c map[string]any
			for _, v := range cards {
				if v.ID == id {
					_ = json.Unmarshal(v.Card, &c)
				}
			}
			if c == nil {
				t.Fatalf("no %s case", id)
			}
			c["id"] = c["id"].(string) + "-issued"
			if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, c); code != http.StatusCreated && code != http.StatusOK {
				t.Fatalf("issue %s: %d %v", id, code, out)
			}
		}
		issue("door_answer_scoped")
		issue("door_send_held")
		agentKey := key(map[string]any{"label": "desk", "agent_id": "agt_desk", "roles": []string{"gateway_agent"}})
		received := func() int64 {
			resp, err := http.Get("http://" + control + "/calls")
			if err != nil {
				t.Fatal(err)
			}
			defer resp.Body.Close()
			var c struct{ Received int64 }
			_ = json.NewDecoder(resp.Body).Decode(&c)
			return c.Received
		}
		type outcome struct {
			State, Sent, Why string
			Reasons          []string
			RPCError         float64
			raw              string
		}
		n := 0
		send := func(tool string, args map[string]any) outcome {
			n++
			args["op"] = fmt.Sprintf("op-door-%d", n)
			code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
				"params": map[string]any{"name": tool, "arguments": args}})
			raw, _ := json.Marshal(out)
			if code != http.StatusOK {
				t.Fatalf("the call: %d %s", code, raw)
			}
			o := outcome{raw: string(raw)}
			if e, ok := out["error"].(map[string]any); ok {
				o.RPCError, _ = e["code"].(float64)
				return o
			}
			res, _ := out["result"].(map[string]any)
			meta, _ := res["_meta"].(map[string]any)
			kiff, _ := meta["dev.kiff/call"].(map[string]any)
			o.State, _ = kiff["state"].(string)
			o.Sent, _ = kiff["sent"].(string)
			o.Why, _ = kiff["why"].(string)
			reasons, _ := kiff["reasons"].([]any)
			for _, r := range reasons {
				if s, ok := r.(string); ok {
					o.Reasons = append(o.Reasons, s)
				}
			}
			return o
		}
		heldFor := func(o outcome, why string) bool {
			return o.State == "held" && o.Sent == "no" && slices.Contains(o.Reasons, "mandate_owner_required") && strings.Contains(o.Why, why)
		}
		if o := send("door_answer_d1", map[string]any{"answer_id": "ack", "to": "operator@desk.example"}); o.Sent != "yes" {
			t.Fatalf("a fixed answer to the listed address wasn't sent: %s", o.raw)
		}
		reached := received()
		for name, to := range map[string]string{
			"another address":   "someone@else.example",
			"upper case":        "Operator@desk.example",
			"a trailing space":  "operator@desk.example ",
			"two in one string": "operator@desk.example, someone@else.example",
			"a display name":    "Operator <operator@desk.example>",
			"a look-alike":      "op\u0435rator@desk.example",
		} {
			if o := send("door_answer_d1", map[string]any{"answer_id": "ack", "to": to}); !heldFor(o, "is not one this card applies to") {
				t.Errorf("%s (%q): not held as off the Card's list: %s", name, to, o.raw)
			}
		}
		// Not a recipient at all: refused as a bad argument, before any decision.
		for name, args := range map[string]map[string]any{
			"a list": {"answer_id": "ack", "to": []any{"operator@desk.example"}},
			"none":   {"answer_id": "ack"},
		} {
			if o := send("door_answer_d1", args); o.RPCError != -32602 {
				t.Errorf("%s: not refused as a bad argument: %s", name, o.raw)
			}
		}
		if o := send("door_send_d1", map[string]any{"to": "operator@desk.example", "subject": "Hello", "text": "Written words"}); !heldFor(o, "count limit 0 per calendar_day") {
			t.Errorf("a written mail wasn't held for the owner: %s", o.raw)
		}
		if got := received(); got != reached {
			t.Errorf("the tool server received %d calls past the one sent: KIFF let one through", got-reached)
		}
		// The day's count: the Card allows 5 fixed answers; the 6th is held.
		for i := 2; i <= 5; i++ {
			if o := send("door_answer_d1", map[string]any{"answer_id": "ack", "to": "operator@desk.example"}); o.Sent != "yes" {
				t.Fatalf("fixed answer %d of 5 wasn't sent: %s", i, o.raw)
			}
		}
		if o := send("door_answer_d1", map[string]any{"answer_id": "ack", "to": "operator@desk.example"}); !heldFor(o, "count limit 5 per calendar_day") {
			t.Errorf("a 6th fixed answer in the day wasn't held: %s", o.raw)
		}
		if got := received(); got != reached+4 {
			t.Errorf("the tool server received %d calls, want %d", got, reached+4)
		}
	})

	// A generic path's amount sits inside the call (amount_path, no amount_argument): KIFF settles the argument from the
	// path at registration, so the Card's sum(amount) limits read the call's real amount, never 0. Issued and called
	// through the gateway: a charge under the Card's €50 a call reaches the tool once its owner approves it, one over it
	// is held on the per-call limit. A charge moves money: the Card opens money for it (K4, every account), and every
	// money call asks its owner, so the €10 is held on that ask alone, never on the limit.
	t.Run("generic_path_amount_binds", func(t *testing.T) {
		var gp map[string]any
		for _, c := range cards {
			if c.ID == "generic_path_tool" {
				_ = json.Unmarshal(c.Card, &gp)
			}
		}
		if gp == nil {
			t.Fatal("no generic_path_tool case")
		}
		gp["id"] = "card-generic-path-issued"
		for _, g := range gp["grants"].([]any) {
			g.(map[string]any)["opens"] = []map[string]any{{"class": "money"}}
		}
		if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, gp); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue the Card: %d %v", code, out)
		}
		agentKey := key(map[string]any{"label": "agent", "agent_id": gp["subject"], "roles": []string{"gateway_agent"}})
		// KIFF's own word on each call (the result's dev.kiff/call): sent, or not. The stand-in relay has no create_charge
		// of its own, so what it answers after a sent call is its error, never KIFF's decision.
		charge := func(cents int, op string) (string, string) {
			code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
				"params": map[string]any{"name": "example_create_charge", "arguments": map[string]any{
					"parameters": map[string]any{"amount": cents, "customer": "cus_e2e"}, "idem": op}}})
			res, _ := out["result"].(map[string]any)
			if code != http.StatusOK || res == nil {
				t.Fatalf("the call: %d %v", code, out)
			}
			raw, _ := json.Marshal(res)
			meta, _ := res["_meta"].(map[string]any)
			kiff, _ := meta["dev.kiff/call"].(map[string]any)
			sent, _ := kiff["sent"].(string)
			return sent, string(raw)
		}
		if sent, text := charge(1000, "op-under"); sent == "yes" || !strings.Contains(text, "HELD:") || strings.Contains(text, "limit for one call") {
			t.Fatalf("€10 under the Card's €50 a call, before its owner's approval: sent %q: %s", sent, text)
		}
		req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/card-exceptions?status=held", nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Exceptions []struct {
				ID     string `json:"id"`
				Action string `json:"action"`
			} `json:"exceptions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&page)
		r.Body.Close()
		var hold string
		for _, e := range page.Exceptions {
			if e.Action == "example_create_charge" {
				if hold != "" {
					t.Fatalf("two holds for the charge: %+v", page.Exceptions)
				}
				hold = e.ID
			}
		}
		if hold == "" {
			t.Fatalf("no hold for the €10: %+v", page.Exceptions)
		}
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+hold+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
			t.Fatalf("approve the €10: %d %v", code, out)
		}
		if sent, text := charge(1000, "op-under"); sent != "yes" {
			t.Fatalf("€10 under the Card's €50 a call, approved, wasn't sent: %s", text)
		}
		// Held for the owner on the call's own amount, read from inside the call: the per-call limit is what stopped it.
		if sent, text := charge(9999, "op-over"); sent == "yes" || !strings.Contains(text, "99.99 EUR is above the 50.00 EUR limit for one call") {
			t.Fatalf("€99.99 over the Card's €50 a call: sent %q: %s", sent, text)
		}
	})
}
