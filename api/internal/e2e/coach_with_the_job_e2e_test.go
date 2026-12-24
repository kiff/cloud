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

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/testdb"
	"github.com/kiff/cloud/contract"
)

// Invariant: a job's one yes gives Coach exactly the tools its card showed, at KIFF's own address, with one signature
// Category: authority
// Attack: KIFF is told to go on before the yes, or with a tool of the caller's own; their Cards come before they're connected;
// what asks first goes ahead; the yes gives them again once it's carried out
// Refused: each, on the binaries KIFF ships; with the yes, a look goes ahead and a task waits for the owner
func TestAJobsOneYesGivesCoachItsTools(t *testing.T) { givesCoachItsTools(t, true) }

// The same on an account as new as its person: nothing connected, no contract, and a first job that needs no app.
func TestAFirstJobWithNoAppGivesCoachItsTools(t *testing.T) { givesCoachItsTools(t, false) }

func givesCoachItsTools(t *testing.T, app bool) {
	t.Helper()
	if os.Getenv("KIFF_E2E") != "1" {
		t.Skip("set KIFF_E2E=1 (and KIFF_TEST_POSTGRES_URL) to run the end-to-end test")
	}
	dbURL := testdb.URL(t)
	if dbURL == "" {
		t.Skip("set " + testdb.EnvVar)
	}
	given := contract.CoachWithJob()
	schema := json.RawMessage(`{"type":"object","properties":{"tafs_op":{"type":"string"}}}`)
	tools := []map[string]any{{"name": "taf_offering", "inputSchema": schema, "readOnlyHint": true}}
	for _, g := range given {
		listed, _ := contract.CoachListed(g.Tool)
		tools = append(tools, map[string]any{"name": g.Tool, "inputSchema": schema, "readOnlyHint": listed.Kind == contract.CoachRead})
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
	relay, control := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay)
	start(t, toolBin, nil, "http://"+control+"/calls", "-addr", control, "-tools", toolsFile)
	relayURL, coachURL := "http://"+relay+"/mcp/"+tenantID+"/grt_job", "http://"+control+"/v1/mcp"
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	coach := []string{"KIFF_CONTROL_HOSTS=http://" + control, "KIFF_COACH_URL=" + coachURL, "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text", "KIFF_DATABASE_URL=" + dbURL}
	start(t, apiBin, append([]string{"KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed()}, coach...), "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	credentials := make([]byte, 32)
	_, _ = rand.Read(credentials)
	start(t, gwBin, append([]string{"KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(credentials),
		"KIFF_API_URL=http://" + apiAddr, "KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true"}, coach...), "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr
	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	setup := key(map[string]any{"label": "Coach", "agent_id": auth.SetupAgentID, "roles": []string{"setup_reader"}})
	phone := ownerPhoneOf(t, api, owner).token

	// The job: an app of the account's own, and the Card for it; or one that needs none.
	job := map[string]any{"agent_id": "rae", "label": "Rae", "no_tools": true}
	if app {
		job = map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{map[string]any{"id": "rae-reads", "subject": "rae",
			"domain": "gateway", "grants": []any{map[string]any{"action": "get_client"}}, "aggregates": []any{map[string]any{"quantity": "count", "limit": 50, "window": "calendar_day"}}}}}
		connectTheJobsApp(t, gw, connector, relayURL)
	}
	code, draft := call(t, http.MethodPost, api+"/v1/me/agent-drafts", setup, job)
	if code != http.StatusCreated {
		t.Fatalf("the job's draft: %d %v", code, draft)
	}
	at := api + "/v1/me/agent-drafts/" + draft["id"].(string)
	code, read := call(t, http.MethodGet, at+"?coach=1", phone, nil)
	shown, _ := read["coach"].(map[string]any)
	if code != http.StatusOK || shown["digest"] != contract.CoachDigest(given) {
		t.Fatalf("the card: %d %v", code, read)
	}

	goOn := func(body map[string]any) (int, map[string]any) {
		return call(t, http.MethodPost, gw+"/v1/connections/coach", phone, body)
	}
	if code, out := goOn(map[string]any{}); code != http.StatusOK || len(out["connected"].([]any)) != 0 {
		t.Fatalf("before the yes: %d %v", code, out)
	}
	if code, out := approved(t, api, owner, tenantID, "/v1/me/agent-drafts/"+draft["id"].(string)+"/confirm", map[string]any{"version": draft["version"], "coach": shown["digest"]}); code != http.StatusOK {
		t.Fatalf("the one yes: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, api+"/v1/me/coach-given/cards", phone, map[string]any{}); code != http.StatusConflict {
		t.Errorf("Cards before the tools: %d %v", code, out)
	}
	if code, out := goOn(map[string]any{"connections": []any{map[string]any{"name": "taf_offering", "url": coachURL, "tool": "taf_offering", "mode": "verify", "audience": coachURL,
		"control": true, "read_only": true, "idempotency_argument": "tafs_op"}}}); code != http.StatusForbidden {
		t.Errorf("a tool the yes didn't name: %d %v", code, out)
	}
	if code, out := goOn(map[string]any{}); code != http.StatusCreated || len(out["connected"].([]any)) != len(given) || len(out["cards"].([]any)) == 0 {
		t.Fatalf("what the yes gave: %d %v", code, out)
	}
	n := 0
	use := func(tool string) (state, sent, raw string) {
		n++
		code, out := call(t, http.MethodPost, gw+"/mcp", setup, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{}}})
		b, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		state, _ = kiff["state"].(string)
		sent, _ = kiff["sent"].(string)
		if code != http.StatusOK {
			t.Errorf("%s: %d", tool, code)
		}
		return state, sent, string(b)
	}
	for _, g := range given {
		state, sent, raw := use(g.Tool)
		if ahead := g.ADay > 0; ahead && sent != "yes" || !ahead && (state != "held" || sent != "no") {
			t.Errorf("%s, %d a day and then it's %s: %s", g.Tool, g.ADay, g.Past, raw)
		}
	}
	// It's carried out: nothing more waits on that yes, and it gives nothing again.
	if code, out := call(t, http.MethodGet, api+"/v1/me/coach-given", phone, nil); code != http.StatusOK || len(out["tools"].([]any)) != 0 {
		t.Errorf("still to connect: %d %v", code, out)
	}
	if code, out := goOn(map[string]any{}); code != http.StatusOK || len(out["connected"].([]any)) != 0 || len(out["cards"].([]any)) != 0 {
		t.Errorf("again: %d %v", code, out)
	}
}

// connectTheJobsApp connects one look of an app, as the account's own connector does.
func connectTheJobsApp(t *testing.T, gw, connector, relayURL string) {
	t.Helper()
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "get_client", "url": relayURL, "tool": "get_client", "mode": "relay",
		"audience": relayURL, "read_only": true, "credential": "relay", "idempotency_argument": "idempotency_key"}); code != http.StatusCreated {
		t.Fatalf("connect the job's app: %d %v", code, out)
	}
}
