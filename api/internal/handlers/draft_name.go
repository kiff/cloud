package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/words"
)

// maxAgentName is the longest name an agent is read by, a draft's label included.
const maxAgentName = 100

// errNoTafName: the card its person is to approve would name no taf.
const errNoTafName = "label: this agent is new here, so its draft names it, as its person reads it at the head of the card they approve"

// readAs is the name a draft for agentID is headed by: the one KIFF keeps for that agent, whoever sends the draft and
// whatever they call it, so a card never names an agent by its sender's word. The one sent stands only where KIFF keeps
// none, as for a new taf, which is told apart by it alone: a draft of one with no name is refused. Whether it keeps one can't always be read, and that isn't none: then there's no draft.
func (h *MandatesHandler) readAs(ctx context.Context, tenantID, agentID, sent string) (string, int, string) {
	if h.agents == nil {
		return sent, 0, ""
	}
	a, err := h.agents.Get(ctx, tenantID, agentID)
	switch {
	case errors.Is(err, agents.ErrNotFound):
		if words.Named(sent, maxAgentName) == "" {
			return "", http.StatusBadRequest, errNoTafName
		}
		return sent, 0, ""
	case err != nil:
		return "", http.StatusServiceUnavailable, errAgentsUnread
	case words.Named(a.Name, maxAgentName) == "":
		return sent, 0, ""
	}
	return a.Name, 0, ""
}

// rename gives an agent the name its person chose, from their own session. No key does it, an agent's and Setup's
// included: every later change's card is headed by this name. It grants nothing, so a phone sends it unsigned.
func (h *AgentsHandler) rename(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := agentsIdentity(w, r)
	if !ok {
		return
	}
	if !personsTap(id) || !isMandateManagement(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only a person who may run this taf names it, from their phone, their computer's app or their browser"})
		return
	}
	agentID, err := agents.NormalizeID(r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if agentID == auth.SetupAgentID {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "Setup keeps its name"})
		return
	}
	var body struct {
		Name string `json:"name"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body must be {name}: " + err.Error()})
		return
	}
	name := strings.TrimSpace(body.Name)
	if len([]rune(name)) > maxAgentName || words.Named(name, maxAgentName) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a name is 1 to 100 characters, with a letter or a digit among them"})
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
	if err := h.store.Rename(r.Context(), tenantID, agentID, name); err != nil {
		if errors.Is(err, agents.ErrNotFound) {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no agent named " + agentID + " is at work"})
			return
		}
		h.logger.ErrorContext(r.Context(), "agents: rename failed", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "its name could not be kept; try again"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"id": agentID, "name": name})
}
