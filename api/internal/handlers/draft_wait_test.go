package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: a question waits as long as the Card its owner signed says, and a new Card that says nothing says a day before it's signed
// Category: authority
// Attack: a draft leaves the wait out: its owner reads one figure and signs another, or KIFF writes a day on a Card after its signature
// Refused: the wait in force is the wait in the lines read: a day, in the signed digest; ten minutes, unread and never rewritten, where the digest doesn't hold it; the Card's own on a revision; and none on a Card that refuses
func TestAQuestionWaitsAsLongAsTheOwnerRead(t *testing.T) {
	t.Parallel()
	const day, ten = "within 1 day", "within 10 minutes"
	lineOf := func(v map[string]any) string { return mustJSON(t, jsonObjects(v["cards"])[0]["lines"]) }
	newCard := func(edit func(map[string]any)) map[string]any {
		c := cardMax("sam-refund", "sam", 10000)
		c["on_exceed"] = "owner"
		if edit != nil {
			edit(c)
		}
		return c
	}
	inForce := func(r *draftRig) mandate.Mandate {
		t.Helper()
		ms, err := r.store.List(t.Context(), "t1")
		if err != nil || len(ms) != 1 {
			t.Fatalf("Cards in force: %v %v", ms, err)
		}
		return ms[0]
	}
	preview := func(r *draftRig, c map[string]any) map[string]any {
		t.Helper()
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "sam", "cards": []any{c}})
		var out map[string]any
		if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &out) != nil {
			t.Fatalf("preview: %d %s", rr.Code, rr.Body.String())
		}
		return out
	}

	r := newDraftRig(t)
	p := preview(r, newCard(nil))
	if p["openings_digest"] == openingsDigest(nil, nil, nil) || !strings.Contains(lineOf(p), day) {
		t.Fatalf("a new Card that says no wait: %s %v", lineOf(p), p["openings_digest"])
	}
	code, out := r.submit(admin(), map[string]any{"agent_id": "sam", "cards": []any{newCard(nil)}, "openings_digest": p["openings_digest"]})
	if code != http.StatusCreated || !strings.Contains(lineOf(out), day) || inForce(r).HoldFor() != mandate.DefaultHoldExpiry {
		t.Fatalf("signed as read: %d %s, in force %v", code, lineOf(out), inForce(r).HoldFor())
	}

	// Signed with nothing that says a day: an app that hasn't read it. The Card stays as signed.
	r = newDraftRig(t)
	code, out = r.submit(admin(), map[string]any{"agent_id": "sam", "cards": []any{newCard(nil)}})
	if code != http.StatusCreated || !strings.Contains(lineOf(out), ten) || inForce(r).HoldFor() != mandate.UnsaidHoldExpiry {
		t.Fatalf("signed unread: %d %s, in force %v", code, lineOf(out), inForce(r).HoldFor())
	}
	// Its revision keeps its own wait, and says so.
	if p := preview(r, newCard(nil)); !strings.Contains(lineOf(p), ten) {
		t.Fatalf("a revision that says no wait: %s", lineOf(p))
	}

	// Signed by one who may not confirm it, and saying no digest: the same, nothing is written after a signature.
	r = newDraftRig(t)
	if code, out = r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "sam", "cards": []any{newCard(nil)}}); code != http.StatusCreated || !strings.Contains(lineOf(out), ten) {
		t.Fatalf("signed, for another to confirm: %d %s", code, lineOf(out))
	}

	coach := func(r *draftRig, c map[string]any) (int, map[string]any) { // by its key, with no signature
		rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "sam", "cards": []any{c}})
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	// Coach's draft waits for its owner to read it: the day is on it, and it's what they confirm.
	r = newDraftRig(t)
	code, out = coach(r, newCard(nil))
	if code != http.StatusCreated || !strings.Contains(lineOf(out), day) || jsonObjects(out["cards"])[0]["hold_expiry"] != "24h" {
		t.Fatalf("Coach's draft: %d %v", code, out)
	}
	// What the job needs is said in its place.
	code, out = coach(r, newCard(func(c map[string]any) { c["hold_expiry"] = "3h" }))
	if code != http.StatusCreated || !strings.Contains(lineOf(out), "within 3 hours") {
		t.Fatalf("the job's own wait: %d %s", code, lineOf(out))
	}
	// One that refuses asks nobody, so nothing waits.
	p = preview(r, newCard(func(c map[string]any) { c["on_exceed"] = "refuse" }))
	if _, has := jsonObjects(p["cards"])[0]["hold_expiry"]; has || strings.Contains(lineOf(p), words.Of(words.EN).EachCallAsks) || strings.Contains(lineOf(p), "answer within") {
		t.Fatalf("a Card that refuses: %v", p["cards"])
	}
}

// Invariant: on the direct route too, the wait a person reads before they sign is the wait in force
// Category: authority
// Attack: a Card with no wait is previewed as ten minutes and issued with a day, or a change that names none is previewed as ten minutes over a Card that keeps its three hours
// Refused: the preview's line says the wait that issuing the same body leaves, for a new Card and for a change
func TestAPreviewSaysTheWaitThatIssuingLeaves(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t)
	send := func(path string, c map[string]any) string {
		t.Helper()
		rr := doApproved(t, r.mux, admin(), http.MethodPost, path, c)
		if rr.Code/100 != 2 {
			t.Fatalf("%s: %d %s", path, rr.Code, rr.Body.String())
		}
		return rr.Body.String()
	}
	for _, step := range []struct {
		name, wait, says string
		seconds          int64
	}{
		{"a new Card that names none", "", "within 1 day", 86400},
		{"a change that names one", "3h", "within 3 hours", 10800},
		{"a change that names none", "", "within 3 hours", 10800},
	} {
		c := cardMax("sam-refund", "sam", 10000)
		c["on_exceed"] = "owner"
		if step.wait != "" {
			c["hold_expiry"] = step.wait
		}
		if said := send("/v1/me/mandates/preview", c); !strings.Contains(said, step.says) {
			t.Errorf("%s: the preview says %s", step.name, said)
		}
		var issued map[string]any
		if err := json.Unmarshal([]byte(send("/v1/me/mandates", c)), &issued); err != nil || jsonInt(issued["hold_expiry_seconds"]) != step.seconds {
			t.Errorf("%s: issued with %v s, %v", step.name, issued["hold_expiry_seconds"], err)
		}
	}
}
