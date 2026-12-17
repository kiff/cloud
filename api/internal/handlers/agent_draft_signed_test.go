package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
)

// Invariant: a signed batch's draft is submitted as the batch's signature
// would submit it on its own, and the notice its signer read is kept on it.
// The draft and the notice are read from the signed bytes alone.
// Category: authority
// Attack: a draft beside the signed body, a notice with no draft's words, a malformed notice, a device key's batch giving a key
// Refused: 400 for anything but {connections, draft, notice} with a draft and a well-formed notice; the device key alone gets critical_key_required
func TestABatchsDraftIsSubmittedAsItsSignatureAndKeepsItsNotice(t *testing.T) {
	r := newDraftRig(t)
	digest := strings.Repeat("0a", 32)
	batch := func(v any) []byte { b, _ := json.Marshal(v); return b }
	send := func(with auth.SignedWith, body []byte) (int, map[string]any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodPost, "/v1/me/agent-drafts/signed", bytes.NewReader(body))
		req = req.WithContext(auth.WithSignedWith(auth.WithIdentity(req.Context(), admin()), with))
		rec := httptest.NewRecorder()
		r.mux.ServeHTTP(rec, req)
		var out map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		return rec.Code, out
	}
	draft := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}}
	critical := auth.SignedWith{Key: auth.KeyCritical}

	for name, body := range map[string][]byte{
		"no draft":              batch(map[string]any{"connections": []any{}, "notice": map[string]any{"v": 2, "digest": digest}}),
		"draft not an object":   batch(map[string]any{"connections": []any{}, "draft": "rae"}),
		"a field beside":        batch(map[string]any{"connections": []any{}, "draft": draft, "cards": []any{}}),
		"notice v 0":            batch(map[string]any{"connections": []any{}, "draft": draft, "notice": map[string]any{"v": 0, "digest": digest}}),
		"notice digest short":   batch(map[string]any{"connections": []any{}, "draft": draft, "notice": map[string]any{"v": 2, "digest": "0a"}}),
		"notice digest upper":   batch(map[string]any{"connections": []any{}, "draft": draft, "notice": map[string]any{"v": 2, "digest": strings.ToUpper(digest)}}),
		"notice with its words": batch(map[string]any{"connections": []any{}, "draft": draft, "notice": map[string]any{"v": 2, "digest": digest, "text": "x"}}),
		"not JSON":              []byte("draft"),
	} {
		if code, out := send(critical, body); code != http.StatusBadRequest {
			t.Fatalf("%s: %d %v", name, code, out)
		}
	}
	if r.cardActive("rae-refund") {
		t.Fatal("a refused batch issued a Card")
	}

	// The device key alone gives a new agent nothing, as on its own submit.
	if code, out := send(auth.SignedWith{Key: auth.KeyDevice}, batch(map[string]any{"connections": []any{}, "draft": draft})); code != http.StatusForbidden || out["error"] != "critical_key_required" {
		t.Fatalf("device key: %d %v", code, out)
	}

	// The approval key: confirmed at once, with its notice.
	code, out := send(critical, batch(map[string]any{"connections": []any{map[string]any{"name": "relay_call"}}, "draft": draft, "notice": map[string]any{"v": 2, "digest": digest}}))
	notice, _ := out["notice"].(map[string]any)
	if code != http.StatusCreated || out["status"] != "confirmed" || notice["v"] != float64(2) || notice["digest"] != digest {
		t.Fatalf("approval key: %d %v", code, out)
	}
	if !r.cardActive("rae-refund") {
		t.Fatal("the signed batch's draft issued no Card")
	}
	d, err := r.drafts.Get(context.Background(), "t1", out["id"].(string))
	if err != nil || d.Notice == nil || d.Notice.V != 2 || d.Notice.Digest != digest {
		t.Fatalf("stored %+v %v", d.Notice, err)
	}
	// Read back, the draft serves it.
	rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+d.ID, nil)
	if rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), `"notice":{"digest":"`+digest+`","v":2}`) {
		t.Fatalf("read: %d %s", rr.Code, rr.Body.String())
	}

	// A draft with no notice keeps none, and a submit to agent-drafts
	// itself never carries one.
	other := map[string]any{"agent_id": "sam", "label": "Sam", "cards": []any{card("sam-refund", "sam")}}
	if code, out := send(critical, batch(map[string]any{"connections": []any{}, "draft": other})); code != http.StatusCreated || out["notice"] != nil {
		t.Fatalf("no notice: %d %v", code, out)
	}
	if code, out := r.submit(admin(), map[string]any{"agent_id": "kim", "label": "Kim", "cards": []any{card("kim-refund", "kim")}, "notice": map[string]any{"v": 2, "digest": digest}}); code != http.StatusBadRequest {
		t.Fatalf("a notice on agent-drafts itself: %d %v", code, out)
	}
}
