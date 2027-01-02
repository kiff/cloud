package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// nameMax is how much of an app's name for a thing a held call's card shows.
const nameMax = 80

// namedBefore is what the app calls a thing that a held call gives by its id, as its taf read it, and the zone that its Card counts in.
type namedBefore struct {
	tooloutcome.Called
	zone *time.Location
}

// namedByHeld reads what the app calls each thing that a held call gives by an id alone (tooloutcome.CalledReader), by proposal id:
// of an id whose record the taf made itself, made says what it was made with. It's said beside the call, as the app's word. Nothing
// is decided by it, and it isn't among the call's arguments, so what's signed is what it was. Where it can't be read, the card says so.
func (h *MandatesHandler) namedByHeld(r *http.Request, tenantID string, es []mandate.Exception, args map[string]json.RawMessage, made map[string][]madeBefore) map[string][]namedBefore {
	reader, can := h.outcomes.(tooloutcome.CalledReader)
	if !can {
		return nil
	}
	found, err := reader.Called(r.Context(), tenantID, args)
	if err != nil {
		h.logger.WarnContext(r.Context(), "card exceptions: what the app calls what a held call names unavailable", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		found = map[string][]tooloutcome.Called{}
		for id, a := range args {
			for _, n := range tooloutcome.Named(a) {
				found[id] = append(found[id], tooloutcome.Called{Arg: n.Arg, ID: n.ID, Unsure: true})
			}
		}
	}
	if len(found) == 0 {
		return nil
	}
	cards, err := h.store.List(r.Context(), tenantID)
	if err != nil { // the time is said without its Card's zone
		h.logger.WarnContext(r.Context(), "card exceptions: the Cards of what's named unavailable", slog.String("tenant", tenantID), slog.String("err", err.Error()))
	}
	out := map[string][]namedBefore{}
	for _, e := range es {
		var zone *time.Location
		if card, ok := cardGranting(cards, e.Subject, e.Action, h.now()); ok && card.Location != "" {
			zone = card.Loc()
		}
		for _, c := range found[e.ProposalID] {
			if !slices.ContainsFunc(made[e.ProposalID], func(m madeBefore) bool { return m.says(c.ID) }) {
				out[e.ProposalID] = append(out[e.ProposalID], namedBefore{Called: c, zone: zone})
			}
		}
	}
	return out
}

// says reports whether m is of the record with this id.
func (m madeBefore) says(id string) bool {
	return m.ID == id || slices.ContainsFunc(m.unread, func(r tooloutcome.Made) bool { return r.ID == id })
}

// namedLines says each on a line of its own. Those whose name can't be told are said once, together.
func namedLines(list []namedBefore, w *words.Words) []string {
	var out, unsure []string
	for _, n := range list {
		id, name := visible(n.Arg)+" "+visible(n.ID), appsName(n.Name)
		if n.Unsure || name == "" {
			unsure = append(unsure, id)
			continue
		}
		at := w.DateTime(n.At)
		if n.zone != nil {
			at = w.DateTimeIn(n.At, n.zone)
		}
		out = append(out, id+" · "+w.Named(at, name))
	}
	if len(unsure) > 0 {
		out = append(out, strings.Join(unsure, ", ")+" · "+w.NameUnread())
	}
	return out
}

// quoteMarks close a quotation in one language or another: one inside a name would end it early, and what follows would read as KIFF's.
const quoteMarks = "\"“”„‟‘’‚‛«»‹›「」『』〝〞＂"

// appsName is a name that an app gave, as one plain line: whoever can write in that app may have written it, so it holds nothing that
// can't be seen, nothing that turns or breaks the text around it, and no mark that would close its quotes, and it's cut where it's long.
func appsName(s string) string {
	s = strings.Map(func(r rune) rune {
		switch {
		case unicode.IsSpace(r) || unicode.IsControl(r) || unicode.In(r, unicode.Zl, unicode.Zp) || r == '\u2800':
			return ' '
		case unicode.In(r, unicode.Cf, unicode.Co, unicode.Cs, unicode.Other_Default_Ignorable_Code_Point, unicode.Variation_Selector) || r == unicode.ReplacementChar:
			return -1
		case strings.ContainsRune(quoteMarks, r):
			return '\''
		}
		return r
	}, s)
	return cut(strings.Join(strings.Fields(s), " "), nameMax)
}
