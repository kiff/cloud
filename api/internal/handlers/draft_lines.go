package handlers

import (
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
// they never change what a Card enforces. The words come in the reader's
// language when the draft is shown.

// draftLines draws the lines for cards: nil when
// the draft holds no gateway Card, or when the account's tools can't be read
// (then no line is drawn rather than a guessed one). A status and message
// refuse a draft whose lines can't be true.
func (h *MandatesHandler) draftLines(r *http.Request, tenantID string, cards []mandate.Mandate) (json.RawMessage, int, string) {
	lines, err := h.drawLines(r, tenantID, cards)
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

// drawLines is cardlines.Draw for the gateway Cards in cards: each drafted
// tool by its category, its calls merged across every Card that covers them
// (the draft's and the account's Cards in force for the same agent), as KIFF
// decides a call against all of them. A call is shut where a covering Card
// refuses it (its gate is closed, or, on a Card that doesn't come home, it
// counts 0 of its calls or KIFF's gate asks with no Card beside it that comes
// home), held where one holds it for the owner, and runs only where none does.
// A tool with no class KIFF can find is gated as the gateway gates it
// (irreversible, unknown), in its browser category or unclear.
func (h *MandatesHandler) drawLines(r *http.Request, tenantID string, cards []mandate.Mandate) ([]cardlines.Line, error) {
	gateway := false
	for _, m := range cards {
		gateway = gateway || strings.EqualFold(m.Domain, gatewayDomain)
	}
	if !gateway {
		return nil, nil
	}
	classes, classesRead := h.toolClassesRead(r, tenantID)
	if !classesRead {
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
	// KIFF decides a call against every Card that covers it: the draft's and
	// the account's Cards in force read for the same agent. Each tool's calls
	// are drawn once, merged across those Cards as KIFF merges them: a refusal
	// wins, then an ask, and only a call no covering Card stops runs. A key is
	// the category, the tool and which of its calls (every call, those that
	// hand out access, those an opening runs within its figures).
	type key struct{ category, action, part string }
	type calls struct {
		held, shut bool
		pay        bool
	}
	merged := map[key]*calls{}
	var keys []key
	add := func(k key, held, shut, pay bool) {
		c := merged[k]
		if c == nil {
			c = &calls{}
			merged[k] = c
			keys = append(keys, k)
		}
		c.held, c.shut, c.pay = c.held || held, c.shut || shut, c.pay || pay
	}
	drafted := func(action string) bool {
		return slices.ContainsFunc(cards, func(m mandate.Mandate) bool {
			return strings.EqualFold(m.Domain, gatewayDomain) && slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return strings.EqualFold(g.Action, action) })
		})
	}
	// The Cards read for the drafted Cards' agent: the drafted ones, and those
	// in force beside them.
	read := slices.DeleteFunc(slices.Clone(beside), func(m mandate.Mandate) bool {
		return !strings.EqualFold(m.Domain, gatewayDomain) || !slices.ContainsFunc(cards, func(c mandate.Mandate) bool {
			return c.ID == m.ID || m.Active(now) && mandate.SameReader(c, m)
		})
	})
	for _, m := range read {
		owner := m.ComesHome()
		for _, g := range m.Grants {
			if !drafted(g.Action) {
				continue
			}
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
				if k := personsKind(read, g.Action); k != "" {
					// What the person said it does is what its line is about.
					c = cardlines.CategoryOf(g.Action, k, false, false)
				}
			}
			pay := strings.HasPrefix(strings.ToLower(g.Action), "browse_pay")
			// On a Card that doesn't come home, KIFF's ask is a breach it
			// refuses, unless a Card beside it that comes home covers the call
			// (withOwnerAsk): then the ask is held. The Card's own count of 0
			// still refuses.
			asked := func(gate string) (held, shut bool) {
				switch {
				case gate == gateClosed:
					return false, true
				case owner:
					return gate == gateAsks || zero, false
				case zero:
					return false, true
				case gate == gateAsks && mandate.HomeBeside(m, g, beside, now):
					return true, false
				}
				return false, gate == gateAsks
			}
			put := func(category, part, gate string) {
				held, shut := asked(gate)
				add(key{category, strings.ToLower(g.Action), part}, held, shut, pay && category == "money")
			}
			if !tc.Unknown && tc.HandsOut {
				// Calls that hand out access open data leaving, gated as KIFF
				// gates them (accessGate). Where only some calls hand out, the
				// others open the tool's own category too.
				put(cardlines.DataOut, "access", accessGate(g, gv.class))
				if tc.HandsOutEvery {
					continue
				}
				if gv.why == gateWhyAccess {
					gv.gate = gv.otherwise
				}
			}
			put(c, "", gv.gate)
			// A money opening whose calls run within the Cards' figures while
			// the grant's other calls ask (gate_within): those calls run.
			if len(gv.within) > 0 {
				put(c, "within", gateLimits)
			}
		}
	}
	tools := make([]cardlines.Tool, 0, len(keys))
	for _, k := range keys {
		c := merged[k]
		tools = append(tools, cardlines.Tool{Category: k.category, Held: c.held && !c.shut, Shut: c.shut, Pay: c.pay})
	}
	return cardlines.Draw(tools)
}

// personsKind is what the person said action does, on every one of cards that
// grants it: the strictest, as KIFF decides by it (mandate.KindClass). "" where
// one of them signs no kind of theirs, since KIFF reads the tool's own class on
// that one, and each line has to be about the same calls.
func personsKind(cards []mandate.Mandate, action string) string {
	out := ""
	for _, m := range cards {
		for _, g := range m.Grants {
			if !strings.EqualFold(g.Action, action) {
				continue
			}
			if g.Kind == "" || g.KindFrom != "person" {
				return ""
			}
			if out == "" || mandate.ClassRank(g.Kind) > mandate.ClassRank(out) {
				out = g.Kind
			}
		}
	}
	return out
}

// besideDraft is the Cards a drafted call is read beside: the draft's own,
// and the account's Cards in force but those the draft revises (same id).
func (h *MandatesHandler) besideDraft(r *http.Request, tenantID string, cards []mandate.Mandate) ([]mandate.Mandate, error) {
	existing, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		return nil, err
	}
	now := h.now()
	beside := make([]mandate.Mandate, len(cards))
	for i, c := range cards {
		beside[i] = asStored(c, existing) // what happens past its limits, as issued
	}
	for _, o := range existing {
		if o.Active(now) && !slices.ContainsFunc(cards, func(c mandate.Mandate) bool { return c.ID == o.ID }) {
			beside = append(beside, o)
		}
	}
	return beside, nil
}

// saidMoneyRuns says whether a draft's stored lines told its owner that money
// goes ahead.
func saidMoneyRuns(raw json.RawMessage) bool {
	var lines []cardlines.Line
	return json.Unmarshal(raw, &lines) == nil && slices.Contains(lines, cardlines.Line{Group: cardlines.GoesAhead, Category: "money"})
}

// categoryLinesView is a draft's stored lines in w's words, each with its
// group and category, for the apps to head by group; nil when the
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
		out[i] = map[string]any{"group": l.Group, "category": l.Category, "words": said[i]}
	}
	return out
}
