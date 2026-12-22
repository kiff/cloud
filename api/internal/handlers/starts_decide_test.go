package handlers_test

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/starts"
)

// unreadStarts can't be read.
type unreadStarts struct{ starts.Store }

func (unreadStarts) Waits(context.Context, string, string) (bool, error) {
	return false, errors.New("down")
}

// Invariant: nothing a new taf calls is allowed until its person starts it, whatever the call says of itself
// Category: authority
// Attack: a taf that waits asks for a call its signed Card allows, as a plain call, or as its version's own trial, which sends
// Refused: each, drawing nothing; one KIFF can't read is refused too. An agent never made waiting runs as before, and so does
// this one once it's started
func TestATafThatWaitsIsLetThroughNowhere(t *testing.T) {
	store := starts.NewMemoryStore()
	r := newSentTrialRig(t, handlers.WithProposalsStarts(store))
	agent := gatewayKey("refund-agent", "")
	if code, d := r.call(t, agent, "tc-never", 1000, ""); code != http.StatusOK || d.Outcome != "allowed" {
		t.Fatalf("an agent never made waiting: %d %+v", code, d)
	}
	drawn := r.used(t, "card-refunds")
	if err := store.Wait(t.Context(), r.tnt, "refund-agent", time.Now()); err != nil {
		t.Fatal(err)
	}
	for name, draft := range map[string]string{"a plain call": "", "its version's trial, which sends": "drf_try"} {
		if _, d := r.call(t, agent, "tc-waits-"+draft, 1000, draft); d.Outcome != "blocked" || !slices.Contains(d.Reasons, "waits_for_start") {
			t.Errorf("%s: %+v", name, d)
		}
	}
	if n := r.used(t, "card-refunds"); n != drawn {
		t.Errorf("while it waits it drew %d more", n-drawn)
	}
	if _, err := store.Start(t.Context(), r.tnt, "refund-agent", "alice", time.Now()); err != nil {
		t.Fatal(err)
	}
	if code, d := r.call(t, agent, "tc-started", 1000, ""); code != http.StatusOK || d.Outcome != "allowed" {
		t.Errorf("started: %d %+v", code, d)
	}

	down := newSentTrialRig(t, handlers.WithProposalsStarts(unreadStarts{}))
	if _, d := down.call(t, agent, "tc-unread", 1000, ""); d.Outcome != "blocked" || !slices.Contains(d.Reasons, "start_unavailable") {
		t.Errorf("unreadable: %+v", d)
	}
}
