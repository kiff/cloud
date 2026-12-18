package connection_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
)

// One approval connects a batch's tools and submits the draft it carries:
// the gateway connects first (the draft's contract_digest is the contract
// after the batch), then hands apps/api the bytes exactly as the device
// signed them, under the grant that signature earned. A refusal of the
// draft keeps what was connected, and the batch sent again, signed again,
// finds the tools there and submits the draft.
func TestABatchsDraftIsSubmittedFromTheSignedBytesOnceItsToolsAreThere(t *testing.T) {
	r := newRig(t, dev)
	open := openToolServer(t)
	controlServers(t, open.URL)
	tool := func(name string) map[string]any {
		return map[string]any{"name": name, "url": open.URL, "tool": "refund", "mode": "verify",
			"audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}
	}
	draft := map[string]any{"agent_id": "taf-1", "label": "Phone line", "cards": []any{}}
	notice := map[string]any{"v": 2, "digest": strings.Repeat("ab", 32)}
	send := func(key, sig string, payload []byte) (int, map[string]json.RawMessage) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+"/v1/connections/batch", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+key)
		if sig != "" {
			req.Header.Set(kiffapi.DeviceSignatureHeader, sig)
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var out map[string]json.RawMessage
		_ = json.NewDecoder(resp.Body).Decode(&out)
		return resp.StatusCode, out
	}
	marshal := func(v any) []byte { b, _ := json.Marshal(v); return b }
	drafts := func() []fakeSignedDraft {
		r.api.mu.Lock()
		defer r.api.mu.Unlock()
		return append([]fakeSignedDraft(nil), r.api.signedDrafts...)
	}

	// Refused before anything is connected or submitted: a notice with no
	// draft, a draft that isn't one, and a draft from a session that signs
	// nothing (an API key's draft goes to agent-drafts itself).
	for name, c := range map[string]struct {
		key  string
		body any
	}{
		"notice without a draft": {"phone-a", map[string]any{"connections": []any{tool("relay_call")}, "notice": notice}},
		"draft not an object":    {"phone-a", map[string]any{"connections": []any{tool("relay_call")}, "draft": []any{}}},
		"draft from a key":       {"owner-a", map[string]any{"connections": []any{tool("relay_call")}, "draft": draft}},
		"connections left out":   {"phone-a", map[string]any{"draft": draft}},
		"no draft, no tools":     {"phone-a", map[string]any{"connections": []any{}}},
	} {
		if status, out := send(c.key, "t=ok", marshal(c.body)); status != http.StatusBadRequest {
			t.Fatalf("%s: %d %v", name, status, out)
		}
	}
	if conns, _ := r.store.List(context.Background(), "tenant-a"); len(conns) != 0 || len(drafts()) != 0 {
		t.Fatalf("a refused batch connected %d tools or submitted %d drafts", len(conns), len(drafts()))
	}

	// KIFF refuses the draft: the tools stay connected, and its answer is
	// the gateway's, with what was connected.
	r.api.mu.Lock()
	r.api.draftStatus, r.api.draftAnswer = http.StatusConflict, `{"error":"contract_changed"}`
	r.api.mu.Unlock()
	// Spaced as a phone might send it: the bytes apps/api gets are these.
	first := []byte(`{"connections": [` + string(marshal(tool("relay_call"))) + `], "draft": ` + string(marshal(draft)) + `, "notice": ` + string(marshal(notice)) + `}`)
	status, out := send("phone-a", "t=ok", first)
	if status != http.StatusConflict || string(out["connected"]) != `["relay_call"]` || !strings.Contains(string(out["draft"]), "contract_changed") {
		t.Fatalf("draft refused: %d %v", status, out)
	}
	got := drafts()
	if len(got) != 1 || !bytes.Equal(got[0].body, first) || got[0].grant != "kdg_test" || got[0].key != "phone-a" {
		t.Fatalf("apps/api was sent %+v, want the signed bytes under the grant", got)
	}

	// Signed again with the tools all there: an empty list, the draft alone.
	r.api.mu.Lock()
	r.api.draftStatus, r.api.draftAnswer = 0, ""
	r.api.mu.Unlock()
	again := marshal(map[string]any{"connections": []any{}, "draft": draft, "notice": notice})
	status, out = send("phone-a", "t=ok", again)
	if status != http.StatusCreated || string(out["connected"]) != `[]` || !strings.Contains(string(out["draft"]), `"drf_1"`) {
		t.Fatalf("draft alone: %d %v", status, out)
	}
	if got := drafts(); len(got) != 2 || !bytes.Equal(got[1].body, again) {
		t.Fatalf("the second submit sent %+v", got)
	}

	// The batch listing the tool already there: kept, and the draft submitted.
	withTool := marshal(map[string]any{"connections": []any{tool("relay_call")}, "draft": draft})
	status, out = send("phone-a", "t=ok", withTool)
	if status != http.StatusCreated || string(out["already"]) != `["relay_call"]` {
		t.Fatalf("tool already there: %d %v", status, out)
	}

	// KIFF unavailable for the draft: 503, the tools kept, said so.
	r.api.mu.Lock()
	r.api.draftDown = true
	r.api.mu.Unlock()
	status, out = send("phone-a", "t=ok", marshal(map[string]any{"connections": []any{tool("relay_text")}, "draft": draft}))
	if status != http.StatusServiceUnavailable || string(out["connected"]) != `["relay_text"]` || !strings.Contains(string(out["draft"]), "approve the batch again") {
		t.Fatalf("draft unavailable: %d %v", status, out)
	}

	// Unsigned, nothing reaches apps/api.
	n := len(drafts())
	if status, out := send("phone-a", "", marshal(map[string]any{"connections": []any{}, "draft": draft})); status != http.StatusForbidden || len(drafts()) != n {
		t.Fatalf("unsigned: %d %v", status, out)
	}
}
