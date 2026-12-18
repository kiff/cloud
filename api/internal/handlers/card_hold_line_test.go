package handlers

import (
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
