package handlers

import (
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/tenant"
)

// DeletionStepsPath is where tafs cloud and planque read an account's
// deletion state before they take one of KIFF's deletion steps.
const DeletionStepsPath = "/v1/deletion-steps/{tenant}"

// DeletionSteps answers GET /v1/deletion-steps/{tenant}: the account's
// deletion state, for a receiver holding KIFF's own step for that account
// (permit.DeletionStepType, checked against KIFF's keys, its issuer and its
// minute). Nothing else is taken, not a permit or a key, and the answer is
// that account's alone: its state, where its deletion came from and when its
// window ends.
type DeletionSteps struct {
	Tenants tenant.Store
	Iss     string
	Keys    []permit.PublicKey
	Now     func() time.Time
}

func (h DeletionSteps) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	id := r.PathValue("tenant")
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	if !ok || id == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "send KIFF's deletion step for the account", "code": "bad_step"})
		return
	}
	if _, err := permit.VerifyDeletionStep(strings.TrimSpace(token), h.Iss, id, h.Keys, now()); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "not KIFF's deletion step for this account", "code": "bad_step"})
		return
	}
	t, err := h.Tenants.Get(r.Context(), id)
	if errors.Is(err, tenant.ErrNotFound) {
		writeJSON(w, http.StatusOK, tenant.DeletionState{State: tenant.DeletionOther})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the account couldn't be read", "code": "state_unread"})
		return
	}
	writeJSON(w, http.StatusOK, tenant.DeletionStateOf(t))
}
