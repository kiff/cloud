package handlers

import (
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
)

// beginsKey holds, for its lines alone, what a shown total begins with. It's taken off before the terms are shown: a Card's body
// can't carry it.
const beginsKey = "begins"

// withBeginnings puts on each total of a change's Cards what it begins with, for the Card's lines: what its tools have had is counted
// from the yes on, so whoever tightens a limit at noon reads before it that nothing more goes today. A Card issued exactly as it is
// says nothing of it. Where it can't be read the change can't be said whole, and isn't served to be approved (changeUnread).
func (h *MandatesHandler) withBeginnings(r *http.Request, tenantID string, d agentdrafts.D, v map[string]any, shown []map[string]any, drafted []mandate.Mandate, cards int) {
	s, ok := h.store.(mandate.BeginningReader)
	if !ok || !d.Revision || d.Status != "" && !h.waitsForYes(d) || len(drafted) != cards || len(shown) != cards {
		return
	}
	ms := make([]mandate.Mandate, len(drafted))
	for i, m := range drafted {
		if ms[i] = m; m.Location == "" && m.DefaultLocation == "" {
			ms[i].DefaultLocation = h.tenantZone(r.Context(), tenantID).String()
		}
	}
	now := h.now()
	begin, err := s.Beginnings(r.Context(), tenantID, ms, now)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "agent draft: what was counted can't be read", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		v[changeUnsaidKey] = true
		return
	}
	for i, m := range ms {
		aggs := jsonObjects(shown[i]["aggregates"])
		if shown[i]["unchanged"] == true || len(aggs) != len(m.Aggregates) {
			continue
		}
		had := begin[m.ID]
		for j, a := range m.Aggregates {
			if a.Guard() || len(had) == 0 {
				continue
			}
			b := had[0]
			had = had[1:]
			aggs[j][beginsKey] = &cardwords.Begins{Used: b.Used, Earlier: b.Earlier, Calls: b.Calls, Unknown: b.Unknown, At: now}
		}
	}
}

// shownBeginning is what withBeginnings put there, or nil: nothing that came with a body is one.
func shownBeginning(v any) *cardwords.Begins {
	b, _ := v.(*cardwords.Begins)
	return b
}

func dropBeginnings(shown map[string]any) {
	for _, a := range jsonObjects(shown["aggregates"]) {
		delete(a, beginsKey)
	}
}
