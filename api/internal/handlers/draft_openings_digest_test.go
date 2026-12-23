package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// What's shown is what's signed: a preview answers the openings KIFF fills
// as a digest, and a submit that confirms is taken only while KIFF fills
// exactly those. A class that changes between the preview and the submit, a
// digest that's missing while something would be filled, or one that was
// changed, is refused with read_again, and no Card is issued.
// Category: authority
// Attack: an owner's submit confirms openings KIFF filled after the preview they read
func TestASubmitConfirmsOnlyTheOpeningsItsPreviewShowed(t *testing.T) {
	t.Parallel()
	tools := classedTools{"refund": {Class: "irreversible"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	preview := func() string {
		t.Helper()
		rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}})
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		d, _ := out["openings_digest"].(string)
		if rr.Code != http.StatusOK || d == "" {
			t.Fatalf("a preview: %d %s", rr.Code, rr.Body.String())
		}
		return d
	}
	submit := func(digest string) (int, map[string]any) {
		body := map[string]any{"agent_id": "sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}}
		if digest != "" {
			body["openings_digest"] = digest
		}
		return r.submit(admin(), body)
	}
	issued := func() int {
		ms, _ := r.store.List(t.Context(), "t1")
		return len(ms)
	}

	read := preview()
	if read == openingsDigest(nil, nil, nil) {
		t.Fatal("a preview that fills an opening answers the digest of nothing")
	}

	// The class changes between the preview and the submit: the opening
	// KIFF would fill isn't the one the owner read.
	tools["refund"] = tooloutcome.ToolClass{Class: "irreversible", Opens: []tooloutcome.ToolOpening{{Argument: "reason", Value: "duplicate"}}}
	if code, out := submit(read); code != http.StatusConflict || out["error"] != errReadAgain {
		t.Fatalf("a class changed since the preview: %d %v", code, out)
	}
	tools["refund"] = tooloutcome.ToolClass{Class: "irreversible"}

	// Missing while something would be filled, or changed: refused.
	if code, out := submit(""); code != http.StatusConflict || out["error"] != errReadAgain {
		t.Fatalf("no digest, something to fill: %d %v", code, out)
	}
	if code, out := submit("sha256:" + read[len(read)-8:] + read[len("sha256:"):len(read)-8]); code != http.StatusConflict || out["error"] != errReadAgain {
		t.Fatalf("a changed digest: %d %v", code, out)
	}
	if code, out := submit(openingsDigest(nil, nil, nil)); code != http.StatusConflict || out["error"] != errReadAgain {
		t.Fatalf("the digest of nothing, something to fill: %d %v", code, out)
	}
	if n := issued(); n != 0 {
		t.Fatalf("a refused submit issued %d Cards", n)
	}

	// Equal: taken, and the Card in force opens what the preview showed.
	if code, out := submit(preview()); code != http.StatusCreated {
		t.Fatalf("the digest the preview answered: %d %v", code, out)
	}
	ms, _ := r.store.List(t.Context(), "t1")
	if len(ms) != 1 || len(ms[0].Grants[0].Opens) != 1 || ms[0].Grants[0].Opens[0].Class != "irreversible" {
		t.Fatalf("the Card in force: %+v", ms)
	}
}

// Nothing filled is a digest too, never an absent one, and a submit that
// fills nothing needs none. A submit that doesn't confirm (an agent's) needs
// none either: the owner reads its openings in the draft before the
// fingerprint. A digest it does carry is still held to.
func TestNothingFilledIsADigestAndAnAgentsDraftNeedsNone(t *testing.T) {
	t.Parallel()
	tools := classedTools{"refund": {Class: "write"}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	// It says how long a question waits, so KIFF writes nothing on it.
	whole := func(id, agent string) map[string]any {
		c := cardMax(id, agent, 10000)
		c["hold_expiry"] = "1h"
		return c
	}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "sam", "cards": []any{whole("sam-refund", "sam")}})
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	if out["openings_digest"] != openingsDigest(nil, nil, nil) {
		t.Fatalf("a preview that fills nothing: %s", rr.Body.String())
	}
	if code, out := r.submit(admin(), map[string]any{"agent_id": "sam", "cards": []any{whole("sam-refund", "sam")}}); code != http.StatusCreated {
		t.Fatalf("an owner's submit that fills nothing, no digest: %d %v", code, out)
	}

	tools["refund"] = tooloutcome.ToolClass{Class: "irreversible"}
	if code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 10000)}}); code != http.StatusCreated || out["status"] != "draft" {
		t.Fatalf("an agent's draft, no digest: %d %v", code, out)
	}
	if code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 10000)}, "openings_digest": openingsDigest(nil, nil, nil)}); code != http.StatusConflict || out["error"] != errReadAgain {
		t.Fatalf("an agent's draft with a digest KIFF doesn't fill: %d %v", code, out)
	}
}

// The digest is the openings filled, in order: the Card, the action, and each
// opening's class, argument and value. A grant that names its own openings
// isn't KIFF's fill.
func TestTheOpeningsDigestNamesEachFilledOpening(t *testing.T) {
	enc := func(b mandateBody) json.RawMessage { raw, _ := json.Marshal(b); return raw }
	before := []json.RawMessage{enc(mandateBody{ID: "c1", Grants: []mandateGrantBody{{Action: "send"}, {Action: "own", Opens: []mandateOpeningBody{{Class: "money"}}}}})}
	fill := func(arg, value string) []json.RawMessage {
		return []json.RawMessage{enc(mandateBody{ID: "c1", Grants: []mandateGrantBody{
			{Action: "send", Opens: []mandateOpeningBody{{Class: "irreversible", Argument: arg, Value: value}}},
			{Action: "own", Opens: []mandateOpeningBody{{Class: "money"}}}}})}
	}
	whole, narrow, other := openingsDigest(before, fill("", ""), nil), openingsDigest(before, fill("operation", "finalize"), nil), openingsDigest(before, fill("operation", "void"), nil)
	if whole == narrow || narrow == other || whole == openingsDigest(nil, nil, nil) {
		t.Errorf("digests: %s %s %s", whole, narrow, other)
	}
	if openingsDigest(before, before, nil) != openingsDigest(nil, nil, nil) {
		t.Error("nothing filled isn't the digest of nothing")
	}
	if narrow != openingsDigest(before, fill("operation", "finalize"), nil) {
		t.Error("the same fill gives another digest")
	}
}

// A first start's preview is read before its batch connects, so the batch's
// tools have no stored class yet: the gateway sends them as connecting
// would store them, and the preview fills from them. The submit after the
// batch fills from the stored ones, and the digest the owner signed holds.
// A class only on the preview's side is never stored: a submit while it
// isn't is refused.
// Category: authority
// Attack: a batch's preview shows no openings, and the submit after the batch fills one the owner never read
func TestABatchsPreviewFillsWithTheClassesItsToolsWillHave(t *testing.T) {
	t.Parallel()
	tools := classedTools{}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	body := map[string]any{"agent_id": "sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}, "contract": refundCentsYAML,
		"classes": map[string]any{"refund": map[string]any{"class": "irreversible"}}}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body)
	var out map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &out)
	digest, _ := out["openings_digest"].(string)
	if rr.Code != http.StatusOK || digest == "" || digest == openingsDigest(nil, nil, nil) || !strings.Contains(mustJSON(t, out["cards"]), `"opens":[{"class":"irreversible"}]`) {
		t.Fatalf("a batch's preview with its tools' classes: %d %s", rr.Code, rr.Body.String())
	}
	submit := func() (int, map[string]any) {
		return r.submit(admin(), map[string]any{"agent_id": "sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}, "openings_digest": digest})
	}
	if code, out := submit(); code != http.StatusConflict || out["error"] != errReadAgain {
		t.Fatalf("before the batch stored the class: %d %v", code, out)
	}
	tools["refund"] = tooloutcome.ToolClass{Class: "irreversible"}
	if code, out := submit(); code != http.StatusCreated {
		t.Fatalf("after the batch: %d %v", code, out)
	}

	// Classes go with a contract, name its tools, and are one of the five.
	for name, b := range map[string]map[string]any{
		"no contract":   {"agent_id": "sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}, "classes": map[string]any{"refund": map[string]any{"class": "irreversible"}}},
		"another tool":  {"agent_id": "sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}, "contract": refundCentsYAML, "classes": map[string]any{"wipe": map[string]any{"class": "irreversible"}}},
		"another class": {"agent_id": "sam", "cards": []any{cardMax("sam-refund", "sam", 10000)}, "contract": refundCentsYAML, "classes": map[string]any{"refund": map[string]any{"class": "harmless"}}},
	} {
		if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: %d %s", name, rr.Code, rr.Body.String())
		}
	}
}
