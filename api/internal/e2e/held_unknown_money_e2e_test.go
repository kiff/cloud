package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/testdb"
)

// A held call no review classed, with no amount read, says why it waits:
// KIFF can't tell what it does, whether it can be undone or whether it moves
// money or gives up money. For a relay tool (planque's browse_act) and a tool on any
// other server alike, through gateway → permitGate → decide: the owner reads
// the line as the hold's reason in their language, the agent reads KIFF's
// English for an ask as for any call that asks each time, and neither call
// reaches its tool. What hears of the hold is told the tool as people call
// it: by the title it was connected with, or else by its name in words.
//
// One account on K4's universal classes; one Card granting both tools,
// opening irreversible on both, and counting 10 calls a day. Both tools are
// irreversible by "unknown is closed": no rule knows either name and no one
// reviewed them, so each call asks its owner whatever the Card counts.
func TestAHeldUnreviewedIrreversibleCallSaysKIFFCantTellIfItMovesMoney(t *testing.T) {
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

	_, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)

	tools := func(name string) string {
		f := filepath.Join(t.TempDir(), "tools.json")
		if err := os.WriteFile(f, []byte(`[{"name":"`+name+`","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	// The stand-in planque, serving browse_act behind its transport credential.
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools("browse_act"))
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	// Another server, not a relay, serving send_note.
	other := freeAddr(t)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools("send_note"))

	// What hears of each hold, as an app's backend does.
	heard := make(chan map[string]any, 8)
	backend := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var e map[string]any
		_ = json.NewDecoder(r.Body).Decode(&e)
		heard <- e
	}))
	defer backend.Close()

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_ALLOW_PRIVATE_WEBHOOKS=true", "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_unknown", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "act_relay", "title": "Take a step on a site", "url": relayURL, "tool": "browse_act",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's browse_act: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "send_note", "url": "http://" + other + "/",
		"tool": "send_note", "mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "op"}); code != http.StatusCreated {
		t.Fatalf("connect send_note: %d %v", code, out)
	}
	var grants []map[string]any
	for _, a := range []string{"act_relay", "send_note"} {
		grants = append(grants, map[string]any{"action": a, "opens": []map[string]any{{"class": "irreversible"}}})
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-unknown-money", "subject": "agt_unknown", "domain": "gateway",
		"grants": grants, "aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	if code, out := call(t, http.MethodPost, api+"/v1/me/alert-targets", owner, map[string]any{"url": backend.URL, "outcomes": []string{"owner_required"}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("register what hears of holds: %d %v", code, out)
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
	// The agent's message is KIFF's English for an ask, as for any call that
	// asks each time: whether an amount was read isn't known where it's
	// written, so it never says "can't tell". The owner's reason says it.
	const agentLine = "every call of this tool waits for approval"

	// Each call is held for its owner, and neither reaches its tool.
	for i, c := range []struct{ name, addr string }{{"act_relay", relay}, {"send_note", other}} {
		before := calls(c.addr)
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": c.name, "arguments": map[string]any{"url": "https://example.test/", "op": fmt.Sprintf("op-unknown-%d", i)}}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || kiff["state"] != "held" || kiff["sent"] != "no" || !strings.Contains(string(raw), agentLine) || strings.Contains(string(raw), "can't tell") {
			t.Errorf("%s through the gateway: not held with KIFF's ask: %d %s", c.name, code, raw)
		}
		if after := calls(c.addr); after != before {
			t.Errorf("%s reached its tool: %d calls, was %d", c.name, after, before)
		}
	}

	// Each hold is told by its tool's title, beside the name in KIFF.
	want := map[string]string{"act_relay": "Take a step on a site", "send_note": "Send note"}
	for range 2 {
		select {
		case e := <-heard:
			hold, _ := e["hold"].(map[string]any)
			action, _ := e["action"].(string)
			if title, ok := want[action]; !ok || hold["title"] != title {
				t.Errorf("the alert of %q says %v, want %q", action, hold["title"], title)
			}
			delete(want, action)
		case <-time.After(20 * time.Second):
			t.Fatalf("no alert came for %v", want)
		}
	}

	// The owner reads why in their language, on each hold.
	for _, c := range []struct{ lang, want string }{
		{"en", "KIFF can't tell what this does, whether it can be undone or whether it moves money or gives up money, so it waits for your approval each time"},
		{"fr", "KIFF ne peut pas savoir ce que cela fait, si cela peut être annulé ni si cela déplace de l'argent ou renonce à de l'argent, donc cela attend votre approbation à chaque fois"},
	} {
		req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/card-exceptions?status=held", nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		req.Header.Set("Accept-Language", c.lang)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Exceptions []struct {
				Action     string `json:"action"`
				ReasonText string `json:"reason_text"`
			} `json:"exceptions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&page)
		r.Body.Close()
		seen := map[string]bool{}
		for _, e := range page.Exceptions {
			seen[e.Action] = true
			if e.ReasonText != c.want {
				t.Errorf("%s, %s's hold: %q, want %q", c.lang, e.Action, e.ReasonText, c.want)
			}
		}
		if !seen["act_relay"] || !seen["send_note"] {
			t.Errorf("%s: the holds: %+v", c.lang, page.Exceptions)
		}
	}
}
