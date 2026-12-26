package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/halts"
	"github.com/kiff/cloud/api/internal/permit"
)

// ResumeStepsPath is where tafs cloud reads where a halt stands before it
// acts on KIFF's word that it was lifted.
const ResumeStepsPath = "/v1/resume-steps/{tenant}"

// ResumeSteps answers GET /v1/resume-steps/{tenant} as GET on a halt does,
// for a receiver holding KIFF's own step for that account
// (permit.ResumeStepType, checked against KIFF's keys, its issuer and its
// minute). The step names the agent, or the whole account, and the answer is
// about that alone. Nothing else is taken, and it changes nothing.
type ResumeSteps struct {
	Halts halts.Store
	Iss   string
	Keys  []permit.PublicKey
	Now   func() time.Time
}

func (h ResumeSteps) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	now := time.Now
	if h.Now != nil {
		now = h.Now
	}
	token, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	var step permit.ResumeStep
	if ok {
		var err error
		step, err = permit.VerifyResumeStep(strings.TrimSpace(token), h.Iss, r.PathValue("tenant"), h.Keys, now())
		ok = err == nil
	}
	if !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "send KIFF's resume step for the account", "code": "bad_step"})
		return
	}
	e, err := halts.For(r.Context(), h.Halts, step.Tenant, step.Agent)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the halt could not be read", "code": "halt_unread"})
		return
	}
	writeJSON(w, http.StatusOK, viewHalt(step.Agent, e))
}
