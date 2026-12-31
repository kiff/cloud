package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// madeBefore is a record that a held call names, as its view says it: the argument that names it, when it was made and in which zone
// its Card counts, the step that made it, and the values that step's connection fixed.
type madeBefore struct {
	tooloutcome.Made
	step string
	zone *time.Location
}

// madeByHeld reads what each held call's arguments name that the same agent made before (tooloutcome.MadeReader), by proposal id,
// where a Card it holds now still grants the step that made it. It's said beside the call and decides nothing: where it can't be
// read, the call reads as one that names nothing.
func (h *MandatesHandler) madeByHeld(r *http.Request, tenantID string, es []mandate.Exception, args map[string]json.RawMessage) map[string][]madeBefore {
	reader, can := h.outcomes.(tooloutcome.MadeReader)
	if !can {
		return nil
	}
	found, err := reader.Made(r.Context(), tenantID, args)
	if err != nil {
		h.logger.WarnContext(r.Context(), "card exceptions: what a held call names that was made before unavailable", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		return nil
	}
	if len(found) == 0 {
		return nil
	}
	cards, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		h.logger.WarnContext(r.Context(), "card exceptions: the Cards of what was made before unavailable", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		return nil
	}
	signed, titles := h.signedNames(r, tenantID), h.toolTitles(r, tenantID)
	out := map[string][]madeBefore{}
	for _, e := range es {
		for _, m := range found[e.ProposalID] {
			card, ok := cardGranting(cards, e.Subject, m.Tool, h.now())
			if !ok {
				continue
			}
			step := standInSaid.ReplaceAllString(signed.Of(e.Subject, m.Tool), "")
			if step == "" {
				step = cardwords.Name(m.Tool, titles[m.Tool])
			}
			one := madeBefore{Made: m, step: step}
			if card.Location != "" {
				one.zone = card.Loc()
			}
			out[e.ProposalID] = append(out[e.ProposalID], one)
		}
	}
	return out
}

// cardGranting is a Card in force that agent holds and that grants action.
func cardGranting(cards []mandate.Mandate, agent, action string, now time.Time) (mandate.Mandate, bool) {
	for _, m := range cards {
		if m.HeldBy(agent) && m.ArchivedAt == nil && m.Active(now) && grants(m, action) {
			return m, true
		}
	}
	return mandate.Mandate{}, false
}

// heading names the argument and the record it gives, and says when that was made: with the values below, or by which step where
// there are none to show.
func (m madeBefore) heading(w *words.Words) string {
	at := w.DateTime(m.At)
	if m.zone != nil {
		at = w.DateTimeIn(m.At, m.zone)
	}
	said := w.MadeUnsaid(at, visible(m.step))
	if len(m.Pins) > 0 {
		said = w.MadeWith(at)
	}
	return visible(m.Arg) + " " + visible(m.ID) + " · " + said
}

// values are the values fixed when it was made, each by the last name of its path, or by the whole of it where two share one.
func (m madeBefore) values() (names []string, values []json.RawMessage) {
	taken := map[string]int{}
	for _, p := range m.Pins {
		taken[strings.ToLower(lastName(p.Path))]++
	}
	for _, p := range m.Pins {
		value, err := json.Marshal(p.Value)
		if err != nil {
			continue
		}
		name := lastName(p.Path)
		if taken[strings.ToLower(name)] > 1 {
			name = p.Path
		}
		names, values = append(names, name), append(values, value)
	}
	return names, values
}

// details are its lines under the held call's own.
func (m madeBefore) details(w *words.Words) []string {
	out := []string{m.heading(w)}
	names, values := m.values()
	for i, name := range names {
		out = append(out, argumentLines(visible(name), values[i], 1)...)
	}
	return out
}

// inReason is the same in one line, for an app that draws a call's arguments itself and not KIFF's details.
func (m madeBefore) inReason(w *words.Words) string {
	names, values := m.values()
	parts := make([]string, len(names))
	for i, name := range names {
		parts[i] = visible(name) + " " + visible(argumentText(values[i]))
	}
	return strings.TrimSpace(m.heading(w) + " " + strings.Join(parts, ", "))
}
