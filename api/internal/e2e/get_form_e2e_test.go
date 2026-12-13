package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/testdb"
)

// A browser act that submits a form the driver marked as a GET to an https
// address is a write: it goes on the Card's count, through gateway →
// permitGate → decide, and reaches planque's browse_act. The same submit
// marked as a POST, or a GET to an http address, is irreversible: the Card
// leaves irreversible closed, so it's refused and never reaches the tool.
// Two unrelated pages: a shop's search button and a library catalogue's
// filter. Decided by the form's method and action, never a word on the page.
// A mark may also name what its form sends (the enctype, and each field's
// name with its count, never a value): a GET that does is a write the same
// way; one naming another enctype, or a value or a zero where a count
// goes, is irreversible.
// Through a connection that isn't a relay, the same browse_act names the
// browser app but the gateway keeps no app for it: the driver's mark isn't
// trusted there, so the GET submit and the POST are both irreversible,
// refused, and never reach that server.
func TestAGetFormSubmitIsAWriteThroughTheGateway(t *testing.T) {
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
		if err := os.WriteFile(f, []byte(`[{"name":"`+name+`","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"op":{"type":"string"},"steps":{"type":"array","items":{"type":"object"}}}}}]`), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	// The stand-in planque, serving browse_act behind its transport credential.
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools("browse_act"))
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	// Another server, not a relay, serving a tool of the same name.
	direct := freeAddr(t)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct, "-tools", tools("browse_act"))

	universal := "KIFF_K4_UNIVERSAL=" + tenantID + "@" + time.Now().Add(-time.Hour).UTC().Format(time.RFC3339)
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, universal, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, universal, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_search", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "act_relay", "url": relayURL, "tool": "browse_act",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "browser"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's browse_act: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "act_direct", "url": "http://" + direct + "/",
		"tool": "browse_act", "mode": "verify", "audience": "http://" + direct + "/", "idempotency_argument": "op", "app": "browser"}); code != http.StatusCreated {
		t.Fatalf("connect browse_act on a server that isn't a relay: %d %v", code, out)
	}
	// One Card that counts the act's writes and leaves irreversible closed:
	// a write goes on the Card's count, an irreversible act is refused.
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-search", "subject": "agt_search", "domain": "gateway",
		"grants": []map[string]any{{"action": "act_relay"}, {"action": "act_direct"}}, "aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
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
	act := func(tool, op string, form map[string]any, label string) (int, map[string]any, string) {
		t.Helper()
		step := map[string]any{"click": "b1", "label": label, "submits": true, "form": form}
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{"steps": []any{step}, "op": op}}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		return code, kiff, string(raw)
	}
	for i, c := range []struct {
		page, label string
		form        map[string]any
	}{
		{"a shop's search button", "Search", map[string]any{"method": "get", "action": "https://shop.example/search"}},
		{"a library catalogue's filter", "Apply", map[string]any{"method": "GET", "action": "https://catalogue.library.example/records"}},
		{"the shop's search, naming what it sends", "Search", fieldsMark("https://shop.example/search", urlencoded, map[string]any{"q": 1, "sort": 1})},
		{"the catalogue's filter, a box ticked twice", "Apply", fieldsMark("https://catalogue.library.example/records", urlencoded, map[string]any{"subject": 2, "year": 1})},
	} {
		before := calls(relay)
		code, kiff, raw := act("act_relay", fmt.Sprintf("op-get-%d", i), c.form, c.label)
		if code != http.StatusOK || kiff["sent"] == "no" || kiff["state"] == "held" || kiff["state"] == "refused" {
			t.Errorf("%s, a GET submit: %d %s", c.page, code, raw)
		}
		if after := calls(relay); after != before+1 {
			t.Errorf("%s: the tool saw %d calls, was %d", c.page, after, before)
		}
	}
	for i, c := range []struct {
		page, label string
		form        map[string]any
	}{
		{"the shop's form as a POST", "Search", map[string]any{"method": "post", "action": "https://shop.example/search"}},
		{"the catalogue's form over http", "Apply", map[string]any{"method": "get", "action": "http://catalogue.library.example/records"}},
		{"the shop's form naming a multipart body", "Search", fieldsMark("https://shop.example/search", "multipart/form-data", map[string]any{"q": 1})},
		{"the shop's form carrying a value for a count", "Search", fieldsMark("https://shop.example/search", urlencoded, map[string]any{"q": "usb-c cable"})},
		{"the catalogue's form with a field sent no times", "Apply", fieldsMark("https://catalogue.library.example/records", urlencoded, map[string]any{"subject": 0})},
	} {
		before := calls(relay)
		_, kiff, raw := act("act_relay", fmt.Sprintf("op-not-get-%d", i), c.form, c.label)
		if kiff["sent"] != "no" || kiff["state"] != "refused" || !strings.Contains(raw, "mandate_category_closed") {
			t.Errorf("%s: not refused as irreversible: %s", c.page, raw)
		}
		if after := calls(relay); after != before {
			t.Errorf("%s reached the tool", c.page)
		}
	}
	// Not a relay: the shop's GET search and its POST are both refused.
	for i, form := range []map[string]any{
		{"method": "get", "action": "https://shop.example/search"},
		{"method": "post", "action": "https://shop.example/search"},
		fieldsMark("https://shop.example/search", urlencoded, map[string]any{"q": 1}),
	} {
		before := calls(direct)
		_, kiff, raw := act("act_direct", fmt.Sprintf("op-direct-%d", i), form, "Search")
		if kiff["sent"] != "no" || kiff["state"] != "refused" || !strings.Contains(raw, "mandate_category_closed") {
			t.Errorf("not a relay, %s: not refused as irreversible: %s", form["method"], raw)
		}
		if after := calls(direct); after != before {
			t.Errorf("not a relay, %s reached the server", form["method"])
		}
	}
}

// urlencoded is the one enctype a form mark is given for.
const urlencoded = "application/x-www-form-urlencoded"

// fieldsMark is a GET mark that also names what its form sends: the
// enctype, and each name the form can send with the most times it can go
// out.
func fieldsMark(action, enctype string, fields map[string]any) map[string]any {
	return map[string]any{"method": "get", "action": action, "enctype": enctype, "fields": fields}
}
