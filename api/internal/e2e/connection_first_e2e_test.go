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

	"github.com/kiff/cloud/api/internal/testdb"
)

// A call that its Card holds, through gateway → permitGate → decide, for a relay's tool and for one on another server:
//   - where the relay says that its app is signed out, nobody is asked, nothing is sent, and the record says why;
//   - where it says that it's ready, or doesn't know the question, its person is asked as ever, and a yes sends it once;
//   - where it can't take the call as it's written, nobody is asked either, and its agent hears what to write;
//   - the other server is never asked, and its call waits as ever;
//   - what goes ahead by itself asks the relay nothing.
func TestAPersonIsAskedOnlyWhereTheAppIsSignedIn(t *testing.T) {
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

	const label = "ACMECRM_ADD_LABEL"
	tools := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(tools, []byte(`[{"name":"`+label+`","inputSchema":{"type":"object","properties":{"id":{"type":"string"},"label":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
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
	const agent = "agt_labels"
	taf := key(map[string]any{"label": agent, "agent_id": agent, "roles": []string{"gateway_agent"}})
	// asks_… waits for its person at each call, and runs_… goes ahead.
	for _, c := range []string{"in", "signed_out", "old", "not_whole"} {
		url := "http://" + relay + "/mcp/" + tenantID + "/grt_" + c
		for _, name := range []string{"asks_" + c, "runs_" + c} {
			if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": name, "url": url, "tool": label, "vendor_tool": label,
				"mode": "relay", "credential": relayToken, "audience": url, "idempotency_argument": "op", "app": "acmecrm"}); code != http.StatusCreated {
				t.Fatalf("connect %s: %d %v", name, code, out)
			}
		}
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "asks_other", "url": "http://" + other + "/", "tool": label, "vendor_tool": label,
		"mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "op", "app": "othercrm"}); code != http.StatusCreated {
		t.Fatalf("connect the other's: %d %v", code, out)
	}
	for id, c := range map[string]struct {
		limit int
		tools []string
	}{"card-asks": {0, []string{"asks_in", "asks_signed_out", "asks_old", "asks_other", "asks_not_whole"}}, "card-runs": {100, []string{"runs_signed_out"}}} {
		var grants []map[string]any
		for _, name := range c.tools {
			grants = append(grants, map[string]any{"action": name, "kind": "write", "kind_from": "person"})
		}
		card := map[string]any{"id": id, "subject": agent, "domain": "gateway", "on_exceed": "owner", "grants": grants,
			"aggregates": []map[string]any{{"quantity": "count", "limit": c.limit, "window": "calendar_day"}}}
		card["kinds_said"] = kindsSaidOf(t, ctx, pool, tenantID, id, card)
		if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue %s: %d %v", id, code, out)
		}
	}

	counts := func(addr string) (received, ready int64) {
		t.Helper()
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c struct{ Received, Ready int64 }
		_ = json.NewDecoder(resp.Body).Decode(&c)
		return c.Received, c.Ready
	}
	ask := func(tool string) (state, hold, text string) {
		t.Helper()
		code, out := call(t, http.MethodPost, gw+"/mcp", taf, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{"id": "rec-1", "label": tool, "kiff_operation_id": "op-" + tool}}})
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		of, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || of == nil {
			t.Fatalf("%s: %d %v", tool, code, out)
		}
		state, _ = of["state"].(string)
		hold, _ = of["exception_id"].(string)
		b, _ := json.Marshal(res)
		return state, hold, string(b)
	}
	waiting := func() int {
		t.Helper()
		code, out := call(t, http.MethodGet, api+"/v1/me/card-exceptions?status=held", owner, nil)
		if code != http.StatusOK {
			t.Fatalf("what waits: %d %v", code, out)
		}
		all, _ := out["exceptions"].([]any)
		return len(all)
	}

	// Signed out: nobody is asked, nothing reaches the app, and a second try says the same.
	for range 2 {
		state, hold, text := ask("asks_signed_out")
		received, ready := counts(relay)
		if hold != "" || state == "held" || !strings.Contains(text, `"signed_out"`) || !strings.Contains(text, "the app ended the sign-in") || received != 0 || ready != 1 || waiting() != 0 {
			t.Fatalf("on a signed-out app: %s, hold %q, %d received, asked %d times, %d wait: %s", state, hold, received, ready, waiting(), text)
		}
	}
	code, out := call(t, http.MethodGet, api+"/v1/me/activity", owner, nil)
	if b, _ := json.Marshal(out); code != http.StatusOK || !strings.Contains(string(b), "the app ended the sign-in") {
		t.Errorf("the record: %d %s", code, b)
	}

	// Not as it's written: the relay hears the call itself, nobody is asked, and nothing reaches the app.
	received, ready := counts(relay)
	state, hold, text := ask("asks_not_whole")
	if r, asked := counts(relay); hold != "" || state == "held" || !strings.Contains(text, `"may_place_an_order"`) || !strings.Contains(text, "say may_place_an_order in the step") || r != received || asked != ready+1 || waiting() != 0 {
		t.Fatalf("a call its relay can't take: %s, hold %q, %d received, asked %d times, %d wait: %s", state, hold, r, asked-ready, waiting(), text)
	}

	// Ready, and a relay that doesn't know the question: the person is asked, and a yes sends it once.
	for i, tool := range []string{"asks_in", "asks_old"} {
		state, hold, text := ask(tool)
		if received, ready := counts(relay); state != "held" || hold == "" || received != int64(i) || ready != int64(i+3) || waiting() != 1 {
			t.Fatalf("%s: %s, %d received, asked %d times, %d wait: %s", tool, state, received, ready, waiting(), text)
		}
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+hold+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
			t.Fatalf("%s, the yes: %d %v", tool, code, out)
		}
		for range 2 {
			state, _, text = ask(tool)
			if received, ready := counts(relay); state != "forwarded" || received != int64(i+1) || ready != int64(i+3) {
				t.Fatalf("%s, with its yes: %s, %d received, asked %d times: %s", tool, state, received, ready, text)
			}
		}
	}

	// Another server's is never asked, and waits as ever.
	if state, hold, text := ask("asks_other"); state != "held" || hold == "" {
		t.Fatalf("on another server: %s: %s", state, text)
	}
	if received, ready := counts(other); received != 0 || ready != 0 {
		t.Errorf("another server: %d received, asked %d times", received, ready)
	}

	// What goes ahead by itself asks nothing.
	_, before := counts(relay)
	if state, _, text := ask("runs_signed_out"); state != "forwarded" {
		t.Fatalf("one that goes ahead: %s: %s", state, text)
	}
	if _, after := counts(relay); after != before {
		t.Errorf("one that goes ahead asked its connection")
	}
}
