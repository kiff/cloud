package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/starts"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// A new taf waits for its person's Start (package starts). The draft that makes
// it says so (waits_for_start), as part of what the person signs, so nobody can
// leave it out after. Until they tap, KIFF refuses to let any call of it be
// sent, whatever the call says of itself; the gateway decides each and says
// what it would have done.

// WithMandatesStarts keeps the tafs drafts make waiting. nil: a draft that says
// waits_for_start is refused, never made without it.
func WithMandatesStarts(s starts.Store) MandatesOption {
	return func(h *MandatesHandler) { h.starts = s }
}

// WithProposalsStarts refuses the calls of a taf that waits.
func WithProposalsStarts(s starts.Store) ProposalsOption {
	return func(h *ProposalsHandler) { h.starts = s }
}

// WithAgentsStarts serves POST /v1/me/agents/{id}/start.
func WithAgentsStarts(s starts.Store) AgentsOption {
	return func(h *AgentsHandler) { h.starts = s }
}

// WithMeStarts says on GET /v1/me whether the key's agent waits.
func WithMeStarts(s starts.Store) MeOption {
	return func(h *MeHandler) { h.starts = s }
}

// Why a waiting taf's call isn't sent, and why one KIFF couldn't read isn't.
const (
	reasonWaitsForStart    = "waits_for_start"
	reasonStartUnavailable = "start_unavailable"
)

// startRefusal refuses prop while its agent waits for its person's Start. A
// wait KIFF can't read refuses too. An agent never made waiting has none, which
// is an answer: it runs.
func (h *ProposalsHandler) startRefusal(ctx context.Context, id auth.Identity, prop kiffproposal.ActionProposal) (proposalResponse, bool) {
	if h.starts == nil {
		return proposalResponse{}, false
	}
	agent := prop.ActorID
	if a, ok := mandate.TrialAgent(agent); ok {
		agent = a
	}
	refuse := func(reason, msg string) (proposalResponse, bool) {
		reasons := []string{reason}
		h.recordOutcome(ctx, id, prop, outcomeBlocked, reasons)
		return proposalResponse{ProposalID: prop.ID, Outcome: string(outcomeBlocked), Reasons: reasons, Message: msg}, true
	}
	waits, _, err := h.starts.Waits(ctx, id.Tenant, agent)
	if err != nil {
		h.logger.ErrorContext(ctx, "proposals: whether an agent waits for its Start is unreadable; refusing", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		return refuse(reasonStartUnavailable, "KIFF couldn't read whether this taf was started, so nothing was sent")
	}
	// A practice run's read is made for real (practicing), on the word of the
	// gateway alone: nothing else of a taf that waits goes through.
	if waits && !(practicing(ctx) && gatewaySignedFrom(ctx) && prop.Parameters[GatewayClassParam] == mandate.ClassRead) {
		return refuse(reasonWaitsForStart, "this taf waits for its person to start it, so nothing it does is sent yet")
	}
	return proposalResponse{}, false
}

// freeLook says whether prop is a look a person may have before they pay: a
// read, on the gateway's own word, that a practice run of a taf that waits makes,
// or that Coach makes at an app they connected. What practice is, KIFF says and
// never the run: a taf that was started has none here. A wait that can't be read
// is no look.
func (h *ProposalsHandler) freeLook(ctx context.Context, id auth.Identity, prop kiffproposal.ActionProposal) bool {
	if !gatewaySignedFrom(ctx) || prop.Parameters[GatewayClassParam] != mandate.ClassRead {
		return false
	}
	if auth.IsSetup(id) {
		return true
	}
	if h.starts == nil || !practicing(ctx) {
		return false
	}
	waits, _, err := h.starts.Waits(ctx, id.Tenant, prop.ActorID)
	return err == nil && waits
}

// waitFor makes a draft's agent wait before anything of the draft is issued, so
// a confirmation that fails partway leaves a taf that sends nothing, never one
// that runs unasked. An agent that ever held a key has worked already, or was
// started: a draft can't put it back.
func (h *MandatesHandler) waitFor(ctx context.Context, tenantID, agentID string) (int, string) {
	if h.starts == nil {
		return http.StatusServiceUnavailable, "KIFF can't keep a taf waiting for its Start here, so it wasn't made"
	}
	_, known, err := h.starts.Waits(ctx, tenantID, agentID)
	if err != nil {
		return http.StatusServiceUnavailable, "whether this taf was started could not be read; try again"
	}
	if !known {
		ks, ok := h.draftKeys.(auth.AgentKeyStore)
		if !ok {
			return http.StatusServiceUnavailable, "this agent's keys could not be read; try again"
		}
		_, ever, err := ks.AgentKeys(ctx, tenantID, agentID)
		if err != nil {
			return http.StatusServiceUnavailable, "this agent's keys could not be read; try again"
		}
		if ever {
			return http.StatusConflict, errAlreadyWorks
		}
	}
	switch err := h.starts.Wait(ctx, tenantID, agentID, h.now()); {
	case errors.Is(err, starts.ErrStarted):
		return http.StatusConflict, errAlreadyWorks
	case err != nil:
		return http.StatusServiceUnavailable, "this taf's wait for its Start could not be kept, so nothing was made; try again"
	}
	return 0, ""
}

const errAlreadyWorks = "waits_for_start is for a new taf: this one is at work already, and a draft never stops it"

// personsTap says whether id is a session a person is in: a browser's, or one
// bound to a device's key, as the apps' are. A developer session with no such
// key is a file on a computer, which any program there can use alone, so it's
// no tap. Neither is a view-only session.
func personsTap(id auth.Identity) bool {
	return id.IsPerson() && !id.ViewOnly() && (id.Method == auth.MethodSession || len(id.DeviceKey) > 0)
}

// start lets a taf that waits run, for good: the person's own act, from their
// own session. No key starts one, an account's included, so neither the taf nor
// whatever set it up can. It grants nothing: the Cards were signed with the
// draft.
func (h *AgentsHandler) start(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := agentsIdentity(w, r)
	if !ok {
		return
	}
	if !personsTap(id) || !isMandateManagement(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only a person who may run this taf starts it, from their phone, their computer's app or their browser"})
		return
	}
	if h.starts == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "starting a taf isn't available here"})
		return
	}
	agentID, err := agents.NormalizeID(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if ok, err := mayChangeTafs(r.Context(), h.store, id, tenantID, agentID); err != nil || !ok {
		if err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "agent lookup failed"})
			return
		}
		writeJSON(w, http.StatusForbidden, map[string]string{"error": editorsOwnTafs})
		return
	}
	started, err := h.starts.Start(r.Context(), tenantID, agentID, id.Subject, h.now())
	if err != nil {
		h.logger.ErrorContext(r.Context(), "agents: start failed", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "it could not be started; try again"})
		return
	}
	if !started {
		_, known, err := h.starts.Waits(r.Context(), tenantID, agentID)
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "whether it was started could not be read; try again"})
			return
		}
		if !known {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no taf named " + agentID + " waits to be started"})
			return
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": agentID, "waits_for_start": false})
}
