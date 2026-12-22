package handlers

import (
	"context"
	"errors"
	"log/slog"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// WithProposalsAgents reads which agents are tafs, so a taf keeps its own list
// with no Card (ownListCall). nil: every such call needs one.
func WithProposalsAgents(s agents.Store) ProposalsOption {
	return func(h *ProposalsHandler) { h.agents = s }
}

// ownListCall says whether d, on req, a call KIFF's gateway marked as one on the
// caller's own list (GatewayOwnListParam, read only from a call it signed), is
// no refusal: the caller is a taf and no Card covers the call. Its list is the
// taf's to keep. Nothing leaves the platform by it, it reaches and charges no
// one, and it deletes nothing.
//
// Only while the call is that and no more: a read or a write, at its floor too,
// reaching no one, with nobody to ask first. A person's own "ask me each time"
// on the tool, a hold on the run or a saved sign-in keeps it needing a Card. So
// does a Card for it that ran out or was withdrawn: that never lets a taf do
// more than while it was in force.
//
// It is decided from the call, not the contract, so it holds for every taf at
// once. An agent of the account's own keeps needing a Card, and so does any
// agent whose record can't be read.
//
// Where it needs one for a reason its person can act on, why is that reason's
// code (words.Reasons): "No Card covers this tool" alone would send them to
// sign one for a list that needs none.
func (h *ProposalsHandler) ownListCall(ctx context.Context, tenant, agent string, req mandate.Request, d mandate.Decision) (runs bool, why string) {
	if !classFrom(ctx).ownList || d.Outcome != mandate.OutcomeNotCovered {
		return false, ""
	}
	taf, err := isTaf(ctx, h.agents, tenant, agent)
	switch {
	case err != nil:
		h.logger.WarnContext(ctx, "proposals: whether an agent is a taf couldn't be read; its list needs a Card",
			slog.String("tenant", tenant), slog.String("err", err.Error()))
		return false, reasonOwnListNotATaf
	case !taf:
		return false, ""
	case req.OwnerAsk == words.OwnerAskSealedFill:
		return false, reasonOwnListSavedSignIn
	case req.OwnerAsk == words.OwnerAskEachCall && classFrom(ctx).eachCallWhy == "" && plainClass(req.Class):
		return false, reasonOwnListAsksFirst
	}
	return req.OwnerAsk == "" && plainClass(req.Class) && (req.ClassFloor == "" || plainClass(req.ClassFloor)) && !req.ReachesUnbound, ""
}

// Why a call on a taf's own list needs a Card after all, beside
// reasonNoMandateIssued: the person asked to be asked first, and KIFF asks only
// through a Card; the call uses a sign-in they saved; KIFF couldn't read that
// the caller is one of their tafs.
const (
	reasonOwnListAsksFirst   = "own_list_asks_first"
	reasonOwnListSavedSignIn = "own_list_saved_sign_in"
	reasonOwnListNotATaf     = "own_list_not_a_taf"
)

func plainClass(class string) bool { return class == mandate.ClassRead || class == mandate.ClassWrite }

// isTaf says whether agent is one of tenant's tafs, and not archived.
func isTaf(ctx context.Context, s agents.Store, tenant, agent string) (bool, error) {
	if s == nil || agent == "" {
		return false, nil
	}
	a, err := s.Get(ctx, tenant, agent)
	if errors.Is(err, agents.ErrNotFound) {
		return false, nil
	}
	return err == nil && a.Kind == agents.KindTaf && a.ArchivedAt == nil, err
}
