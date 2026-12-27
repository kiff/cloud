package handlers

import (
	"log/slog"
	"net/http"
	"slices"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
)

// beginsKey holds, for its lines alone, what a shown total begins with. It's taken off before the terms are shown: a Card's body
// can't carry it.
const beginsKey = "begins"

// withBeginnings puts on each total of a change's Cards what it begins with, for the Card's lines: what its tools have had is counted
// from the yes on, so whoever tightens a limit at noon reads before it that nothing more goes today. Where it can't be read, or
// can't be put on a Card, the change can't be said whole, and isn't served to be approved (changeUnread).
func (h *MandatesHandler) withBeginnings(r *http.Request, tenantID string, d agentdrafts.D, v map[string]any, shown []map[string]any, drafted []mandate.Mandate, cards int) {
	s, ok := h.store.(mandate.BeginningReader)
	if !ok || !d.Revision || d.Status != "" && !h.waitsForYes(d) {
		return
	}
	if len(drafted) != cards || len(shown) != cards {
		v[changeUnsaidKey] = true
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
	if !putBeginnings(shown, ms, begin, now) {
		v[changeUnsaidKey] = true
	}
}

// putBeginnings puts on each of shown's totals what begin says its Card's begins with, and says whether every one has its own. ms are
// the same Cards as they'd be issued. A Card shown with other totals than it has can't be said.
func putBeginnings(shown []map[string]any, ms []mandate.Mandate, begin map[string][]mandate.Beginning, at time.Time) bool {
	whole := len(shown) == len(ms)
	for i := 0; i < len(ms) && whole; i++ {
		aggs, had := jsonObjects(shown[i]["aggregates"]), begin[ms[i].ID]
		own := slices.DeleteFunc(slices.Clone(ms[i].Aggregates), mandate.Aggregate.Guard)
		if whole = len(aggs) == len(ms[i].Aggregates) && len(had) == len(own); !whole {
			break
		}
		for j, a := range ms[i].Aggregates {
			if a.Guard() {
				continue
			}
			aggs[j][beginsKey] = &cardwords.Begins{Used: had[0].Used, Earlier: had[0].Earlier, Calls: had[0].Calls, Unknown: had[0].Unknown, At: at}
			had = had[1:]
		}
	}
	return whole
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
