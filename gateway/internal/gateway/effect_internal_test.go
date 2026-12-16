package gateway

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/kiff/cloud/gateway/internal/invocation"
)

// reconcileSpy is an API that only records which calls were reconciled.
type reconcileSpy struct {
	API
	reconciled []string
}

func (s *reconcileSpy) ReconcileEffects(_ context.Context, _, key string) error {
	s.reconciled = append(s.reconciled, key)
	return nil
}

// Invariant: a send handed to the person gives its Card's room back only once they declined it or let it lapse.
// Category: failure-modes
// Attack: a held call carries no-effect evidence (a write from another path), so reconciliation reads it as never sent
// Refused: while the hand is open, or once it was sent, the held call is never reconciled, whatever evidence it carries
//
// The call path clears the evidence for a held call today, so this early
// return is a second guard: this test is what keeps it.
func TestAHeldCallIsReconciledOnlyOnceItsHandEnded(t *testing.T) {
	evidence := json.RawMessage(`{"contract":"terminal_no_effect_v1","operation_id":"op-held"}`)
	for _, tc := range []struct {
		name, end string
		want      bool
	}{
		{"open hand", "", false},
		{"sent", HeldSent, false},
		{"declined", HeldDeclined, true},
		{"expired", HeldExpired, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spy := &reconcileSpy{}
			a := &agent{g: &Gateway{API: spy}, key: "agent-key"}
			a.reconcileEffects(context.Background(), invocation.Invocation{Key: "op-held", State: invocation.StateFailed,
				ConnectionHeld: "held_send", HeldHand: "hh_test1", HeldEnd: tc.end, NoEffectEvidence: evidence})
			if got := slices.Contains(spy.reconciled, "op-held"); got != tc.want {
				t.Fatalf("reconciled %v, want %v", spy.reconciled, tc.want)
			}
		})
	}
	// Without the hand, the same evidence is reconciled as before.
	spy := &reconcileSpy{}
	(&agent{g: &Gateway{API: spy}, key: "agent-key"}).reconcileEffects(context.Background(),
		invocation.Invocation{Key: "op-plain", NoEffectEvidence: evidence})
	if !slices.Contains(spy.reconciled, "op-plain") {
		t.Fatalf("a call with no-effect evidence and no hand was not reconciled: %v", spy.reconciled)
	}
}
