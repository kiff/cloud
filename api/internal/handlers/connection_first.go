package handlers

import (
	"context"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/contract"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// A yes on a call whose app is signed out comes to nothing: the person is asked, says yes, and only then the connection refuses the
// call. So where a call would be held, the gateway asks its connection first. Making the hold and telling the person is one step
// here, so it takes two decisions: the first says that somebody would be asked and makes nothing (outcomeConnectionFirst), and the
// second is made from the start, by the Cards as they are then. The connection's word allows nothing: signed out ends the call, and
// any other answer, or none, leaves it to the second decision.

type connectionWord struct {
	first   bool
	refused string
}

type connectionWordKey struct{}

func withConnectionWord(ctx context.Context, first bool, refused string) context.Context {
	return context.WithValue(ctx, connectionWordKey{}, connectionWord{first: first, refused: refused})
}

func connectionWordFrom(ctx context.Context) connectionWord {
	w, _ := ctx.Value(connectionWordKey{}).(connectionWord)
	return w
}

func connectionRefusedFrom(ctx context.Context) string { return connectionWordFrom(ctx).refused }

// reasonConnectionSignedOut is the reason on a call that wasn't sent, nor put to anybody, since its app is signed out.
const reasonConnectionSignedOut = "connection_signed_out"

// connectionRefusal records a call whose connection said, before anybody was asked, that it takes none. Whatever code it's sent
// with, the call isn't sent: the word only ever does less.
func (h *ProposalsHandler) connectionRefusal(ctx context.Context, id auth.Identity, prop kiffproposal.ActionProposal) (proposalResponse, bool) {
	code := connectionRefusedFrom(ctx)
	if code == "" {
		return proposalResponse{}, false
	}
	reason, msg := "connection_refused", "the call's connection takes no call now, so it wasn't sent, and nobody was asked"
	if code == contract.CodeSignedOut {
		reason, msg = reasonConnectionSignedOut, "the call's app is signed out, so it wasn't sent, and nobody was asked"
	}
	reasons := []string{reason}
	h.recordOutcome(ctx, id, prop, outcomeBlocked, reasons)
	return proposalResponse{ProposalID: prop.ID, Outcome: string(outcomeBlocked), Reasons: reasons, Message: msg}, true
}
