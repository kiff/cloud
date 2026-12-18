package handlers

import (
	"net/http"
	"slices"
	"testing"
	"time"
)

// A shown Card's wait for the owner reads as a Card in force serves it
// (hold_expiry_seconds) or as a draft's Card carries it (hold_expiry), so
// its lines say a wait the owner chose either way.
func TestShownHoldReadsADraftAndACardInForce(t *testing.T) {
	for _, c := range []struct {
		shown map[string]any
		want  time.Duration
	}{
		{map[string]any{"hold_expiry_seconds": float64(3600)}, time.Hour},
		{map[string]any{"hold_expiry": "24h"}, 24 * time.Hour},
		{map[string]any{"hold_expiry": " 90m "}, 90 * time.Minute},
		{map[string]any{"hold_expiry": "soon"}, 0},
		{map[string]any{}, 0},
	} {
		if got := shownHold(c.shown); got != c.want {
			t.Errorf("%v: %v, want %v", c.shown, got, c.want)
		}
	}
	c := shownCard(map[string]any{"on_exceed": "owner", "hold_expiry_seconds": float64(7200)}, cardTools{})
	if c.HoldFor != 2*time.Hour {
		t.Errorf("shownCard HoldFor = %v, want 2h", c.HoldFor)
	}
}

// A revision that leaves hold_expiry out keeps the Card in force's wait when
// issued (HoldExpiryKeep), so its lines say that wait, as the Card in force's
// do: the change sheet never shows the wait as gone, and the owner signs the
// term the issued Card keeps. A revision that sets one says its own.
func TestARevisionKeepsTheCardsWaitInItsLines(t *testing.T) {
	r := newDraftRig(t)
	c := card("rae-refund", "rae")
	c["on_exceed"] = "owner"
	c["hold_expiry"] = "1h"
	if code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{c}}); code != http.StatusCreated || d["status"] != "confirmed" {
		t.Fatalf("start rae: %d %v", code, d)
	}
	const hour = "A call that asks you is refused if you don't answer within 1 hour"
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 30000)}})
	if code != http.StatusCreated || d["revision"] != true {
		t.Fatalf("revision: %d %v", code, d)
	}
	shown := d["cards"].([]any)[0].(map[string]any)
	if !slices.Contains(shown["lines"].([]any), any(hour)) {
		t.Errorf("a revision keeping the wait: lines %v, want %q", shown["lines"], hour)
	}
	if cur := shown["current"].(map[string]any); !slices.Contains(cur["lines"].([]any), any(hour)) {
		t.Errorf("the Card in force: lines %v, want %q", cur["lines"], hour)
	}
	set := cardMax("rae-refund", "rae", 30000)
	set["hold_expiry"] = "24h"
	_, d = r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{set}})
	shown = d["cards"].([]any)[0].(map[string]any)
	if lines := shown["lines"].([]any); !slices.Contains(lines, any("A call that asks you is refused if you don't answer within 1 day")) || slices.Contains(lines, any(hour)) {
		t.Errorf("a revision setting its own wait: lines %v", lines)
	}
}

// The kept wait is for the lines alone: no draft serves it.
func TestTheKeptWaitIsNeverServed(t *testing.T) {
	r := newDraftRig(t)
	c := card("rae-refund", "rae")
	c["on_exceed"] = "owner"
	c["hold_expiry"] = "1h"
	r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{c}})
	_, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 30000)}})
	shown := d["cards"].([]any)[0].(map[string]any)
	if _, ok := shown[holdKeptKey]; ok {
		t.Errorf("the draft serves %s: %v", holdKeptKey, shown)
	}
	if _, ok := shown["hold_expiry_seconds"]; ok {
		t.Errorf("the draft serves hold_expiry_seconds: %v", shown)
	}
}
