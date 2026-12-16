package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// The Card as lines by category: a draft
// may carry the lines its owner reads. They're kept and served with it, its
// version names them, so a draft confirmed was the one read, and a draft
// whose lines say less than its Cards let through is refused by id, failing
// closed. A draft with none is drawn from its Cards as before.
// Category: authority
// Attack: a draft's lines understate what its Cards let through, and the owner confirms that
func TestADraftsLinesAreKeptVersionedAndNeverUnderstateItsCards(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t, WithMandatesToolTitles(classedTools{"refund": {Class: "money"}}))
	lines := []map[string]any{
		{"group": "goes_ahead", "category": "money", "words": "Refunds a payment, up to €150 each"},
		{"group": "cant", "category": "unclear", "words": "Anything it can't read clearly, it doesn't do"},
	}
	refund := card("rae-refund", "rae")
	refund["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money"}}

	code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refund}, "lines": lines})
	if code != http.StatusCreated {
		t.Fatalf("submit with lines: %d %v", code, d)
	}
	got, _ := json.Marshal(d["lines"])
	if !strings.Contains(string(got), `"category":"money"`) || !strings.Contains(string(got), "Refunds a payment, up to €150 each") {
		t.Fatalf("the draft's view doesn't carry its lines: %s", got)
	}
	stored, err := r.drafts.Get(t.Context(), "t1", d["id"].(string))
	if err != nil || len(stored.Lines) == 0 {
		t.Fatalf("the lines weren't kept: %v %s", err, stored.Lines)
	}
	cards, _ := json.Marshal([]any{refund})
	if v := d["version"].(string); v == agentdrafts.VersionOf("rae", "Rae", stored.Cards) || v != agentdrafts.VersionWithLines("rae", "Rae", stored.Cards, stored.Lines) {
		t.Errorf("the version doesn't name the lines: %s (cards %s)", v, cards)
	}

	// Money drawn as something the taf can't do, or left out, is refused: the owner would confirm less than the Card lets through.
	for _, under := range [][]map[string]any{
		{{"group": "cant", "category": "money", "words": "Never refunds"}, lines[1]},
		{lines[1]},
	} {
		if code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refund}, "lines": under}); code != http.StatusUnprocessableEntity ||
			!strings.Contains(out["error"].(string), "lines_understate") {
			t.Errorf("understated lines: %d %v", code, out)
		}
	}
	// Lines it can't read are refused before anything is kept.
	if code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refund},
		"lines": []map[string]any{{"group": "maybe", "category": "money", "words": "x"}}}); code != http.StatusBadRequest {
		t.Errorf("unreadable lines: %d %v", code, out)
	}
	// No lines: the version it always had, and no lines in its view.
	code, plain := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{refund}})
	if code != http.StatusCreated || plain["lines"] != nil {
		t.Fatalf("a draft with no lines: %d %v", code, plain)
	}
	if p, _ := r.drafts.Get(t.Context(), "t1", plain["id"].(string)); plain["version"] != agentdrafts.VersionOf("rae", "Rae", p.Cards) {
		t.Errorf("a draft with no lines changed its version: %v", plain["version"])
	}
}

// The lines are checked against the tools' classes KIFF enforces: when those
// can't be read, a draft with lines is refused, never taken unchecked.
func TestADraftsLinesAreRefusedWhenTheClassesCantBeRead(t *testing.T) {
	t.Parallel()
	r := newDraftRig(t, WithMandatesToolTitles(unreadableClasses{}))
	code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")},
		"lines": []map[string]any{{"group": "cant", "category": "unclear", "words": "Anything it can't read clearly, it doesn't do"}}})
	if code != http.StatusServiceUnavailable {
		t.Fatalf("lines with unreadable classes: %d %v", code, out)
	}
	_ = tooloutcome.ToolClass{}
}
