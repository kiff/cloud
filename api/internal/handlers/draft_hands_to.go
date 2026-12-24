package handlers

import (
	"context"
	"net/http"
	"slices"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/words"
)

// A hand-off is signed: a draft names who gets its agent's work, its version holds them, and its person reads a line for each
// above their yes. KIFF holds no call by it, and says so in the data (checked_by).

// errHandsToUnworded refuses a hand-off beside Cards KIFF has no lines for: its person would sign what they can't read whole.
const errHandsToUnworded = "KIFF can't say yet what these Cards do, so nobody could read what they'd approve with this hand-off. Submit it again once the account's tools can be read"

// handsToKey carries a submit's hands_to to newDraft, each by the name read here.
type handsToKey struct{}

func handsToFrom(r *http.Request) []agentdrafts.HandsTo {
	hs, _ := r.Context().Value(handsToKey{}).([]agentdrafts.HandsTo)
	return hs
}

// withHandsTo puts on r who agent hands its work to, by the names the account's agents have now, or says why it can't: one that
// isn't an agent at work here, or agents that can't be read.
func (h *MandatesHandler) withHandsTo(r *http.Request, tenantID, agent string, asked []agentdrafts.HandsTo) (*http.Request, int, string) {
	if len(asked) == 0 {
		return r, 0, ""
	}
	known, ok := h.agentsAtWork(r.Context(), tenantID)
	if !ok {
		return r, http.StatusServiceUnavailable, errAgentsUnread
	}
	if err := agentdrafts.CheckHandsTo(agent, asked, known); err != nil {
		return r, http.StatusBadRequest, err.Error()
	}
	hs := slices.Clone(asked)
	for i := range hs {
		hs[i].Name = known[hs[i].AgentID] // KIFF's own, whatever was sent
	}
	if handsToLines(hs, wordsIn("en")) == nil {
		return r, http.StatusBadRequest, "hands_to names an agent whose name has nothing to read: name it first"
	}
	return r.WithContext(context.WithValue(r.Context(), handsToKey{}, hs)), 0, ""
}

// handsToUnread is why a draft of plan can't hand its work on, or 0: a preview says it as the submit does. worded: KIFF has
// lines for its Cards.
func handsToUnread(hs []agentdrafts.HandsTo, plan draftPlan, worded bool) (int, string) {
	if len(hs) == 0 || len(plan.cards) == 0 || worded {
		return 0, ""
	}
	return http.StatusConflict, errHandsToUnworded
}

const errAgentsUnread = "the account's agents could not be read; try again"

// agentsAtWork are the account's agents that haven't ended, by id, with the name each is read by; false when they can't be read.
func (h *MandatesHandler) agentsAtWork(ctx context.Context, tenantID string) (map[string]string, bool) {
	if h.agents == nil {
		return nil, false
	}
	list, err := h.agents.List(ctx, tenantID)
	if err != nil {
		return nil, false
	}
	known := map[string]string{}
	for _, a := range list {
		if a.ArchivedAt == nil {
			known[a.ID] = a.Name
		}
	}
	return known, true
}

// handsToStands is why d can't be confirmed for who gets its work, or 0: an agent that ended since the draft was made. Its
// person would sign a line that's no longer so. One that has another name now is the same one still, by its id.
func (h *MandatesHandler) handsToStands(ctx context.Context, d agentdrafts.D) (int, string) {
	if len(d.HandsTo) == 0 {
		return 0, ""
	}
	known, ok := h.agentsAtWork(ctx, d.TenantID)
	if !ok {
		return http.StatusServiceUnavailable, errAgentsUnread
	}
	for _, x := range d.HandsTo {
		if _, at := known[x.AgentID]; !at {
			return http.StatusConflict, errReadAgain
		}
	}
	return 0, ""
}

// handsToLines are the lines for who gets the work, one for each; nil when KIFF can't word one of them. They're drawn from
// what the draft's version holds.
func handsToLines(hs []agentdrafts.HandsTo, w *words.Words) []map[string]any {
	out := make([]map[string]any, 0, len(hs))
	for _, x := range hs {
		line := w.HandsOff(x.Name)
		if line == "" {
			return nil
		}
		out = append(out, map[string]any{"group": cardlines.GoesAhead, "category": "hands_to", "words": line})
	}
	return out
}

// handsToView is hs as whoever runs the two agents reads it before each hand-off: who gets what, and that checking it is
// theirs. No call of KIFF's rests on it, so nobody takes its line for KIFF's promise.
func handsToView(hs []agentdrafts.HandsTo) []map[string]any {
	out := make([]map[string]any, len(hs))
	for i, x := range hs {
		out[i] = map[string]any{"agent_id": x.AgentID, "name": x.Name, "what": x.What, "checked_by": "runtime"}
	}
	return out
}
