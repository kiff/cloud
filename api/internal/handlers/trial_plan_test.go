package handlers_test

import (
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/handlers"
)

// Invariant: a tried version's call, which is sent when its Cards allow it, needs a plan as any call does
// Category: authority
// Attack: an account with no plan has its agent make the call as a trial its owner confirmed, to have it sent anyway
// Refused: plan_not_started, drawing nothing on the trial's Cards; with a plan the same call is allowed
func TestATrialThatSendsNeedsAPlan(t *testing.T) {
	agent := gatewayKey("refund-agent", "")
	for name, c := range map[string]struct{ reason, outcome string }{
		"no plan": {"plan_not_started", "limit_exceeded"}, "a plan": {"", "allowed"},
	} {
		r := newSentTrialRig(t, handlers.WithProposalsMeterLimits(&stubMeterLimits{reason: c.reason}))
		for call, draft := range map[string]string{"tc-plain": "", "tc-trial": "drf_try"} {
			if _, d := r.call(t, agent, call, 1000, draft); d.Outcome != c.outcome || c.reason != "" && !slices.Contains(d.Reasons, c.reason) {
				t.Errorf("%s, %s: %+v", name, call, d)
			}
		}
		if n := r.used(t, "card-refunds~trial-t1"); c.reason != "" && n != 0 {
			t.Errorf("%s: the trial's Cards were drawn on: %d", name, n)
		}
	}
}
