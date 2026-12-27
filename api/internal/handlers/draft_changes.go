package handlers

import (
	"net/http"
	"slices"

	"github.com/kiff/cloud/api/internal/agentdrafts"
)

// errCardsInForce is what's answered in place of a change that can't be said whole.
const errCardsInForce = "KIFF couldn't read the Cards in force, so it can't say what this changes; try again"

// changeUnread says whether d still waits for a yes on a change, and v, as its person is served it, doesn't say of each Card
// it changes or ends how that reads now. Without that, a changed Card reads as a new one, and one that ends goes in silence.
// The same where what the yes takes away can't be said (withWhatChanges). Such a draft is never served to be approved. Answered or run out, it's a record, and it's read as one.
func (h *MandatesHandler) changeUnread(d agentdrafts.D, v map[string]any) bool {
	if !d.Revision || !h.waitsForYes(d) {
		return false
	}
	if v[changeUnsaidKey] == true {
		return true
	}
	ends, _ := v["retires"].([]map[string]any)
	cards, _ := v["cards"].([]any)
	says := func(shown []map[string]any, key, id string) bool {
		return slices.ContainsFunc(shown, func(c map[string]any) bool { return c[key] == id && c["current"] != nil })
	}
	var shown []map[string]any
	for _, c := range cards {
		if m, ok := c.(map[string]any); ok {
			shown = append(shown, m)
		}
	}
	return slices.ContainsFunc(d.Revises, func(r agentdrafts.Revised) bool { return !says(shown, "revises", r.ID) }) ||
		slices.ContainsFunc(d.Retires, func(r agentdrafts.Revised) bool { return !says(ends, "id", r.ID) })
}

// refuseUnreadChange answers in place of a draft that changeUnread holds, and says whether it did.
func (h *MandatesHandler) refuseUnreadChange(w http.ResponseWriter, d agentdrafts.D, v map[string]any) bool {
	if !h.changeUnread(d, v) {
		return false
	}
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "cards_unread", "message": errCardsInForce})
	return true
}
