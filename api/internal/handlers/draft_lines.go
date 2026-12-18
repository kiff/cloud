package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// A draft's category lines (cardlines): the Card as lines by category,
// which its owner reads and confirms. KIFF draws them from what it enforces
// for the draft's gateway Cards read together (each tool's class and KIFF's
// own gate on its grant), so no line says more or less than the Cards. They
// are part of the draft's version, so what's confirmed is what was read, and
// they never change what a Card enforces. The draft's doors come from the
// submit; the words come in the reader's language when the draft is shown.

type draftDoorsKey struct{}

// withDraftDoors carries a submit's doors to newDraft, as withOpeningsWant
// carries its openings: every way a draft is made goes through newDraft.
func withDraftDoors(r *http.Request, doors []cardlines.Door) *http.Request {
	if len(doors) == 0 {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), draftDoorsKey{}, doors))
}

// draftLines draws the lines for cards, with the submit's doors: nil when
// the draft holds no gateway Card, or when the account's tools can't be read
// (then no line is drawn rather than a guessed one). A status and message
// refuse a draft whose lines can't be true.
func (h *MandatesHandler) draftLines(r *http.Request, tenantID string, cards []mandate.Mandate) (json.RawMessage, int, string) {
	doors, _ := r.Context().Value(draftDoorsKey{}).([]cardlines.Door)
	lines, err := h.drawLines(r, tenantID, cards, doors)
	switch {
	case errors.Is(err, cardlines.ErrUnclearUnheld):
		return nil, http.StatusUnprocessableEntity, err.Error()
	case err != nil || len(lines) == 0:
		return nil, 0, ""
	}
	out, _ := json.Marshal(lines)
	return out, 0, ""
}

// errLinesUnread: the account's tools can't be read, or KIFF can't yet say
// what it does with some call (gate unknown), so no line is drawn rather than
// a guessed one.
var errLinesUnread = errors.New("KIFF can't say yet what it does with every call")

// drawLines is cardlines.Draw for the gateway Cards in cards: each tool by
// its category, held where every call is held for the owner (on a Card that
// comes home, it counts 0 of its calls or KIFF's gate asks) and shut where
// none runs (KIFF's gate is closed, or, on a Card that doesn't come home, it
// counts 0 of its calls or KIFF's gate asks: an ask there is a breach that
// Card refuses, mandate's refuses). A tool with no class KIFF can find is gated as the gateway
// gates it (irreversible, unknown), in its browser category or unclear.
func (h *MandatesHandler) drawLines(r *http.Request, tenantID string, cards []mandate.Mandate, doors []cardlines.Door) ([]cardlines.Line, error) {
	var tools []cardlines.Tool
	gateway := false
	for _, m := range cards {
		gateway = gateway || strings.EqualFold(m.Domain, gatewayDomain)
	}
	if !gateway {
		return nil, nil
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return nil, errLinesUnread
	}
	var readOnly map[string]bool
	if ro, ok := h.titles.(GatewayToolsReadOnly); ok && h.titles != nil {
		var err error
		if readOnly, err = ro.ReadOnlyTools(r.Context(), tenantID); err != nil {
			return nil, errLinesUnread
		}
	}
	// A call is bounded by every Card read for it, as KIFF decides it: the
	// draft's other Cards and the account's Cards in force, the draft's own
	// in place of the ones it revises.
	beside, err := h.besideDraft(r, tenantID, cards)
	if err != nil {
		return nil, errLinesUnread
	}
	now := h.now()
	for _, m := range cards {
		if !strings.EqualFold(m.Domain, gatewayDomain) {
			continue
		}
		owner := m.OnExceed == mandate.OnExceedOwner
		for _, g := range m.Grants {
			zero := m.HoldsCallsOf(g.Action)
			tc, ok := toolClassOf(classes, g.Action)
			if !ok || (tc.Class == "" && !tc.Unknown) {
				ok = false
				tc = tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true}
			}
			gv := gateOfBeside(m, g, tc, beside, now)
			if gv.gate == gateUnknown || gv.otherwise == gateUnknown {
				return nil, errLinesUnread
			}
			c := cardlines.CategoryOf(g.Action, "", false, false)
			if ok {
				c = cardlines.CategoryOf(g.Action, tc.Class, tc.Unknown, readOnly[g.Action])
			}
			pay := strings.HasPrefix(strings.ToLower(g.Action), "browse_pay")
			tool := func(category, gate string) cardlines.Tool {
				return cardlines.Tool{Category: category, Pay: pay && category == "money",
					Held: owner && (gate == gateAsks || zero), Shut: gate == gateClosed || (!owner && (gate == gateAsks || zero))}
			}
			if !tc.Unknown && tc.HandsOut {
				// Calls that hand out access open data leaving, gated as KIFF
				// gates them (accessGate), whether or not that differs from
				// the tool's other calls (gate_why says so only where it
				// does). Where only some calls hand out, the others open the
				// tool's own category too, held by what KIFF does with them.
				tools = append(tools, tool(cardlines.DataOut, accessGate(g, gv.class)))
				if tc.HandsOutEvery {
					continue
				}
				if gv.why == gateWhyAccess {
					gv.gate = gv.otherwise
				}
			}
			tools = append(tools, tool(c, gv.gate))
		}
	}
	return cardlines.Draw(tools, doors)
}

// besideDraft is the Cards a drafted call is read beside: the draft's own,
// and the account's Cards in force but those the draft revises (same id).
func (h *MandatesHandler) besideDraft(r *http.Request, tenantID string, cards []mandate.Mandate) ([]mandate.Mandate, error) {
	existing, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		return nil, err
	}
	now := h.now()
	beside := slices.Clone(cards)
	for _, o := range existing {
		if o.Active(now) && !slices.ContainsFunc(cards, func(c mandate.Mandate) bool { return c.ID == o.ID }) {
			beside = append(beside, o)
		}
	}
	return beside, nil
}

// categoryLinesView is a draft's stored lines in w's words, each with its
// group, category and door, for the apps to head by group; nil when the
// draft has none or KIFF has no words for one of them.
func categoryLinesView(raw json.RawMessage, w *words.Words) []map[string]any {
	var lines []cardlines.Line
	if len(raw) == 0 || json.Unmarshal(raw, &lines) != nil || len(lines) == 0 {
		return nil
	}
	said, err := cardwords.CategoryWords(lines, w)
	if err != nil {
		return nil
	}
	out := make([]map[string]any, len(lines))
	for i, l := range lines {
		v := map[string]any{"group": l.Group, "category": l.Category, "words": said[i]}
		if l.Door != "" {
			v["door"] = l.Door
		}
		out[i] = v
	}
	return out
}
