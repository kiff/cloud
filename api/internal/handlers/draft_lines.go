package handlers

import (
	"cmp"
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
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
	case unsaid(err):
		return nil, http.StatusUnprocessableEntity, err.Error()
	case err != nil || len(lines) == 0:
		return nil, 0, ""
	}
	out, _ := json.Marshal(lines)
	return out, 0, ""
}

// namesKey carries where drawLines puts the names it read the tools by, for newDraft to keep.
type namesKey struct{}

// unsaid says err is why a draft's lines can't be true, in words for whoever submits it.
func unsaid(err error) bool {
	return errors.Is(err, cardlines.ErrUnclearUnheld) || errors.As(err, new(alikeTools))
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
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return nil, errLinesUnread
	}
	var readOnly map[string]bool
	if ro, ok := h.titles.(GatewayToolsReadOnly); ok && h.titles != nil {
		var err error
		if readOnly, err = readOnce(r.Context(), "looks of "+tenantID, func() (map[string]bool, error) {
			return ro.ReadOnlyTools(r.Context(), tenantID)
		}); err != nil {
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
	names := map[string]string{}      // each action as its Card writes it
	units := map[string]string{}      // and the currency of its amounts
	apps := map[string]string{}       // and its app, as its people know it
	deletes := map[string]bool{}      // and whether what it does is a delete
	runsText := map[string]bool{}     // or takes nothing out, and its text may run as a formula
	asksAll := map[string]bool{}      // and whether a Card asks at each call of it, whatever the step
	searches := map[string][]string{} // and the sites it searches by itself (mandate.Grant.SearchesAlone)
	fills := map[string]bool{}        // and whether it goes under a purchase's yes (mandate.FillsToBuy)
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
	for _, m := range beside {
		if !strings.EqualFold(m.Domain, gatewayDomain) || !m.Active(now) && !slices.ContainsFunc(cards, func(c mandate.Mandate) bool { return c.ID == m.ID }) {
			continue
		}
		// A Card in force counts only for the drafted Cards' agent.
		if !slices.ContainsFunc(cards, func(c mandate.Mandate) bool { return c.ID == m.ID || mandate.SameReader(c, m) }) {
			continue
		}
		owner := m.ComesHome()
		for _, g := range m.Grants {
			if !drafted(g.Action) {
				continue
			}
			names[strings.ToLower(g.Action)] = g.Action
			zero := m.HoldsCallsOf(g.Action)
			tc, ok := toolClassOf(classes, g.Action)
			if !ok || (tc.Class == "" && !tc.Unknown) {
				ok = false
				tc = tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true}
			}
			units[strings.ToLower(g.Action)], apps[strings.ToLower(g.Action)] = tc.AmountUnit, tc.AppName
			deletes[strings.ToLower(g.Action)] = tc.Class == mandate.ClassDelete && !tc.Unknown && !tc.RunsText
			runsText[strings.ToLower(g.Action)] = tc.RunsText
			gv := gateOfBeside(m, g, tc, beside, now)
			if gv.gate == gateUnknown || gv.otherwise == gateUnknown {
				return nil, errLinesUnread
			}
			sends := tc.Reaches != nil && tc.Reaches.Sends
			c := cardlines.CategoryOf(g.Action, "", false, false, false)
			if ok {
				c = cardlines.CategoryOf(g.Action, tc.Class, tc.Unknown, readOnly[g.Action], sends)
				if g.Kind != "" && g.KindFrom == "person" || g.LooksByMark() && saidAlone(tc, g) {
					// What the person said it does is what its line is about, or what its app's mark says on a Card that names it.
					c = cardlines.CategoryOf(g.Action, g.Kind, false, false, sends && g.Kind != string(mandate.ClassDelete))
					deletes[strings.ToLower(g.Action)] = g.Kind == string(mandate.ClassDelete)
					runsText[strings.ToLower(g.Action)] = false
				}
			}
			if tc.About() != "" {
				c = cardlines.CategoryOf(g.Action, mandate.ClassRead, false, true, false) // a look: whose record it is, its opening's line says
			}
			if g.SearchesAlone() && gv.gate == gateAsks {
				searches[strings.ToLower(g.Action)] = tc.Sites
			}
			if zero { // on this Card each of its calls asks, a search too
				asksAll[strings.ToLower(g.Action)] = true
			}
			if gv.gate == gateLimits && m.FillsToBuy(g.Action) {
				c = cardlines.CategoryOf(g.Action, "", false, false, false) // known by what it's for: the purchase's own line says it
				fills[strings.ToLower(g.Action)] = true
			}
			// One its Card may decide hands no checkout to its person.
			pay := strings.HasPrefix(strings.ToLower(g.Action), "browse_pay") && !g.Purchase.DecidesAlone()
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
				access := accessGate(g, gv.class)
				// One act is one line: where every call of a send gets what those get, its own line says that it leaves.
				if c != cardlines.Send || tc.HandsOutEvery || cmp.Or(gv.otherwise, gv.gate) != access {
					put(cardlines.DataOut, "access", access)
				}
				if tc.HandsOutEvery {
					continue
				}
				if gv.why == gateWhyAccess {
					gv.gate = gv.otherwise
				}
			} else if tc.Sheds && gv.why == gateWhyAccess {
				// Calls that reach somebody, or let somebody in, by an argument
				// they send are data leaving; the tool's others are its own kind.
				put(cardlines.DataOut, "access", gv.gate)
				gv.gate = gv.otherwise
			}
			put(c, "", gv.gate)
			// A money opening whose calls run within the Cards' figures while
			// the grant's other calls ask (gate_within): those calls run.
			if len(gv.within) > 0 {
				put(c, "within", gateLimits)
			}
		}
	}
	// One tool's calls of a category are one tool to its reader: where some run
	// within their figures and others ask, it goes ahead, as its limits say.
	called, err := h.namesRead(r, tenantID, names, classes)
	if err != nil {
		return nil, err
	}
	if kept, ok := r.Context().Value(namesKey{}).(*[]agentdrafts.ToolName); ok {
		*kept = toolNamesOf(names, called)
	}
	var tools []cardlines.Tool
	at := map[key]int{}
	for _, k := range keys {
		c := merged[k]
		t := cardlines.Tool{Category: k.category, Action: k.action, Name: called[k.action], Unit: units[k.action], App: apps[k.action], Deletes: k.category == "change" && deletes[k.action], RunsText: k.category == "change" && runsText[k.action], Held: c.held && !c.shut, Shut: c.shut, Pay: c.pay, AsksUnclear: fills[k.action] && !c.shut}
		if c.held && !c.shut && !asksAll[k.action] {
			t.Searches = searches[k.action]
		}
		one := key{category: k.category, action: k.action}
		i, ok := at[one]
		if !ok {
			at[one] = len(tools)
			tools = append(tools, t)
			continue
		}
		had := &tools[i]
		had.Held, had.Shut = (had.Held || had.Shut) && (t.Held || t.Shut) && !(had.Shut && t.Shut), had.Shut && t.Shut
	}
	lines, err := cardlines.Draw(tools)
	for i, l := range lines {
		if slices.Contains(l.Actions, cardwords.PhoneClaim) {
			lines[i].Notice = cardwords.PhoneNoticeVersion
		}
	}
	return lines, err
}

// besideDraft is the Cards a drafted call is read beside: the draft's own,
// and the account's Cards in force but those the draft revises (same id) and
// those it ends (withEnding): past the yes, no call is read against them.
func (h *MandatesHandler) besideDraft(r *http.Request, tenantID string, cards []mandate.Mandate) ([]mandate.Mandate, error) {
	existing, err := h.accountCards(r.Context(), tenantID)
	if err != nil {
		return nil, err
	}
	now := h.now()
	beside := make([]mandate.Mandate, len(cards))
	for i, c := range cards {
		beside[i] = asStored(c, existing) // what happens past its limits, as issued
	}
	for _, o := range existing {
		if o.Active(now) && !ending(r, o.ID) && !slices.ContainsFunc(cards, func(c mandate.Mandate) bool { return c.ID == o.ID }) {
			beside = append(beside, o)
		}
	}
	return beside, nil
}

// readTogether is a shown draft's Cards as a call is decided against them, in
// raw's order, then the Cards read beside them (besideDraft): what each Card's
// row says is worked out from the same Cards as the draft's lines
// (drawLines). A cap on one Card and a total on another bound a payment
// together, so a row read from its Card alone would say that it asks while the
// lines, and KIFF, let it go. nil when they can't be read: each row then says
// what its Card alone does.
func (h *MandatesHandler) readTogether(r *http.Request, tenantID string, d agentdrafts.D, raw []json.RawMessage, picks *kindPicks, domains domainReads) []mandate.Mandate {
	cards, ok := h.asDrafted(r, tenantID, raw, domains)
	if !ok {
		return nil
	}
	for i, m := range cards {
		cards[i] = asRead(d, h.signedNow(r, tenantID, m))
	}
	classes, _ := h.toolClassesRead(r, tenantID)
	picks.applyTo(cards, classes)
	beside, err := h.besideDraft(r, tenantID, cards)
	if err != nil {
		return nil
	}
	return beside
}

// saidMoneyRuns says of a tool whether a draft's stored lines told its owner
// that its payments go ahead, in the currency unit.
func saidMoneyRuns(raw json.RawMessage) func(action, unit string) bool {
	var lines []cardlines.Line
	if json.Unmarshal(raw, &lines) != nil {
		lines = nil
	}
	return func(action, unit string) bool {
		return cardlines.Says(lines, cardlines.GoesAhead, "money", action, unit)
	}
}

// keptLines are a draft's lines as stored; none where it has none that read.
func keptLines(raw json.RawMessage) []cardlines.Line {
	var lines []cardlines.Line
	if len(raw) == 0 || json.Unmarshal(raw, &lines) != nil {
		return nil
	}
	return lines
}

// noticeChanged says whether lines, a draft's, were kept under other words of
// what a phone line's callers must be told than KIFF says now. Such a draft
// shows no lines and is never confirmed: it's drafted again.
func noticeChanged(lines []cardlines.Line) bool {
	return slices.ContainsFunc(lines, func(l cardlines.Line) bool {
		return slices.Contains(l.Actions, cardwords.PhoneClaim) && l.Notice != cardwords.PhoneNoticeVersion
	})
}

const noticeChangedMsg = "what callers must be told changed since this draft was made; draft it again"

// noCards reports whether raw, a draft's Cards, has none.
func noCards(raw json.RawMessage) bool {
	var cards []json.RawMessage
	return json.Unmarshal(raw, &cards) == nil && len(cards) == 0
}

// categoryLinesView is a draft's stored lines in w's words, each with its
// group and category, for the apps to head by group, with a line first for
// each connection its approval makes, and last when its taf works (Starts) and each agent that gets
// the work (HandsTo); nil when the draft has none or
// KIFF has no words for one of them.
func categoryLinesView(d agentdrafts.D, titles map[string]string, classes map[string]tooloutcome.ToolClass, w *words.Words, now time.Time) []map[string]any {
	hands := handsToLines(d.HandsTo, w)
	if len(hands) != len(d.HandsTo) {
		return nil
	}
	starts, said := startsLines(d, w, now)
	if !said {
		return nil
	}
	cs, lines := d.Connects, keptLines(d.Lines)
	if len(d.Lines) == 0 && len(d.Connects) == 0 && len(starts)+len(hands) > 0 && noCards(d.Cards) {
		return append(starts, hands...) // an agent with no tools of its own
	}
	if len(lines) == 0 || noticeChanged(lines) {
		return nil
	}
	drawn, err := cardwords.CategoryWords(lines, d.Revision || len(d.HandsTo) > 0, w)
	if err != nil {
		return nil
	}
	out := connectionLines(cs, lines, titles, classes, w)
	if len(out) != len(cs) {
		return nil
	}
	narrowed := narrowedTools(d.Cards)
	for i, l := range lines {
		line := map[string]any{"group": l.Group, "category": l.Category, "words": drawn[i]}
		if kind := saysKind(l, narrowed, w); kind != "" && len(d.Cards) > 0 { // on an approval: once in force, the headings say enough
			line[categoryWordsKey] = kind
		}
		if len(l.Apps) > 0 {
			line["apps"] = l.Apps
		}
		if l.Act != "" {
			line["act"] = l.Act
		}
		if cardwords.Folded(l) {
			line["folded"] = true
		}
		if len(leavesAlone(l, lines, classes)) > 0 {
			line[inSightKey] = true
		}
		out = append(out, line)
	}
	return append(append(out, starts...), hands...)
}
