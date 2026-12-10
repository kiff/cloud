package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/testdb"
)

// A run asks KIFF to hold a call for its owner (KIFF-Hold): another call in
// its task didn't go through. For a relay tool (planque's browse_act) and a
// tool on any other server alike, through gateway → permitGate → decide:
//   - the call is held, and the agent reads only that it waits for the
//     owner's approval;
//   - the owner reads why, in their language: another call in this task
//     didn't go through, never the unreviewed call's "can't tell";
//   - a retry without the header is still held (a retry never asks less
//     than its hold), and nothing reaches the tool;
//   - once the owner approves, the retry goes once, and its next retry
//     doesn't go again;
//   - the same operation with other arguments is refused.
func TestARunsHoldWaitsForItsOwnerThroughTheGateway(t *testing.T) {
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

	tools := func(names ...string) string {
		f := filepath.Join(t.TempDir(), "tools.json")
		var list []string
		for _, name := range names {
			list = append(list, `{"name":"`+name+`","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"op":{"type":"string"}}}}`)
		}
		if err := os.WriteFile(f, []byte(`[`+strings.Join(list, ",")+`]`), 0o600); err != nil {
			t.Fatal(err)
		}
		return f
	}
	// The stand-in planque, serving browse_act behind its transport credential
	// (and update_note, a write by its name, for the Card set to stop below).
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools("browse_act", "update_note"))
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"
	// Another server, not a relay, serving send_note (and update_note).
	other := freeAddr(t)
	start(t, toolBin, nil, "http://"+other+"/calls", "-addr", other, "-tools", tools("send_note", "update_note"))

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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_hold", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "act_relay", "url": relayURL, "tool": "browse_act",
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
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-run-hold", "subject": "agt_hold", "domain": "gateway",
		"grants": grants, "aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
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
	mcp := func(hold bool, name string, args map[string]any) (int, map[string]any, string) {
		t.Helper()
		b, _ := json.Marshal(map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": name, "arguments": args}})
		req, _ := http.NewRequest(http.MethodPost, gw+"/mcp", bytes.NewReader(b))
		req.Header.Set("Authorization", "Bearer "+agentKey)
		req.Header.Set("Content-Type", "application/json")
		if hold {
			req.Header.Set("KIFF-Hold", "owner")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		raw, _ := io.ReadAll(resp.Body)
		var out map[string]any
		_ = json.Unmarshal(raw, &out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		return resp.StatusCode, kiff, string(raw)
	}
	held := func(lang string) map[string]string {
		t.Helper()
		req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/card-exceptions?status=held", nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		req.Header.Set("Accept-Language", lang)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer r.Body.Close()
		var page struct {
			Exceptions []struct {
				ID, Action string
				ReasonText string `json:"reason_text"`
			} `json:"exceptions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&page)
		out := map[string]string{}
		for _, e := range page.Exceptions {
			out[e.Action] = e.ID + "\x00" + e.ReasonText
		}
		return out
	}
	const agentLine = "this call waits for the owner's approval"
	ownerLine := map[string]string{
		"en": "Another call in this task didn't go through, or KIFF doesn't know its outcome, so this one waits for your approval",
		"fr": "Un autre appel de cette tâche n'est pas passé, ou KIFF n'en connaît pas le résultat, donc celui-ci attend votre approbation",
	}
	// The run names each call (kiff_operation_id), so its retry is the same call.
	args := func(op, url string) map[string]any { return map[string]any{"url": url, "kiff_operation_id": op} }

	for _, c := range []struct{ name, addr, op string }{{"act_relay", relay, "op-hold-relay"}, {"send_note", other, "op-hold-note"}} {
		before := calls(c.addr)
		code, kiff, raw := mcp(true, c.name, args(c.op, "https://example.test/"))
		if code != http.StatusOK || kiff["state"] != "held" || kiff["sent"] != "no" || !strings.Contains(raw, agentLine) ||
			strings.Contains(raw, "didn't go through") || strings.Contains(raw, "can't tell") {
			t.Fatalf("%s with KIFF-Hold: %d %s", c.name, code, raw)
		}
		// The retry without the header: still held, nothing sent.
		if _, kiff, raw := mcp(false, c.name, args(c.op, "https://example.test/")); kiff["state"] != "held" || kiff["sent"] != "no" {
			t.Fatalf("%s's retry without the header: %s", c.name, raw)
		}
		if after := calls(c.addr); after != before {
			t.Fatalf("%s reached its tool while held: %d, was %d", c.name, after, before)
		}
	}
	// The owner reads why, on each hold.
	for lang, want := range ownerLine {
		h := held(lang)
		for _, a := range []string{"act_relay", "send_note"} {
			if _, reason, _ := strings.Cut(h[a], "\x00"); reason != want {
				t.Errorf("%s, %s's hold: %q, want %q", lang, a, reason, want)
			}
		}
	}
	// Approved: the retry, without the header, goes once.
	h := held("en")
	for _, c := range []struct{ name, addr, op string }{{"act_relay", relay, "op-hold-relay"}, {"send_note", other, "op-hold-note"}} {
		id, _, _ := strings.Cut(h[c.name], "\x00")
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+id+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
			t.Fatalf("approve %s: %d %v", c.name, code, out)
		}
		before := calls(c.addr)
		if _, kiff, raw := mcp(false, c.name, args(c.op, "https://example.test/")); kiff["sent"] == "no" || kiff["state"] == "held" {
			t.Fatalf("%s approved, its retry: %s", c.name, raw)
		}
		if after := calls(c.addr); after != before+1 {
			t.Fatalf("%s approved: %d calls, was %d", c.name, after, before)
		}
		mcp(false, c.name, args(c.op, "https://example.test/"))
		if again := calls(c.addr); again != before+1 {
			t.Fatalf("%s went again on another retry: %d calls, was %d", c.name, again, before)
		}
		// The same operation with other arguments isn't the call the owner approved.
		if _, kiff, raw := mcp(true, c.name, args(c.op, "https://other.test/")); kiff["sent"] != "no" || !strings.Contains(raw, "different arguments") {
			t.Fatalf("%s with other arguments: %s", c.name, raw)
		}
		if after := calls(c.addr); after != before+1 {
			t.Fatalf("%s with other arguments reached its tool: %d", c.name, after)
		}
	}

	// A Card set to stop: an unreviewed call (irreversible, so it asks on its
	// own) is refused with the run's hold exactly as without it, through the
	// relay and through another server; nothing is held or sent. The hold
	// only ever adds an ask.
	stopKey := key(map[string]any{"label": "agent-stop", "agent_id": "agt_stop", "roles": []string{"gateway_agent"}})
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-run-stop", "subject": "agt_stop", "domain": "gateway", "on_exceed": "refuse",
		"grants": grants, "aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card set to stop: %d %v", code, out)
	}
	heldBefore := len(held("en"))
	for _, c := range []struct{ name, addr string }{{"act_relay", relay}, {"send_note", other}} {
		before := calls(c.addr)
		for _, hold := range []bool{false, true} {
			saved := agentKey
			agentKey = stopKey
			code, kiff, raw := mcp(hold, c.name, args(fmt.Sprintf("op-stop-%s-%v", c.name, hold), "https://example.test/"))
			agentKey = saved
			if code != http.StatusOK || kiff["state"] != "refused" || kiff["sent"] != "no" {
				t.Fatalf("%s on a Card set to stop (hold %v): %d %s", c.name, hold, code, raw)
			}
		}
		if after := calls(c.addr); after != before {
			t.Fatalf("%s on a Card set to stop reached its tool: %d, was %d", c.name, after, before)
		}
	}
	if got := len(held("en")); got != heldBefore {
		t.Fatalf("a Card set to stop held a call: %d held, was %d", got, heldBefore)
	}

	// A Card set to stop, and a write whose tool asks its owner on every
	// call (its reviewed profile's ask_each_call): a write by its name and its
	// reviewed effect, so its class asks nothing and needs no opening:
	// only the tool's own code, sent beside the run's hold, refuses it.
	// It's refused with the hold as without it, through the relay and through
	// another server, and holds nothing. The same write without the ask goes.
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "act_relay_ask", "url": relayURL, "tool": "update_note",
		"mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's asking update_note: %d %v", code, out)
	}
	for _, name := range []string{"send_note_ask", "send_note_plain"} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": name, "url": "http://" + other + "/",
			"tool": "update_note", "mode": "verify", "audience": "http://" + other + "/", "idempotency_argument": "op"}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO gateway.profiles (tenant_id, revision, profile, profile_sha256, words_sha256, device_id, signed_at, created_by)
		SELECT $1, coalesce(max(revision), 0) + 1, '{"source":"catalog","operations":[
			{"tool":"act_relay_ask","kind":"write","effect":"writes","ask_each_call":true},
			{"tool":"send_note_ask","kind":"write","effect":"writes","ask_each_call":true},
			{"tool":"send_note_plain","kind":"write","effect":"writes"}]}', 'p', 'w', 'd', now(), 'owner'
		FROM gateway.profiles WHERE tenant_id = $1`, tenantID); err != nil {
		t.Fatalf("the profile: %v", err)
	}
	if tag, err := pool.Exec(ctx, `UPDATE gateway.tools SET profile_revision = (SELECT max(revision) FROM gateway.profiles WHERE tenant_id = $1)
		WHERE tenant_id = $1 AND name IN ('act_relay_ask', 'send_note_ask', 'send_note_plain')`, tenantID); err != nil || tag.RowsAffected() != 3 {
		t.Fatalf("point the tools at the profile: %v %v", tag, err)
	}
	var askGrants []map[string]any
	for _, a := range []string{"act_relay_ask", "send_note_ask", "send_note_plain"} {
		askGrants = append(askGrants, map[string]any{"action": a})
	}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-run-stop-ask", "subject": "agt_stop", "domain": "gateway", "on_exceed": "refuse",
		"grants": askGrants, "aggregates": []map[string]any{{"quantity": "count", "limit": 10, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card set to stop for the asking tools: %d %v", code, out)
	}
	stop := func(hold bool, name, op string) (int, map[string]any, string) {
		t.Helper()
		saved := agentKey
		agentKey = stopKey
		defer func() { agentKey = saved }()
		return mcp(hold, name, args(op, "https://example.test/"))
	}
	for _, c := range []struct{ name, addr string }{{"act_relay_ask", relay}, {"send_note_ask", other}} {
		before := calls(c.addr)
		for _, hold := range []bool{false, true} {
			code, kiff, raw := stop(hold, c.name, fmt.Sprintf("op-stop-%s-%v", c.name, hold))
			if code != http.StatusOK || kiff["state"] != "refused" || kiff["sent"] != "no" {
				t.Fatalf("%s, asking each call, on a Card set to stop (hold %v): %d %s", c.name, hold, code, raw)
			}
		}
		if after := calls(c.addr); after != before {
			t.Fatalf("%s, asking each call, on a Card set to stop reached its tool: %d, was %d", c.name, after, before)
		}
	}
	if got := len(held("en")); got != heldBefore {
		t.Fatalf("a Card set to stop held an asking call: %d held, was %d", got, heldBefore)
	}
	before := calls(other)
	if _, kiff, raw := stop(false, "send_note_plain", "op-stop-plain"); kiff["sent"] == "no" || kiff["state"] == "refused" || kiff["state"] == "held" {
		t.Fatalf("the same write without the ask, on a Card set to stop: %s", raw)
	}
	if after := calls(other); after != before+1 {
		t.Fatalf("the same write without the ask: %d calls, was %d", after, before)
	}

	// A hold nobody answers expires: its retry isn't sent, and the owner's
	// Activity says so in their words, never silence. Its expiry is the
	// Card's own (here moved to the past, as a sweep would find it).
	if _, kiff, raw := mcp(true, "send_note", args("op-hold-expires", "https://example.test/")); kiff["state"] != "held" {
		t.Fatalf("the hold that expires: %s", raw)
	}
	if tag, err := pool.Exec(ctx, `UPDATE cloud_meta.mandate_exceptions SET expires_at = now() - interval '1 second'
		WHERE tenant_id = $1 AND status = 'held' AND request->>'OwnerAsk' = 'run_record'`, tenantID); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("expire the hold: %v %v", tag, err)
	}
	before = calls(other)
	if _, kiff, raw := mcp(false, "send_note", args("op-hold-expires", "https://example.test/")); kiff["sent"] != "no" || kiff["state"] == "held" {
		t.Fatalf("an expired hold's retry: %s", raw)
	}
	if calls(other) != before {
		t.Fatalf("an expired hold reached its tool")
	}
	for lang, want := range map[string]string{"en": "Nobody answered it in time.", "fr": "Personne n'a répondu à temps."} {
		req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/activity", nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		req.Header.Set("Accept-Language", lang)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Calls []struct {
				Action  string `json:"action_name"`
				Outcome string `json:"outcome"`
				Reason  string `json:"reason"`
			} `json:"calls"`
		}
		_ = json.NewDecoder(r.Body).Decode(&page)
		r.Body.Close()
		found := false
		for _, c := range page.Calls {
			if c.Action == "send_note" && c.Reason == want && c.Outcome != "allowed" {
				found = true
			}
		}
		if !found {
			t.Errorf("%s: no Activity row says the expired hold wasn't sent: %+v", lang, page.Calls)
		}
	}
}
