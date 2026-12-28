package handlers

import (
	"context"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/contract"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

type nobodyWaitsKey struct{}

// withNobodyWaits marks ctx as deciding a call that its caller says nobody waits for: a schedule's check, a set-up's first look. KIFF knows
// the key and not the program behind it, so the word only ever does less than the same call without it.
func withNobodyWaits(ctx context.Context) context.Context {
	return context.WithValue(ctx, nobodyWaitsKey{}, true)
}

func nobodyWaits(ctx context.Context) bool {
	b, _ := ctx.Value(nobodyWaitsKey{}).(bool)
	return b
}

// notMade refuses a call that nobody waits for, with a code alone: no figure, no term of a Card and no reason, so nobody learns a Card by asking.
func (h *ProposalsHandler) notMade(ctx context.Context, id auth.Identity, prop kiffproposal.ActionProposal, code string) proposalResponse {
	reasons := []string{code}
	h.recordOutcome(ctx, id, prop, outcomeBlocked, reasons)
	return proposalResponse{ProposalID: prop.ID, Outcome: string(outcomeBlocked), Reasons: reasons, Message: "not made, since nobody waits for it: " + code}
}

// notMadeCode is why a call that nobody waits for isn't made, by what its Cards decided.
func notMadeCode(d mandate.Decision) string {
	switch {
	case d.Outcome == mandate.OutcomeOwnerRequired || d.Outcome == mandate.OutcomeCounted:
		return contract.NotMadeAsksFirst
	case d.Outcome == mandate.OutcomeLimitReached && d.Quantity.Kind == mandate.KindCount:
		return contract.NotMadeCountSpent
	}
	return contract.NotMadeRefused
}
