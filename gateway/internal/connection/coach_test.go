package connection_test

import (
	"github.com/kiff/cloud/gateway/internal/kiffapi"

	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// coachServer is the platform's control server as tafs cloud runs it: it
// lists Coach's tools by their names, listed or not.
type coachServer struct{}

func (coachServer) ListTools(context.Context) ([]mcp.Tool, error) {
	var tools []mcp.Tool
	for _, n := range []string{"tafs_state", "taf_dial", "taf_labels", "mission", "mission_create", "taf_secret", "version_install", "taf_task"} {
		tools = append(tools, mcp.Tool{Name: n, InputSchema: json.RawMessage(`{"type":"object","properties":{"idem":{"type":"string"}}}`)})
	}
	return tools, nil
}
func (coachServer) CallTool(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return mcp.TextResult("ok", false), nil
}

func coachToolServer(t *testing.T) *httptest.Server {
	srv := httptest.NewServer(&mcp.Server{Name: "tafs", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return coachServer{}, nil }})
	t.Cleanup(srv.Close)
	return srv
}

// Coach's own tools, on KIFF's fixed list, are connected with no new
// signature once the account's first consent gave Coach its tools (contract's
// coach.json): only listed names, only on the account's own control server,
// only where its Coach tools already are, never by a connector key, and the
// contract write only with apps/api's grant for exactly that contract.
func TestCoachsListedToolsConnectWithNoNewSignature(t *testing.T) {
	r := newRig(t, dev)
	open := coachToolServer(t)
	other := coachToolServer(t)
	gateway.SetControlHosts([]string{open.URL})
	t.Cleanup(func() { gateway.SetControlHosts(nil) })
	tool := func(name string, readOnly bool, url string) map[string]any {
		return map[string]any{"name": name, "url": url, "tool": name, "mode": "verify", "read_only": readOnly,
			"audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}
	}
	post := func(key, path string, b any) (int, string) {
		t.Helper()
		payload, _ := json.Marshal(b)
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+path, bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+key)
		if strings.HasSuffix(path, "/batch") && strings.HasPrefix(key, "phone-") {
			req.Header.Set("KIFF-Device-Signature", "t=ok")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}
	one := func(ts ...map[string]any) map[string]any { return map[string]any{"connections": ts} }

	// Before the first consent: no Coach tool is connected, so nothing is.
	if status, body := post("phone-a", "/v1/connections/coach", one(tool("taf_dial", false, open.URL))); status != http.StatusForbidden {
		t.Fatalf("before the first consent: %d %s", status, body)
	}
	// The first consent: the phone signs Coach's first batch.
	if status, body := post("phone-a", "/v1/connections/batch", one(tool("tafs_state", true, open.URL))); status != http.StatusCreated {
		t.Fatalf("first batch: %d %s", status, body)
	}
	// A listed tool, read mark as listed, where Coach's tools are: connected, unsigned.
	if status, body := post("phone-a", "/v1/connections/coach", one(tool("taf_dial", false, open.URL))); status != http.StatusCreated || !strings.Contains(body, `"connected":["taf_dial"]`) ||
		!strings.Contains(body, `"cards":[{"id":"coach-own","added":["web_read"]}]`) {
		t.Fatalf("listed: %d %s", status, body)
	}
	// Coach's Cards are grown once the tool is connected, and asking again
	// grows them if that failed, with the tool connected already.
	r.api.mu.Lock()
	grown := r.api.coachCards
	r.api.coachCardsErr = kiffapi.ErrUnavailable
	r.api.mu.Unlock()
	if grown != 1 {
		t.Fatalf("Coach's Cards were asked to grow %d times, want 1", grown)
	}
	if status, body := post("phone-a", "/v1/connections/coach", one(tool("taf_dial", false, open.URL))); status != http.StatusOK || !strings.Contains(body, `"already":["taf_dial"]`) || !strings.Contains(body, `"cards_error"`) {
		t.Fatalf("again, the Cards unavailable: %d %s", status, body)
	}
	r.api.mu.Lock()
	r.api.coachCardsErr = nil
	r.api.mu.Unlock()
	if conn, err := r.store.Get(context.Background(), "tenant-a", "taf_dial"); err != nil || !conn.Control {
		t.Fatalf("stored %+v %v", conn, err)
	}
	if got := r.api.coachGrants; len(got) != 1 {
		t.Fatalf("apps/api was asked for %d grants, want 1 for the one contract", len(got))
	}
	// Each granted write says what it replaces, as the grant was checked.
	if w := r.api.writeBefore; len(w) < 2 || w[len(w)-2] != "contract:c-before" || w[len(w)-1] != "targets:t-before" {
		t.Fatalf("the writes said they replace %v", w)
	}
	// Refused, connecting nothing: a tool not on the list, one that stays a
	// person's yes, a listed one with another read mark, one at another
	// address, and a connector key.
	// Each is the gateway's own refusal, before apps/api is asked for any grant.
	for name, tc := range map[string]struct {
		key  string
		body map[string]any
		why  string
	}{
		"unlisted":         {"phone-a", one(tool("taf_secret", false, open.URL)), "isn't on KIFF's list of Coach's own tools"},
		"a person's yes":   {"phone-a", one(tool("version_install", false, open.URL)), "isn't on KIFF's list of Coach's own tools"},
		"read mark":        {"phone-a", one(tool("taf_labels", true, open.URL)), "read mark isn't the one KIFF's list gives it"},
		"another address":  {"phone-a", one(tool("mission", false, other.URL)), "is connected only where Coach's tools already are"},
		"a connector key":  {"connector-a", one(tool("mission", false, open.URL)), "a connector key never connects Coach's tools"},
		"not control":      {"phone-a", one(map[string]any{"name": "mission", "url": open.URL, "tool": "mission", "mode": "verify", "audience": "https://tafs.example/mcp", "idempotency_argument": "idem"}), "every connection has control: true"},
		"not verify":       {"phone-a", one(map[string]any{"name": "mission", "url": open.URL, "tool": "mission", "mode": "relay", "audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}), "control is only for the account's own server: verify mode"},
		"under a new name": {"phone-a", one(map[string]any{"name": "mission", "url": open.URL, "tool": "taf_task", "mode": "verify", "audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}), "is connected only as the tool of that name"},
		// Nothing here is signed, so no draft rides on it.
		"with a draft":  {"phone-a", map[string]any{"connections": []any{tool("mission", false, open.URL)}, "draft": map[string]any{"agent_id": "setup"}}, "a draft is signed with the batch itself"},
		"with a notice": {"phone-a", map[string]any{"connections": []any{tool("mission", false, open.URL)}, "notice": map[string]any{"v": 1}}, "a draft is signed with the batch itself"},
	} {
		r.api.mu.Lock()
		asked := len(r.api.coachGrants)
		r.api.mu.Unlock()
		status, body := post(tc.key, "/v1/connections/coach", tc.body)
		if status < 400 || !strings.Contains(body, tc.why) {
			t.Fatalf("%s: %d %s", name, status, body)
		}
		r.api.mu.Lock()
		after := len(r.api.coachGrants)
		r.api.mu.Unlock()
		if after != asked {
			t.Fatalf("%s: apps/api was asked for a grant", name)
		}
	}
	for _, n := range []string{"taf_secret", "version_install", "taf_labels", "mission"} {
		if _, err := r.store.Get(context.Background(), "tenant-a", n); err == nil {
			t.Fatalf("%s was connected", n)
		}
	}
	// apps/api refusing the grant connects nothing.
	r.api.mu.Lock()
	r.api.coachRefuse = true
	r.api.mu.Unlock()
	if status, body := post("phone-a", "/v1/connections/coach", one(tool("mission_create", false, open.URL))); status < 400 {
		t.Fatalf("grant refused: %d %s", status, body)
	}
	if _, err := r.store.Get(context.Background(), "tenant-a", "mission_create"); err == nil {
		t.Fatal("connected without apps/api's grant")
	}
}
