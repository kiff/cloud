package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// maxPreviewTools is the most tools a batch's preview names: a batch's own
// cap, with room.
const maxPreviewTools = 100

// connectionsPreviewTool is one tool a batch asked alone connects, as KIFF
// words it: its title, and the Cards in force it comes under (none: each of
// its calls asks).
type connectionsPreviewTool struct {
	Name  string                   `json:"name"`
	Title string                   `json:"title"`
	Cards []connectionsPreviewCard `json:"cards"`
}

type connectionsPreviewCard struct {
	ID    string `json:"id"`
	Title string `json:"title"`
}

// previewConnections serves POST /v1/me/connections/preview: how a batch
// asked alone would read, stored nowhere. The account's Cards are already in
// force, so there's no draft to word: KIFF words what connecting the batch
// does, over the contract the batch would apply (the gateway's batch preview
// sends it, with the batch's tool titles and classes, as it does for a
// draft): each tool by its title, and the Cards in force that hold it. The
// phone draws only these words, so no app writes its own reading of a batch.
// contract_digest is the digest a draft worded over the same contract would
// carry.
func (h *MandatesHandler) previewConnections(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	var in struct {
		Contract string                  `json:"contract"`
		Titles   map[string]string       `json:"titles,omitempty"`
		Classes  map[string]overlayClass `json:"classes,omitempty"`
		Tools    []string                `json:"tools"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 512<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&in); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body is {contract, titles, classes, tools}: the contract a batch would apply and the tools it connects"})
		return
	}
	if strings.TrimSpace(in.Contract) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "contract is the gateway's domain the batch would apply"})
		return
	}
	if len(in.Tools) == 0 || len(in.Tools) > maxPreviewTools {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tools names the batch's tools, 1 to 100"})
		return
	}
	o, status, msg := overlayFor(id, in.Contract, in.Titles, in.Classes)
	if status != 0 {
		writeJSON(w, status, map[string]string{"error": msg})
		return
	}
	r = withOverlay(r, o)
	actions, _, err := h.actionsFor(r, tenantID, gatewayDomain)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the contract couldn't be read; try again"})
		return
	}
	held := map[string]bool{}
	for _, a := range actions {
		held[a.Name] = true
	}
	seen := map[string]bool{}
	for _, t := range in.Tools {
		if !held[t] || seen[t] {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "tools names each of the batch's tools once, as the contract holds it: " + t})
			return
		}
		seen[t] = true
	}
	cards, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the Cards couldn't be read; try again"})
		return
	}
	now := h.now()
	titles := h.toolTitles(r, tenantID)
	w8 := wordsIn(replyLanguage(r))
	out := make([]connectionsPreviewTool, 0, len(in.Tools))
	for _, t := range in.Tools {
		tool := connectionsPreviewTool{Name: t, Title: titles[t], Cards: []connectionsPreviewCard{}}
		if tool.Title == "" {
			tool.Title = t
		}
		for _, m := range cards {
			if m.Active(now) && strings.EqualFold(m.Domain, gatewayDomain) && grantsAction(m, t) {
				tool.Cards = append(tool.Cards, connectionsPreviewCard{ID: m.ID, Title: shownCardTitle(m, w8)})
			}
		}
		slices.SortFunc(tool.Cards, func(a, b connectionsPreviewCard) int { return strings.Compare(a.ID, b.ID) })
		out = append(out, tool)
	}
	v := map[string]any{"tools": out}
	if d := h.contractDigest(r, tenantID); d != "" {
		v["contract_digest"] = d
	}
	writeJSON(w, http.StatusOK, v)
}

// grantsAction reports whether m has a grant on action.
func grantsAction(m mandate.Mandate, action string) bool {
	for _, g := range m.Grants {
		if strings.EqualFold(g.Action, action) {
			return true
		}
	}
	return false
}

// shownCardTitle is a Card's name as KIFF words it: its own title, or "The
// taf's Card" in w's language when it has none.
func shownCardTitle(m mandate.Mandate, w *words.Words) string {
	if t := strings.TrimSpace(m.Title); t != "" {
		return t
	}
	return w.TafCard
}
