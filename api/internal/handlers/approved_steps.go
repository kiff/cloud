package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/permit"
)

// ApprovedStepsPath is where tafs cloud reads how a draft stands before it acts on KIFF's word that it was approved.
const ApprovedStepsPath = "/v1/approved-steps/{tenant}"

// ApprovedSteps answers GET /v1/approved-steps/{tenant} for a receiver holding KIFF's own step for a draft of that account
// (permit.ApprovedStepType, checked against KIFF's keys, its issuer and its minute). The step names the draft, and the answer is about
// that one alone: what was approved by its version and its rules' digest, never its Cards or its words. It changes nothing.
type ApprovedSteps struct {
	Drafts agentdrafts.Store
	Iss    string
	Keys   []permit.PublicKey
	Now    func() time.Time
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
