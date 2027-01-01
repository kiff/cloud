package handlers

import (
	"context"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/permit"
)

// ApprovedStepsPath is where tafs cloud reads how a draft stands before it acts on KIFF's word that it was approved.
const ApprovedStepsPath = "/v1/approved-steps/{tenant}"

// ApprovedSteps answers GET /v1/approved-steps/{tenant} for a receiver holding KIFF's own step for a draft of that account
// (permit.ApprovedStepType, checked against KIFF's keys, its issuer and its minute). The step names the draft, and the answer is about
// that one alone: what was approved by its version and its rules' digest, never its Cards or its words. It changes nothing.
//
// DELETE on the same path, with the same step, gives that yes back: the receiver made nothing of it, so the draft is spent and the
// Cards it issued are revoked, as when a person discards a confirmed draft. It only takes away, and only what nobody works under: a
// draft whose agent has a key, by that draft or from before it, or that revises Cards in force, stands as it is.
type ApprovedSteps struct {
	Drafts agentdrafts.Store
	Cards  agentdrafts.Cards
	// AgentKeys are the account's keys: an agent that has one is at work.
	AgentKeys interface {
		ListActive(ctx context.Context, tenant string) ([]auth.APIKeyRecord, error)
	}
	Iss  string
	Keys []permit.PublicKey
	Now  func() time.Time
}

func (h ApprovedSteps) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	var step permit.ApprovedStep
	if ok {
		var err error
		step, err = permit.VerifyApprovedStep(strings.TrimSpace(token), h.Iss, r.PathValue("tenant"), h.Keys, now())
		ok = err == nil
	}
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "send KIFF's approved step for the account", "code": "bad_step"})
		return
	}
	d, err := h.Drafts.Get(r.Context(), step.Tenant, step.Draft)
	switch {
	case errors.Is(err, agentdrafts.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such draft", "code": "no_draft"})
		return
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the draft could not be read", "code": "draft_unread"})
		return
	}
	if r.Method == http.MethodDelete {
		h.giveBack(w, r, d, now())
		return
	}
	retires := make([]string, len(d.Retires))
	for i, c := range d.Retires {
		retires[i] = c.ID
	}
	v := map[string]any{"id": d.ID, "agent_id": d.AgentID, "status": string(d.Status), "version": d.Version, "rules_digest": d.RulesDigest,
		"confirmed_by": d.ConfirmedBy, "confirmed_at": nil, "retires": retires}
	if d.ConfirmedAt != nil {
		v["confirmed_at"] = d.ConfirmedAt.UTC().Format(time.RFC3339)
	}
	writeJSON(w, http.StatusOK, v)
}

// yesGivenBack is who a draft says withdrew it, where its yes came to nothing and was given back: no person did.
const yesGivenBack = "kiff:approved-step"

func (h ApprovedSteps) giveBack(w http.ResponseWriter, r *http.Request, d agentdrafts.D, at time.Time) {
	stands := func() {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "that yes stands: its agent has its key, or it changes Cards in force, or nobody gave it", "code": "draft_stands"})
	}
	switch d.Status {
	case agentdrafts.Confirmed, agentdrafts.Discarding:
	case agentdrafts.Discarded: // given back already, or discarded by a person: nothing of it is in force
		w.WriteHeader(http.StatusNoContent)
		return
	default:
		stands()
		return
	}
	// Once begun it's finished, whoever hangs up: a draft left half taken back is settled by the sweep.
	ctx, cancel := context.WithTimeout(context.WithoutCancel(r.Context()), agentdrafts.ConfirmTimeout)
	defer cancel()
	keys, err := h.AgentKeys.ListActive(ctx, d.TenantID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the agent's keys could not be read; send it again", "code": "give_back_unfinished"})
		return
	}
	if slices.ContainsFunc(keys, func(k auth.APIKeyRecord) bool { return k.AgentID == d.AgentID }) {
		stands()
		return
	}
	was, err := h.Drafts.Discard(ctx, d.TenantID, d.ID, yesGivenBack, at)
	if errors.Is(err, agentdrafts.ErrState) {
		stands()
		return
	}
	if err == nil {
		err = agentdrafts.Undo(ctx, h.Drafts, h.Cards, was, at)
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the yes isn't given back whole yet; send it again", "code": "give_back_unfinished"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
