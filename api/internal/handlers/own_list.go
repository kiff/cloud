package handlers

import (
	"context"
	"log/slog"
	"slices"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/mandate"
)

// WithProposalsAgents reads which agents are tafs, so a taf keeps its own list
// with no Card (ownListCall). nil: every such call needs one.
func WithProposalsAgents(s agents.Store) ProposalsOption {
	return func(h *ProposalsHandler) { h.agents = s }
}

// ownListCall says whether d, on a call KIFF's gateway marked as one on the
// caller's own list (GatewayOwnListParam, read only from a call it signed), is
// no refusal: the caller is a taf and no Card in force covers the call. Its list
// is the taf's to keep. Nothing leaves the platform by it, it reaches and charges
// no one, and it deletes nothing. An item Card withdrawn by a later version is
// no Card, so it refuses nothing. One in force still decides, as it was signed.
//
// It is decided from the call, not the contract, so it holds for every taf at
// once. An agent of the account's own keeps needing a Card, and so does any
// agent whose record can't be read.
func (h *ProposalsHandler) ownListCall(ctx context.Context, tenant, agent string, d mandate.Decision) bool {
	if !classFrom(ctx).ownList || d.Outcome != mandate.OutcomeNotCovered && d.Outcome != mandate.OutcomeExpired {
		return false
	}
	taf, err := isTaf(ctx, h.agents, tenant, agent)
	if err != nil {
		h.logger.WarnContext(ctx, "proposals: whether an agent is a taf couldn't be read; its list needs a Card",
			slog.String("tenant", tenant), slog.String("err", err.Error()))
	}
	return taf
}

// isTaf says whether agent is one of tenant's tafs, and not archived.
func isTaf(ctx context.Context, s agents.Store, tenant, agent string) (bool, error) {
	if s == nil || agent == "" {
		return false, nil
	}
	list, err := s.List(ctx, tenant)
	if err != nil {
		return false, err
	}
	return slices.ContainsFunc(list, func(a agents.Agent) bool {
		return a.ID == agent && a.Kind == agents.KindTaf && a.ArchivedAt == nil
	}), nil
}
