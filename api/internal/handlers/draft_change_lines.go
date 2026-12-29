package handlers

import (
	"cmp"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// What a yes lets the agent do beyond before, what it takes away and what it leaves alone stand among a change's lines. The others
// are drawn from the Cards it writes, so a tool or a limit that goes was in none of them, whether one that stays was rested on how
// the limits fall into Cards, and where a limit's Card only ends no line said that the tool now goes by itself. They're read from the Cards: those in force, against those in force after the yes. They're signed by nobody,
// as the terms are (withTerms), and nothing is enforced by them.

const (
	// moreCategory is what the yes lets the agent do beyond before: a line of widens, in the same words.
	moreCategory = "more"
	// movedCategory is a figure that a yes moves, up or down: as it stands, and as it would.
	movedCategory = "changed"
	goneCategory  = "no_longer"
	keptCategory  = "as_before"
	// changeUnsaidKey is on a view whose change can't be said whole. changeUnread reads it, and no such draft is served to be approved.
	changeUnsaidKey = "change_unsaid"
	// mostKept is how many apps or tools that stay are named; past it one line speaks for all.
	mostKept = 3
)

// cardFigure is one limit of a Card: a grant's cap, or a total.
type cardFigure struct {
	of, per, window, past string
	card, grant, at       int // where it stands: the Card, its grant (-1 for a total), which of them
	tools                 []string
}

func (f cardFigure) counted(o cardFigure) bool {
	return strings.EqualFold(f.of, o.of) && strings.EqualFold(f.per, o.per) && (f.grant >= 0) == (o.grant >= 0)
}

// compare orders figures by what they say, and never by where they stand.
func (f cardFigure) compare(o cardFigure) int {
	total := func(f cardFigure) int { return min(f.grant, 0) * -1 }
	return cmp.Or(slices.Compare(f.tools, o.tools), cmp.Compare(total(f), total(o)), cmp.Compare(f.of, o.of), cmp.Compare(f.per, o.per),
		cmp.Compare(f.window, o.window), cmp.Compare(f.past, o.past))
}

// cardFigures are the limits of cards that their owner reads as figures: KIFF's own stop isn't one, nor is a count of 0, which says
// that each call asks.
func cardFigures(cards []mandate.Mandate) []cardFigure {
	var out []cardFigure
	for i, m := range cards {
		past := policyView(m.OnExceed)
		var all []string
		for g, grant := range m.Grants {
			action := strings.ToLower(grant.Action)
			all = append(all, action)
			for n, p := range grant.PerAction {
				out = append(out, cardFigure{of: p.Quantity.String(), past: past, card: i, grant: g, at: n, tools: []string{action}})
			}
		}
		for n, a := range m.Aggregates {
			if a.Guard() || a.Limit == 0 && a.Quantity.Kind == mandate.KindCount && a.Quantity.Per == "" {
				continue
			}
			tools := all
			if len(a.Quantity.Actions) > 0 {
				tools = nil
				for _, t := range a.Quantity.Actions {
					tools = append(tools, strings.ToLower(t))
				}
			}
			of := a.Quantity
			of.Actions, of.Per = nil, ""
			out = append(out, cardFigure{of: of.String(), per: a.Quantity.Per, window: string(a.Window), past: past, card: i, grant: -1, at: n, tools: tools})
		}
	}
	return out
}

// movedFigure is one figure as it stood and as it would stand, each with the tools it's so for.
type movedFigure struct{ was, is cardFigure }

// goneFigures are the figures of before that no longer bind a tool that stays, each with the tools it's gone for, and those that
// stand by another one now: one whose sum, time or end changed isn't gone. Each is matched with its nearest, so of two that were, the one that's left isn't taken for the other.
func goneFigures(before, after []cardFigure, stays []string) ([]cardFigure, []movedFigure) {
	stays = slices.Sorted(slices.Values(stays)) // one change always reads the same, whatever order its Cards come in
	gone := make([][]string, len(before))
	var pairs [][2]int
	stand := map[[2]int][]string{}
	for _, tool := range stays {
		var was, is []int
		for i, f := range before {
			if slices.Contains(f.tools, tool) {
				was = append(was, i)
			}
		}
		for i, f := range after {
			if slices.Contains(f.tools, tool) {
				is = append(is, i)
			}
		}
		for _, near := range []func(a, b cardFigure) bool{
			func(a, b cardFigure) bool { return a.counted(b) && a.window == b.window && a.past == b.past },
			func(a, b cardFigure) bool { return a.counted(b) && a.window == b.window },
			cardFigure.counted,
		} {
			was = slices.DeleteFunc(was, func(w int) bool {
				at := slices.IndexFunc(is, func(i int) bool { return near(before[w], after[i]) })
				if at >= 0 {
					pair := [2]int{w, is[at]}
					if stand[pair] == nil {
						pairs = append(pairs, pair)
					}
					stand[pair] = append(stand[pair], tool)
					is = slices.Delete(is, at, at+1)
				}
				return at >= 0
			})
		}
		for _, w := range was {
			gone[w] = append(gone[w], tool)
		}
	}
	var out []cardFigure
	for i, tools := range gone {
		if len(tools) > 0 {
			f := before[i]
			f.tools = tools
			out = append(out, f)
		}
	}
	var moved []movedFigure
	for _, p := range pairs {
		m := movedFigure{before[p[0]], after[p[1]]}
		m.was.tools, m.is.tools = stand[p], stand[p]
		moved = append(moved, m)
	}
	// Tool by tool, what each call may carry before a total.
	slices.SortStableFunc(out, cardFigure.compare)
	slices.SortStableFunc(moved, func(a, b movedFigure) int { return cmp.Or(a.was.compare(b.was), a.is.compare(b.is)) })
	return out, moved
}

// grantsOf are the tools of cards, lowercase, each once, in the Cards' order.
func grantsOf(cards []mandate.Mandate) []string {
	var out []string
	for _, m := range cards {
		for _, g := range m.Grants {
			if a := strings.ToLower(g.Action); !slices.Contains(out, a) {
				out = append(out, a)
			}
		}
	}
	return out
}

func grantWhere(cards []mandate.Mandate, action string, is func(mandate.Grant) bool) *mandate.Grant {
	for i := range cards {
		for j := range cards[i].Grants {
			if g := &cards[i].Grants[j]; strings.EqualFold(g.Action, action) && is(*g) {
				return g
			}
		}
	}
	return nil
}

// apart tells the tool at i from the others of grants with its title, as people do: by the sites its connection is for. Where one
// of them has none, or two have the same, that says nothing, and it's told by its name in words.
func apart(grants []cardwords.Grant, i int, classes map[string]tooloutcome.ToolClass, w *words.Words) string {
	sites := func(action string) string {
		of := classes[action].Sites
		if of == nil {
			of = classes[strings.ToLower(action)].Sites
		}
		out := make([]string, len(of))
		for j, site := range of {
			out[j] = cardwords.Escaped(site)
		}
		return strings.Join(out, w.ListSep)
	}
	mine := sites(grants[i].Action)
	for _, g := range grants {
		if strings.EqualFold(g.Title, grants[i].Title) && !strings.EqualFold(g.Action, grants[i].Action) && (mine == "" || sites(g.Action) == "" || sites(g.Action) == mine) {
			return cardwords.ToolWords(grants[i].Action)
		}
	}
	return mine
}

// withWhatChanges puts on v, a change that waits for its yes, what the yes lets the agent do beyond before (widens), first, then what
// it takes away, and what it leaves alone. drafted are its Cards as they'd be issued, all of them or it isn't said.
func (h *MandatesHandler) withWhatChanges(r *http.Request, tenantID string, d agentdrafts.D, v map[string]any, drafted []mandate.Mandate, widens []cardWidening, cards int, domains domainReads, titles map[string]string, classes map[string]tooloutcome.ToolClass, unproved cardTools) {
	if !d.Revision || d.Status != "" && d.Status != agentdrafts.Draft && d.Status != agentdrafts.Trying {
		return
	}
	lines, _ := v["category_lines"].([]map[string]any)
	// With no lines the apps draw its Cards, and a line of ours alone would stand in their place. So what goes has nowhere to be
	// said, and where anything does, the change isn't served.
	fromCards := cards > 0 && len(lines) == 0
	inForce, err := h.accountCards(r.Context(), tenantID)
	if err != nil || len(drafted) != cards {
		v[changeUnsaidKey] = true
		return
	}
	stored := h.storedTools(r, tenantID)
	before := slices.DeleteFunc(slices.Clone(inForce), func(m mandate.Mandate) bool {
		if !m.HeldBy(d.AgentID) || !m.Active(h.now()) || !gatewayCard(m) {
			return true
		}
		own, _ := platformCard(m, classes, stored)
		return own // signed on its own
	})
	writes := func(id string) bool {
		return slices.ContainsFunc(drafted, func(m mandate.Mandate) bool { return m.ID == id })
	}
	var stand, changed []mandate.Mandate
	for _, m := range before {
		if writes(m.ID) || ending(r, m.ID) {
			changed = append(changed, m)
		} else {
			stand = append(stand, m)
		}
	}
	// As they'd be issued over the Card each revises: what a draft leaves out, such as what happens past its limits, it keeps.
	drafted = slices.Clone(drafted)
	for i, m := range drafted {
		if at := slices.IndexFunc(before, func(b mandate.Mandate) bool { return b.ID == m.ID }); at >= 0 {
			drafted[i] = mandate.AsIssuedOver(m, &before[at])
		}
	}
	after := slices.Concat(drafted, stand)
	was, is := grantsOf(before), grantsOf(after)

	w := wordsIn(replyLanguage(r))
	var grants []cardwords.Grant
	for _, m := range slices.Concat(before, after) {
		for _, g := range m.Grants {
			grants = append(grants, cardwords.Grant{Action: g.Action, Title: cardwords.Name(g.Action, titles[g.Action])})
		}
	}
	alike := cardwords.Alike(grants)
	name := func(action string) string {
		i := slices.IndexFunc(grants, func(g cardwords.Grant) bool { return strings.EqualFold(g.Action, action) })
		if n := grants[i].Title; !alike[strings.ToLower(n)] {
			return n
		}
		return grants[i].Title + " · " + apart(grants, i, classes, w)
	}
	byKind, _ := h.drawLines(r, tenantID, after)
	group := func(tools ...string) string {
		return cardTerm{Said: cardwords.Said{Counts: tools}}.group(byKind)
	}
	line := func(group, category, words string) map[string]any {
		return map[string]any{"group": group, "category": category, "words": words}
	}

	var gone []map[string]any
	var ended, stays []string
	for _, t := range was {
		if slices.Contains(is, t) {
			stays = append(stays, t)
		} else {
			ended = append(ended, name(t))
		}
	}
	if len(ended) > 0 {
		gone = append(gone, line(cardlines.Cant, goneCategory, w.NoLonger(strings.Join(ended, w.ListSep))))
	}
	shown := map[string]cardwords.Card{}
	saidOf := func(side string, cards []mandate.Mandate, f cardFigure) string {
		at := side + strconv.Itoa(f.card)
		c, ok := shown[at]
		if !ok {
			if c, ok = h.cardInWords(r, tenantID, cards[f.card], domains, titles, unproved); !ok {
				return ""
			}
			shown[at] = c
		}
		return figureInWords(c, f, alike, w)
	}
	figuresGone, figuresMoved := goneFigures(cardFigures(before), cardFigures(after), stays)
	// The figure that was asked for is what its person looks for, and one that nobody asked for is what they have to see: each that
	// moves is said, up or down, as it stands and as it would.
	var moved, more []map[string]any
	figures, buying := map[string]bool{}, map[string]bool{} // the tools whose figures, and whose purchase's terms, are said below
	say := func(tools []string) {
		for _, t := range tools {
			figures[t] = true
		}
	}
	for _, f := range figuresMoved {
		old, next := saidOf("was", before, f.was), saidOf("is", after, f.is)
		if old == "" || next == "" {
			v[changeUnsaidKey] = true
			return
		}
		if old != next {
			moved = append(moved, line(group(f.is.tools...), movedCategory, old+" → "+next))
			say(f.is.tools)
		}
	}
	for _, f := range figuresGone {
		said := saidOf("was", before, f)
		if said == "" {
			v[changeUnsaidKey] = true
			return
		}
		gone = append(gone, line(group(f.tools...), goneCategory, w.NoLonger(said)))
		say(f.tools)
	}
	// A call that asked, and is refused on a Card that refuses past its limits: what lets somebody in has no line of its own there.
	if lost, err := h.askedToLetIn(r, tenantID, before, byKind, stays, classes); err != nil {
		v[changeUnsaidKey] = true
		return
	} else if len(lost.Actions) > 0 {
		said, err := cardwords.CategoryWords([]cardlines.Line{lost}, false, w)
		if err != nil || len(said) != 1 {
			v[changeUnsaidKey] = true
			return
		}
		gone = append(gone, line(cardlines.Cant, goneCategory, w.NoLonger(said[0])))
	}
	for _, t := range stays {
		buys := func(g mandate.Grant) bool { return g.Purchase != nil }
		old := grantWhere(before, t, buys)
		if old == nil {
			continue
		}
		next := &cardwords.Purchase{}
		if g := grantWhere(after, t, buys); g != nil {
			next = shownPurchase(purchaseBody(g.Purchase))
		}
		said, changed, err := purchaseGone(shownPurchase(purchaseBody(old.Purchase)), next, w)
		if err != nil {
			v[changeUnsaidKey] = true
			return
		}
		buying[t] = len(said)+len(changed) > 0
		for _, one := range changed {
			moved = append(moved, line(group(t), movedCategory, name(t)+w.LabelSep+one))
		}
		for _, one := range said {
			gone = append(gone, line(group(t), goneCategory, w.NoLonger(name(t)+w.LabelSep+one)))
		}
	}
	// Each of widens has its line here: its own, or the one below that says its figure as it stands and as it would.
	for _, wide := range widens {
		if wide.figure() && slices.ContainsFunc(wide.tools(), func(t string) bool { return figures[t] }) || wide.purchaseFigure() && buying[strings.ToLower(wide.Tool)] {
			continue
		}
		if _, term, ok := strings.Cut(wide.Words, w.LabelSep); ok && wide.Format == moreThanShownFormat &&
			slices.ContainsFunc(moved, func(l map[string]any) bool { return strings.HasSuffix(l["words"].(string), " → "+term) }) {
			continue
		}
		on := cmp.Or(wide.Group, cardlines.GoesAhead) // of the whole Card where it names no tool
		if wide.Group == "" && wide.Tool != "" {
			on = group(wide.Tool)
		}
		if !slices.ContainsFunc(more, func(l map[string]any) bool { return l["words"] == wide.Words }) {
			more = append(more, line(on, moreCategory, wide.Words))
		}
	}
	gone = append(moved, gone...)
	if fromCards {
		if len(gone) > 0 {
			v[changeUnsaidKey] = true
		}
		return
	}

	// What stays is said where no line of the change is about it: a tool all of whose Cards stand as they were.
	kept := func(t string) bool {
		return slices.Contains(grantsOf(stand), t) && !slices.Contains(grantsOf(drafted), t) && !slices.Contains(grantsOf(changed), t)
	}
	app := func(t string) string { tc, _ := toolClassOf(classes, t); return tc.AppName }
	whole := func(name string) bool { // no tool of that app changes
		return !slices.ContainsFunc(slices.Concat(was, is), func(t string) bool { return app(t) == name && !kept(t) })
	}
	names, in := []string{}, map[string][]string{}
	for _, t := range is {
		if !kept(t) {
			continue
		}
		what := app(t)
		if what == "" || !whole(what) {
			what = name(t)
		}
		if !slices.Contains(names, what) {
			names = append(names, what)
		}
		in[what] = append(in[what], t)
	}
	groups := []string{cardlines.GoesAhead, cardlines.AsksFirst, cardlines.Cant}
	least := func(tools []string) string { // where the freest of them stands
		return slices.MinFunc(tools, func(a, b string) int {
			return cmp.Compare(slices.Index(groups, group(a)), slices.Index(groups, group(b)))
		})
	}
	var same []map[string]any
	if len(names) > mostKept {
		var all []string
		for _, n := range names {
			all = append(all, in[n]...)
		}
		same = append(same, line(group(least(all)), keptCategory, w.RestAsBefore()))
	} else {
		for _, g := range groups {
			var here []string
			for _, n := range names {
				if group(least(in[n])) == g {
					here = append(here, n)
				}
			}
			if len(here) > 0 {
				same = append(same, line(g, keptCategory, w.AsBefore(strings.Join(here, w.ListSep))))
			}
		}
	}
	if len(more)+len(gone)+len(same) == 0 {
		return
	}
	at := slices.IndexFunc(lines, func(l map[string]any) bool { return l["category"] == "unclear" || l["category"] == "closed" })
	if at < 0 {
		at = len(lines)
	}
	v["category_lines"] = slices.Concat(more, gone, lines[:at], same, lines[at:])
}

// askedToLetIn is the line that before had of calls that share something or let somebody in, of the tools that stay and have none of it
// among after, the lines of the Cards to come. Not an error where the Cards as they stand have no lines at all: a tool that KIFF can't
// tell runs on them, and what's said of it is said by the lines to come.
func (h *MandatesHandler) askedToLetIn(r *http.Request, tenantID string, before []mandate.Mandate, after []cardlines.Line, stays []string, classes map[string]tooloutcome.ToolClass) (cardlines.Line, error) {
	was, err := h.drawLines(r, tenantID, before)
	if err != nil && !unsaid(err) {
		return cardlines.Line{}, err
	}
	for _, l := range was {
		if l.Category != cardlines.DataOut || l.Tool != "" || l.Group == cardlines.Cant {
			continue
		}
		l.Actions = slices.DeleteFunc(slices.Clone(l.Actions), func(t string) bool {
			return !slices.Contains(stays, t) || slices.ContainsFunc(after, func(o cardlines.Line) bool {
				return o.Category == cardlines.DataOut && slices.Contains(o.Actions, t)
			})
		})
		l.Apps = nil // those of the tools that are left, where each has one
		for _, t := range l.Actions {
			c, _ := toolClassOf(classes, t)
			if c.AppName == "" {
				l.Apps = nil
				break
			}
			if !slices.Contains(l.Apps, c.AppName) {
				l.Apps = append(l.Apps, c.AppName)
			}
		}
		slices.Sort(l.Apps)
		return l, nil
	}
	return cardlines.Line{}, nil
}

// cardInWords is m as its lines are worded from, each of its amounts in its unit.
func (h *MandatesHandler) cardInWords(r *http.Request, tenantID string, m mandate.Mandate, domains domainReads, titles map[string]string, unproved cardTools) (cardwords.Card, bool) {
	b, _ := json.Marshal(mandateView(m, h.now()))
	var now map[string]any
	var body mandateBody
	if json.Unmarshal(b, &now) != nil || json.Unmarshal(b, &body) != nil {
		return cardwords.Card{}, false
	}
	h.shapeCard(r, tenantID, body, now, domains, titles)
	c := shownCard(now, unproved)
	return c, len(c.Grants) == len(m.Grants) && len(c.Aggregates) == len(m.Aggregates)
}

// figureInWords is f as c's own line says it, of the tools f names alone; "" where it can't be said.
func figureInWords(c cardwords.Card, f cardFigure, alike map[string]bool, w *words.Words) string {
	one := c
	one.Together, one.Grants, one.Aggregates = true, nil, nil
	for i, g := range c.Grants {
		if !slices.Contains(f.tools, strings.ToLower(g.Action)) {
			continue
		}
		caps := g.PerAction
		g.PerAction, g.Purchase = nil, nil
		if i == f.grant {
			g.PerAction = caps[f.at : f.at+1]
		}
		one.Grants = append(one.Grants, g)
	}
	if f.grant < 0 {
		a := c.Aggregates[f.at]
		if len(a.Actions) > 0 {
			a.Actions = slices.DeleteFunc(slices.Clone(a.Actions), func(t string) bool { return !slices.Contains(f.tools, strings.ToLower(t)) })
		}
		one.Aggregates = []cardwords.Aggregate{a}
	}
	said, err := cardwords.Say(one, alike, w)
	if err != nil {
		return ""
	}
	if i := slices.IndexFunc(said, func(s cardwords.Said) bool { return s.Figure }); i >= 0 {
		return said[i].Words
	}
	return ""
}

// termsOn are the terms of p that rest on the limit that none takes away.
func termsOn(p cardwords.Purchase, none func(p *cardwords.Purchase), w *words.Words) ([]string, error) {
	p.Bought = nil // what it begins with is said under its limit, and is no limit
	terms, err := cardwords.PurchaseTerms(p, w)
	if err != nil {
		return nil, err
	}
	none(&p)
	rest, err := cardwords.PurchaseTerms(p, w)
	if err != nil {
		return nil, err
	}
	var out []string
	for _, t := range terms {
		if !slices.ContainsFunc(rest, func(o cardwords.Term) bool { return o.Words == t.Words }) {
			out = append(out, t.Words)
		}
	}
	return out, nil
}

// purchaseGone are the limits of was, a purchase's, that is has none of, as was's own terms say them, and those that is has another
// figure of, as each says its own.
func purchaseGone(was, is *cardwords.Purchase, w *words.Words) (gone, moved []string, err error) {
	for _, l := range []struct {
		value func(p *cardwords.Purchase) any
		none  func(p *cardwords.Purchase)
	}{
		{func(p *cardwords.Purchase) any { return p.PerPurchase }, func(p *cardwords.Purchase) { p.PerPurchase = 0 }},
		{func(p *cardwords.Purchase) any { return p.PerDay }, func(p *cardwords.Purchase) { p.PerDay = 0 }},
		{func(p *cardwords.Purchase) any { return p.PerWeek }, func(p *cardwords.Purchase) { p.PerWeek = 0 }},
		{func(p *cardwords.Purchase) any { return p.PerMonth }, func(p *cardwords.Purchase) { p.PerMonth = 0 }},
		{func(p *cardwords.Purchase) any { return p.PerDayCount }, func(p *cardwords.Purchase) { p.PerDayCount = 0 }},
		{func(p *cardwords.Purchase) any { return p.PerHour }, func(p *cardwords.Purchase) { p.PerHour = 0 }},
		{func(p *cardwords.Purchase) any { return p.PriceUpTo }, func(p *cardwords.Purchase) { p.PriceUpTo = 0 }},
		{func(p *cardwords.Purchase) any { return len(p.Categories) }, func(p *cardwords.Purchase) { p.Categories = nil }},
		{func(p *cardwords.Purchase) any { return strings.Join(p.Shops, " ") }, func(p *cardwords.Purchase) { p.Shops = nil }},
	} {
		without := *was
		l.none(&without)
		empty := l.value(&without)
		if l.value(was) == empty || l.value(is) == l.value(was) {
			continue
		}
		old, err := termsOn(*was, l.none, w)
		if err != nil {
			return nil, nil, err
		}
		if l.value(is) == empty {
			gone = append(gone, old...)
			continue
		}
		next, err := termsOn(*is, l.none, w)
		if err != nil {
			return nil, nil, err
		}
		moved = append(moved, strings.Join(old, w.ListSep)+" → "+strings.Join(next, w.ListSep))
	}
	return gone, moved, nil
}
