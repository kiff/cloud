package handlers

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/kiff/cloud/contract"
	"maps"
	"net/http"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// The widening rule of the approval window (kiff/tafs#494): a Card change is routine, signed with a tap inside an open window, only
// where it lets its holder do nothing more. That's told of all the Cards the holder has, before against after, since every Card that
// covers a call binds it (widensTogether, mandate.WidensTogether): a limit that moved to another Card is no limit gone, and one more
// Card that only binds gives nothing. Where that can't be told, each Card is held against itself (mandate.Widens), and any difference
// widens. Anything that widens is critical: the phone's approval key, behind its fingerprint, every time. A holder's first Cards are
// routine where they open no category (K4).

// cardWidening is one way a change widens a Card in force, with the Card.
type cardWidening struct {
	Card string `json:"card"`
	mandate.Widening
	// Tool is the action the line is about, as the Card's own lines name it (cardlines.Line.Actions), and Group and Category
	// are the line its calls stand on in the draft (placeWidenings): so an app marks that line, and says of a tool that's
	// added whether it goes ahead or asks. None for a line about the whole Card, or where no line of the draft is about it.
	Tool     string `json:"action,omitempty"`
	Group    string `json:"group,omitempty"`
	Category string `json:"category,omitempty"`
	// inForce and next are the Card in force and the Card it becomes, for
	// a change to one; inForce is nil for a new Card. Not sent.
	inForce, next *mandate.Mandate
	// alone are the tools that would go by themselves where they asked, each call or one past the figure the line is about, as the
	// line says, and bounds the Cards whose figures bind them then.
	alone  []string
	bounds []*mandate.Mandate
}

// figure says whether w is a limit's own figure or time, moved or gone, and no more: a change's lines say it as it stands and as it
// would (withWhatChanges). One whose words say that the tool goes by itself now isn't.
func (w cardWidening) figure() bool {
	switch w.Format {
	case mandate.CeilingGone, mandate.CeilingStays, mandate.CeilingAsks, mandate.CeilingOwn, countAgainFormat:
		return false
	}
	return len(w.alone) == 0 && (w.Kind == "aggregate" || w.Kind == "per_action")
}

// purchaseFigure says whether w is a purchase's own limit, raised or gone: its terms are said as they stand and as they would.
func (w cardWidening) purchaseFigure() bool {
	return w.Kind == "purchase" && strings.HasPrefix(w.Format, "Raises %s's limit ")
}

// moreThanShownFormat is how mandate says that a purchase may cost more than the shop showed.
const moreThanShownFormat = "Lets %s's purchases go up to %d more than shown"

// tools are those that a line about a figure is about, lowercase: the one a cap is on, or those a total counts.
func (w cardWidening) tools() []string {
	var out []string
	switch {
	case w.Action != "":
		out = []string{w.Action}
	case w.Total != nil && len(w.Total.Quantity.Actions) > 0:
		out = slices.Clone(w.Total.Quantity.Actions)
	case w.inForce != nil:
		return grantsOf([]mandate.Mandate{*w.inForce})
	}
	for i := range out {
		out[i] = strings.ToLower(out[i])
	}
	return out
}

// widensInForce says how cards widen the Cards in force they revise, each
// as issuing would read it over the Card in force (AsIssuedOver). An
// opening in a reviewed category reads as that category's line, in the
// reader's language (categoryWords).
func (h *MandatesHandler) widensInForce(r *http.Request, tenantID string, cards []mandate.Mandate) ([]cardWidening, error) {
	ws, err := h.widensInForceOf(r.Context(), tenantID, cards, h.asksNow(r, tenantID))
	if err != nil {
		return nil, err
	}
	if ws, err = h.limitWords(r, tenantID, ws); err != nil {
		return nil, err
	}
	ws = h.categoryWords(r, tenantID, ws)
	if slices.ContainsFunc(ws, func(w cardWidening) bool { return w.Action != "" }) {
		ws = widensByName(ws, h.toolTitles(r, tenantID), wordsIn(replyLanguage(r)))
	}
	if err := moreThanShown(ws, wordsIn(replyLanguage(r))); err != nil {
		return nil, err
	}
	return widenWords(replyLanguage(r), ws), nil
}

// moreThanShown says that a purchase may cost more than the shop showed, or that what was bought is counted from nought, as the Card's own
// line does, each amount as money: mandate has it in the currency's smallest unit.
func moreThanShown(ws []cardWidening, wd *words.Words) error {
	for i, w := range ws {
		again := w.Format == mandate.BuyingAgain || w.Format == mandate.BuyingDayAgain
		if w.Format != moreThanShownFormat && !again || w.next == nil {
			continue
		}
		g := grantWhere([]mandate.Mandate{*w.next}, w.Tool, func(g mandate.Grant) bool { return g.Purchase != nil })
		if g == nil {
			return fmt.Errorf("no rule for buying on %s", w.Tool)
		}
		terms, err := termsOn(*shownPurchase(purchaseBody(g.Purchase)), func(p *cardwords.Purchase) {
			if !again {
				p.PriceUpTo = 0
				return
			}
			p.PerDay, p.PerDayCount = 0, 0
			if w.Format == mandate.BuyingAgain {
				p.PerWeek, p.PerMonth, p.PerHour = 0, 0, 0
			}
		}, wd)
		if err != nil {
			return err
		}
		if again { // as a total's own line, with the Card's terms for what begins again
			ws[i].Format, ws[i].Args = words.CountAgain, []any{strings.Join(terms, wd.ListSep)}
			ws[i].Words = mandate.English(ws[i].Format, ws[i].Args)
			continue
		}
		ws[i].Words = fmt.Sprint(w.Args[0]) + wd.LabelSep + strings.Join(terms, wd.ListSep)
	}
	return nil
}

// widensByName says the tool of each line by its title, as the Card's own lines do, and a kind of shop by its name, never by
// KIFF's id for it. A line that has its words already keeps them.
func widensByName(ws []cardWidening, titles map[string]string, wd *words.Words) []cardWidening {
	for i, w := range ws {
		if w.Action == "" {
			continue
		}
		ws[i].Tool = w.Action
		if w.Format == "" || w.Words != mandate.English(w.Format, w.Args) {
			continue
		}
		args := slices.Clone(w.Args)
		for j, a := range args {
			if s, ok := a.(string); ok && s == w.Action {
				args[j] = cardwords.Name(s, titles[s])
			} else if kind := wd.ShopKinds[s]; ok && w.Kind == "purchase" && kind != "" {
				args[j] = kind
			}
		}
		ws[i].Args, ws[i].Words = args, mandate.English(w.Format, args)
	}
	return ws
}

// placeWidenings puts beside each line the line of the draft (drawn, as KIFF stores them) that its tool's calls stand on:
// what goes ahead first, as a term of the Card stands (cardTerm.group).
func placeWidenings(ws []cardWidening, drawn json.RawMessage) {
	var byKind []cardlines.Line
	if json.Unmarshal(drawn, &byKind) != nil {
		return
	}
	for i, w := range ws {
		if w.Tool == "" {
			continue
		}
		about := func(l cardlines.Line) bool {
			return slices.ContainsFunc(l.Actions, func(a string) bool { return strings.EqualFold(a, w.Tool) })
		}
		for _, first := range []func(cardlines.Line) bool{
			func(l cardlines.Line) bool { return l.Category != cardlines.DataOut && l.Group == cardlines.GoesAhead },
			func(l cardlines.Line) bool { return l.Category != cardlines.DataOut },
			func(cardlines.Line) bool { return true },
		} {
			if at := slices.IndexFunc(byKind, func(l cardlines.Line) bool { return first(l) && about(l) }); at >= 0 {
				ws[i].Group, ws[i].Category = byKind[at].Group, byKind[at].Category
				break
			}
		}
	}
}

// limitWords says each limit line of a change (a total's, a per-call
// limit's) with the Card's own words for the limits it's about, as the
// Card's lines say them (cardwords): "Raises a limit: €300 in total a day
// → €500 in total a day", never mandate's "sum(amount_cents) … from 30000
// to 50000". An amount is in the unit the Card's tools declare for it, a
// count is calls, a per-item total says for each item, a tool is its title.
// A figure the change replaces reads in the units of the Card in force, a
// new figure in the new Card's. The reader's language when KIFF has the
// line in it, else English, whole. A line it can't say that way (a window
// KIFF has no words for, a Card with no domain or one since deleted) keeps
// mandate's. When a
// Card's tools can't be read, it says no line at all: an amount without
// its unit would read a hundred times what it is.
func (h *MandatesHandler) limitWords(r *http.Request, tenantID string, ws []cardWidening) ([]cardWidening, error) {
	limits := false
	for _, w := range ws {
		limits = limits || w.Kind == "aggregate" || w.Kind == "per_action" || w.Kind == mandate.GoesAlone
	}
	if !limits {
		return ws, nil
	}
	lang := replyLanguage(r)
	if _, ok := words.WideningIn(words.Lang(lang), words.LimitRemoved, []any{""}); !ok {
		lang = string(words.EN)
	}
	wd := wordsIn(lang)
	titles := h.toolTitles(r, tenantID)
	actionsByDomain := map[string][]domain.ActionSpec{}
	unitsOf := func(c *mandate.Mandate) (map[string]domain.ParameterSpec, error) {
		if c == nil {
			return nil, nil
		}
		sel := cardDomain(*c)
		if sel == "" {
			return nil, nil
		}
		actions, seen := actionsByDomain[sel]
		if !seen {
			var err error
			actions, _, err = h.actionsFor(r, tenantID, sel)
			if errors.Is(err, domain.ErrDomainNotFound) {
				// A domain since deleted: its tools declare nothing, and
				// the line stays mandate's.
				return nil, nil
			}
			if err != nil {
				return nil, err
			}
			actionsByDomain[sel] = actions
		}
		return cardUnits(actions, *c), nil
	}
	in := func(format string, args []any) string {
		if s, ok := words.WideningIn(words.Lang(lang), format, args); ok && lang != string(words.EN) {
			return s
		}
		return fmt.Sprintf(format, args...)
	}
	// alone says that ws[i]'s tools go by themselves now, as format has it of what asked, and how far: every figure that binds them, on
	// whichever Card.
	alone := func(i int, format string, asked ...any) error {
		w := ws[i]
		far, err := goesAsFar(w, unitsOf, wd)
		if err != nil {
			return err
		}
		var tools []string
		for _, x := range w.alone {
			tools = append(tools, cardwords.Name(x, titles[x]))
		}
		ws[i].Tool = w.alone[0]
		ws[i].Words = in(format, append([]any{strings.Join(tools, wd.ListSep)}, asked...))
		if len(far) > 0 {
			ws[i].Words += wd.LabelSep + strings.Join(far, wd.ListSep)
		}
		return nil
	}
	for i, w := range ws {
		if w.Kind == mandate.GoesAlone {
			if err := alone(i, w.Format); err != nil {
				return nil, err
			}
			continue
		}
		if w.Kind != "aggregate" && w.Kind != "per_action" {
			continue
		}
		was, err := unitsOf(w.inForce)
		if err != nil {
			return nil, err
		}
		now, err := unitsOf(w.next)
		if err != nil {
			return nil, err
		}
		if was == nil || now == nil {
			continue
		}
		format, args, ok := limitLine(w, was, now, titles, wd)
		if !ok {
			continue
		}
		// A figure past which it asked, raised or gone: said as what goes by itself now.
		if len(w.alone) > 0 {
			format, args = words.AlonePast, args[:1]
			if q, most, ok := capWas(w); ok {
				format, args = words.AloneOver, []any{limitAmount(q, most, was, wd)}
			}
			if err := alone(i, format, args...); err != nil {
				return nil, err
			}
			continue
		}
		ws[i].Words = in(format, args)
	}
	return ws, nil
}

// goesAsFar are the figures that a tool going by itself is held to, each total before what one call may carry.
func goesAsFar(w cardWidening, unitsOf func(*mandate.Mandate) (map[string]domain.ParameterSpec, error), wd *words.Words) ([]string, error) {
	var totals, each []string
	keep := func(to *[]string, said string) {
		if !slices.Contains(*to, said) {
			*to = append(*to, said)
		}
	}
	for _, c := range w.bounds {
		units, err := unitsOf(c)
		if err != nil {
			return nil, err
		}
		if units == nil {
			return nil, nil // a figure with no unit reads as another one
		}
		for _, a := range c.Aggregates {
			if a.Guard() || !a.Quantity.Counts(w.alone[0]) {
				continue
			}
			said, ok := totalWords(a, units, wd)
			if !ok {
				return nil, nil
			}
			keep(&totals, said)
		}
		for _, g := range c.Grants {
			for _, p := range g.PerAction {
				if strings.EqualFold(g.Action, w.alone[0]) {
					keep(&each, wd.UpToEach(limitAmount(p.Quantity.String(), p.Max, units, wd)))
				}
			}
		}
	}
	return append(totals, each...), nil
}

// countAgainFormat is how mandate says that a total counts from nothing again.
const countAgainFormat = "Starts the count of the limit of %d on %s %s again"

// capGoneFormat is how mandate says that a cap on each call goes.
const capGoneFormat = "Removes the limit of %d on %s for each %s"

// capRaisedFormat is how it says that one is raised.
const capRaisedFormat = "Raises the limit on %s for each %s from %d to %d"

// capWas is the cap on each call that w says is gone or raised: what it's on, and its figure as it stood.
func capWas(w cardWidening) (q string, most int64, ok bool) {
	switch {
	case w.Format == capGoneFormat && len(w.Args) == 3:
		most, ok = w.Args[0].(int64)
		q, _ = w.Args[1].(string)
	case w.Format == capRaisedFormat && len(w.Args) == 4:
		most, ok = w.Args[2].(int64)
		q, _ = w.Args[0].(string)
	}
	return q, most, ok && q != "" && w.Action != ""
}

// limitLine is a limit line's format and its arguments in the Card's own
// words, a figure the change replaces in the in-force Card's units (was),
// a new one in the new Card's (now); false for a line that isn't one, or
// one it can't say.
func limitLine(w cardWidening, was, now map[string]domain.ParameterSpec, titles map[string]string, wd *words.Words) (string, []any, bool) {
	switch w.Kind {
	case "per_action":
		switch w.Format {
		case capGoneFormat:
			q, limit, ok := capWas(w)
			if !ok {
				return "", nil, false
			}
			return words.ActionLimitRemoved, []any{cardwords.Name(w.Action, titles[w.Action]), wd.UpToEach(limitAmount(q, limit, was, wd))}, true
		case capRaisedFormat:
			if len(w.Args) != 4 {
				return "", nil, false
			}
			q, ok1 := w.Args[0].(string)
			action, ok2 := w.Args[1].(string)
			from, ok3 := w.Args[2].(int64)
			to, ok4 := w.Args[3].(int64)
			if !ok1 || !ok2 || !ok3 || !ok4 || q == "" || action == "" {
				return "", nil, false
			}
			return words.ActionLimitRaised, []any{cardwords.Name(action, titles[action]), wd.UpToEach(limitAmount(q, from, was, wd)),
				wd.UpToEach(limitAmount(q, to, now, wd))}, true
		}
	case "aggregate":
		if w.Total == nil {
			return "", nil, false
		}
		a := *w.Total
		before, ok := totalWords(a, was, wd)
		if !ok {
			return "", nil, false
		}
		switch w.Format {
		case "Removes the limit of %d on %s %s":
			return words.LimitRemoved, []any{before}, true
		case countAgainFormat:
			return words.CountAgain, []any{before}, true
		case mandate.CeilingOwn:
			if w.Next == nil {
				return "", nil, false
			}
			own, ok := totalWords(*w.Next, now, wd)
			return words.CeilingToOwn, []any{own}, ok
		case mandate.CeilingGone, mandate.CeilingStays, mandate.CeilingAsks:
			return "", nil, false // in mandate's words, with no figure
		}
		if w.Next == nil {
			return "", nil, false
		}
		next := a
		switch w.Format {
		case "Raises the limit on %s %s from %d to %d":
			next.Limit = w.Next.Limit
			after, ok := totalWords(next, now, wd)
			return words.LimitRaised, []any{before, after}, ok
		case "Makes the limit on %s reset %s instead of %s":
			next.Window = w.Next.Window
			after, ok := totalWords(next, now, wd)
			return words.LimitPeriod, []any{before, after}, ok
		}
	}
	return "", nil, false
}

// totalWords is a total as the Card's line says it, without what happens
// past it: "€300 in total a day", "20 calls a day for each invoice". KIFF's
// ceiling reads as the calls it counts. false for a window KIFF has no
// words for.
func totalWords(a mandate.Aggregate, units map[string]domain.ParameterSpec, wd *words.Words) (string, bool) {
	window := string(a.Window)
	if !cardwords.KnownWindow(window) {
		return "", false
	}
	q := fmt.Sprint(a.Quantity)
	out := wd.CallCount(a.Limit) + " " + wd.WindowCount[window]
	if cardwords.IsSum(q) {
		out = limitAmount(q, a.Limit, units, wd) + " " + wd.WindowAmount[window]
	}
	if a.Quantity.Per != "" {
		out += " " + cardwords.EachItem(a.Quantity.Per, wd)
	}
	return out, true
}

// limitAmount is a limit's figure as the Card's line says it: an amount
// in the unit the Card's tools declare for its parameter, or a bare number
// that says it has no currency; a count's figure, grouped.
func limitAmount(q string, n int64, units map[string]domain.ParameterSpec, wd *words.Words) string {
	if !cardwords.IsSum(q) {
		return wd.Count(n)
	}
	param := strings.TrimSuffix(strings.TrimPrefix(strings.ToLower(q), "sum("), ")")
	p := units[param]
	return cardwords.Money(n, p.Unit, p.Scale, wd)
}

// widenWords says each widening in the reader's language (words.WideningIn),
// one not yet worded by its category: its English words stay where that
// language has no wording for it.
func widenWords(lang string, ws []cardWidening) []cardWidening {
	for i, w := range ws {
		if w.Format == "" || w.Words != mandate.English(w.Format, w.Args) {
			continue // worded already (a category's line)
		}
		args := make([]any, len(w.Args))
		for j, a := range w.Args {
			if win, ok := a.(mandate.Window); ok {
				args[j] = words.WindowCode(win)
			} else {
				args[j] = a
			}
		}
		if s, ok := words.WideningIn(words.Lang(lang), w.Format, args); ok {
			ws[i].Words = s
		}
	}
	return ws
}

// categoryWords words each opening that the tool's reviewed table puts in a
// category (the gateway's recorded openings, tooloutcome.ToolOpening) as the
// category's line in the reader's language, once per Card and category:
// the owner reads "Send invoices: …" before the fingerprint, never a tool's
// raw name. An opening in no category, or one whose tool's class can't be
// read, keeps its own words. An irreversible opening on a tool whose write
// no review proves reads mandate.UnprovedFormat (Widening.Unproved), and so
// does every one when the classes can't be read.
func (h *MandatesHandler) categoryWords(r *http.Request, tenantID string, ws []cardWidening) []cardWidening {
	opens := false
	for _, w := range ws {
		opens = opens || w.Opening != nil
	}
	if !opens {
		return ws
	}
	classes, read := h.toolClassesRead(r, tenantID)
	lines := wordsIn(replyLanguage(r)).Categories
	seen := map[[2]string]bool{}
	out := make([]cardWidening, 0, len(ws))
	for _, w := range ws {
		// Whose record a look reads is what's opened, whatever else is known of its tool: said once on a Card.
		if o := w.Opening; o != nil && o.Class == mandate.ClassIrreversible && o.Argument == contract.ClassArgAbout {
			if line := wordsIn(replyLanguage(r)).OthersRecord(o.Value); line != "" {
				key := [2]string{w.Card, contract.ClassArgAbout + " " + o.Value}
				if seen[key] {
					continue
				}
				seen[key], w.Words = true, line
			}
			out = append(out, w)
			continue
		}
		// So is a search that goes by itself, and on which sites.
		if o := w.Opening; o != nil && o.Argument == contract.ClassArgStep {
			sites := classes[w.Action].Sites
			for _, site := range sites { // a line for each, as on the Card
				w.Words = cmp.Or(wordsIn(replyLanguage(r)).SearchesAlone(site), w.Words)
				out = append(out, w)
			}
			if len(sites) == 0 {
				out = append(out, w)
			}
			continue
		}
		// A tool whose write no review proves, or any tool when the classes
		// can't be read: its opening says the app doesn't say what it does,
		// never only that it can't be undone.
		if tc := classes[w.Action]; !read || (tc.Unproved && tc.Class == mandate.ClassIrreversible) {
			w.Widening = w.Widening.Unproved()
		}
		if o := w.Opening; o != nil && o.Argument != "" {
			for _, to := range classes[w.Action].Opens {
				line := lines[to.Category]
				if to.Argument != o.Argument || to.Value != o.Value || line == "" {
					continue
				}
				if key := [2]string{w.Card, to.Category}; seen[key] {
					w.Words = ""
				} else {
					seen[key], w.Words = true, line
				}
				break
			}
			if w.Words == "" {
				continue // the category's line is already on this Card
			}
		}
		out = append(out, w)
	}
	return out
}

// widensTogether is how cards, and the Cards ending ends, let each of their holders do more than all that holder has in force
// (mandate.WidensTogether). sure is false where that can't be told of one of them: a Card given to somebody who didn't hold it, or one with
// a term that isn't compared so.
//
// The Cards alone don't say what a tool does, so mandate tries each call that KIFF could ask about, on a tool that only looks too. asks says
// which of a tool's calls asked on the Cards there were, and would go by themselves (asksNow): where none did, that isn't more.
func widensTogether(cards, inForce []mandate.Mandate, byID map[string]mandate.Mandate, ending func(string) bool, asks func(action string, was, will []mandate.Mandate) askedNow, now time.Time) (out []cardWidening, sure bool) {
	issued := make([]mandate.Mandate, len(cards))
	var holders []string
	keep := func(m mandate.Mandate) {
		for _, h := range m.HolderList() {
			if !slices.Contains(holders, h) {
				holders = append(holders, h)
			}
		}
	}
	for i, c := range cards {
		var cur *mandate.Mandate
		if m, ok := byID[c.ID]; ok {
			cur = &m
			if slices.ContainsFunc(c.HolderList(), func(h string) bool { return !m.HeldBy(h) }) {
				return nil, false
			}
			keep(m) // whoever it's taken from has the rest of theirs
		}
		issued[i] = mandate.AsIssuedOver(c, cur)
		keep(c)
	}
	for _, m := range inForce {
		if m.RevokedAt == nil && ending(m.ID) {
			keep(m)
		}
	}
	place := func(m mandate.Mandate) string { return strings.ToLower(m.Domain + "\x00" + m.Environment) }
	for _, h := range holders {
		before, after := map[string][]mandate.Mandate{}, map[string][]mandate.Mandate{}
		for _, m := range inForce {
			if m.RevokedAt != nil || !m.HeldBy(h) {
				continue
			}
			before[place(m)] = append(before[place(m)], m)
			if !ending(m.ID) && !slices.ContainsFunc(issued, func(c mandate.Mandate) bool { return c.ID == m.ID }) {
				after[place(m)] = append(after[place(m)], m)
			}
		}
		for _, c := range issued {
			if c.HeldBy(h) {
				after[place(c)] = append(after[place(c)], c)
			}
		}
		for _, at := range slices.Sorted(maps.Keys(after)) {
			was, will := before[at], after[at]
			for _, side := range [][]mandate.Mandate{was, will} { // one change always reads the same
				slices.SortFunc(side, func(a, b mandate.Mandate) int { return cmp.Compare(a.ID, b.ID) })
			}
			if reflect.DeepEqual(was, will) {
				continue // nothing of it is written
			}
			// Its first Cards there: what each opens is said of each.
			ws, ok := mandate.WidensTogether(h, was, will, now)
			if !ok {
				return nil, false
			}
			for _, w := range ws {
				x := cardWidening{Widening: w.Widening, inForce: w.Was, next: w.Now, alone: slices.Clone(w.Alone), bounds: w.Bounds}
				if w.Kind == mandate.GoesAlone {
					switch asks(w.Alone[0], was, will) {
					case askedNone, askedPast:
						continue
					case askedSome:
						x.Format = words.AloneSome
					case askedUnsaid:
						x.Format = words.AlonePlain
					}
					x.Words = mandate.English(x.Format, x.Args)
				} else {
					// One whose calls go on asking gains nothing past a figure, and one whose each call asked is said as that. Where KIFF
					// can't say, the line is the figure's alone.
					x.alone = slices.DeleteFunc(x.alone, func(tool string) bool { return asks(tool, was, will) != askedPast })
				}
				if x.Card = w.Now.ID; w.Was != nil && w.Kind != mandate.GoesAlone {
					x.Card = w.Was.ID
				}
				if !slices.ContainsFunc(out, func(y cardWidening) bool { return y.Kind == x.Kind && y.Words == x.Words }) {
					out = append(out, x)
				}
			}
		}
	}
	// What would go by itself is what a person has to read first.
	first := func(w cardWidening) int {
		switch {
		case w.Kind == mandate.GoesAlone:
			return 0
		case len(w.alone) > 0:
			return 1
		}
		return 2
	}
	slices.SortStableFunc(out, func(a, b cardWidening) int { return cmp.Compare(first(a), first(b)) })
	return out, true
}

// askedNow is which of a tool's calls asked on the Cards that one holder has, and would go by themselves on those they'd have.
type askedNow int

const (
	askedNone   askedNow = iota // none: each goes on asking
	askedPast                   // none before a limit: those that go now went, up to the figure past which they asked
	askedSome                   // some, and the others went
	askedEach                   // each
	askedUnsaid                 // KIFF keeps no class of the tool, or can't read it, so it can't say
)

// asksNow reads askedNow by the class KIFF keeps of the tool, and never by the one a draft would have it connected as. Every call is told by
// its own gate, as the Card's lines tell it: of a tool of which only some calls let somebody in, those ask and the others go.
func (h *MandatesHandler) asksNow(r *http.Request, tenantID string) func(action string, was, will []mandate.Mandate) askedNow {
	return func(action string, was, will []mandate.Mandate) askedNow {
		tc, ok := h.titles.(GatewayToolClasses)
		if !ok {
			return askedUnsaid
		}
		classes, err := readOnce(r.Context(), "classes of "+tenantID, func() (map[string]tooloutcome.ToolClass, error) { return tc.ToolClasses(r.Context(), tenantID) })
		class, kept := toolClassOf(classes, action)
		if err != nil || !kept {
			return askedUnsaid
		}
		before, after := h.gatesOf(action, class, was), h.gatesOf(action, class, will)
		asked, went := 0, 0
		for part, now := range after {
			switch {
			case before[part] == gateUnknown || now == gateUnknown:
				return askedUnsaid
			case now != gateOpen: // it asks, or is refused
			case before[part] == gateAsks:
				asked++
			case before[part] == gateOpen:
				went++
			}
		}
		switch {
		case asked > 0 && went > 0:
			return askedSome
		case asked > 0:
			return askedEach
		case went > 0:
			return askedPast
		}
		return askedNone
	}
}

// gatesOf is what KIFF does with action's calls on cards, all that one holder has: with those that let somebody in, and with all others.
// Each asks where some Card has it ask, and goes (gateOpen) where every one lets it.
func (h *MandatesHandler) gatesOf(action string, class tooloutcome.ToolClass, cards []mandate.Mandate) (parts [2]string) {
	merge := func(part int, gate string) {
		if slices.Contains([]string{gateNone, gateLimits}, gate) {
			gate = gateOpen
		}
		for _, worst := range []string{gateUnknown, gateClosed, gateAsks, gateOpen} {
			if gate == worst || parts[part] == worst {
				parts[part] = worst
				return
			}
		}
	}
	for _, m := range cards {
		for _, g := range m.Grants {
			if !strings.EqualFold(g.Action, action) {
				continue
			}
			v := gateOfBeside(m, g, class, cards, h.now())
			switch {
			case v.why != gateWhyAccess: // every call alike
				merge(0, v.gate)
				merge(1, v.gate)
			case v.otherwise == "": // every call lets somebody in
				merge(0, v.gate)
			default:
				merge(0, v.gate)
				merge(1, v.otherwise)
			}
		}
	}
	return parts
}

func (h *MandatesHandler) widensInForceOf(ctx context.Context, tenantID string, cards []mandate.Mandate, asks func(string, []mandate.Mandate, []mandate.Mandate) askedNow) ([]cardWidening, error) {
	inForce, err := h.accountCards(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	byID := make(map[string]mandate.Mandate, len(inForce))
	for _, m := range inForce {
		if m.RevokedAt == nil {
			byID[m.ID] = m
		}
	}
	if out, sure := widensTogether(cards, inForce, byID, func(id string) bool { return endingIn(ctx, id) }, asks, h.now()); sure {
		return out, nil
	}
	// Card against Card, where all of them together can't be held against each other: any difference is a widening.
	// Who holds a Card in force already: a new Card for one of them adds
	// authority beside it, whatever its own terms.
	holds := map[string]bool{}
	for _, m := range byID {
		for _, h := range m.HolderList() {
			holds[h] = true
		}
	}
	var out []cardWidening
	// A Card the draft ends (withEnding) takes its limits with it: where another
	// still lets the same tool be called, that widens it as the same Card with
	// no limit would.
	for _, m := range inForce {
		if m.RevokedAt != nil || !endingIn(ctx, m.ID) {
			continue
		}
		stays := func(o mandate.Mandate) bool {
			return o.ID != m.ID && mandate.SameReader(m, o) && slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool {
				return slices.ContainsFunc(o.Grants, func(x mandate.Grant) bool { return strings.EqualFold(x.Action, g.Action) })
			})
		}
		if !slices.ContainsFunc(cards, stays) && !slices.ContainsFunc(inForce, func(o mandate.Mandate) bool {
			return o.RevokedAt == nil && !endingIn(ctx, o.ID) && stays(o)
		}) {
			continue
		}
		open := m
		open.Aggregates, open.Grants = nil, slices.Clone(m.Grants)
		for i := range open.Grants {
			open.Grants[i].PerAction = nil
		}
		for _, w := range mandate.Widens(&m, open) {
			out = append(out, cardWidening{Card: m.ID, Widening: w, inForce: &m, next: &open})
		}
	}
	for _, c := range cards {
		cur, ok := byID[c.ID]
		if !ok {
			// K4: each category a new Card opens is its own line, so a
			// Card's first openings are signed behind the fingerprint too.
			for _, w := range mandate.OpensOnNew(c) {
				out = append(out, cardWidening{Card: c.ID, Widening: w})
			}
			for _, h := range c.HolderList() {
				if holds[h] {
					out = append(out, cardWidening{Card: c.ID, Widening: mandate.Widening{Kind: "new_card",
						Words: "Adds a Card beside the ones its holder already has"}})
					break
				}
			}
			continue
		}
		next := mandate.AsIssuedOver(c, &cur)
		for _, w := range mandate.Widens(&cur, next) {
			out = append(out, cardWidening{Card: c.ID, Widening: w, inForce: &cur, next: &next})
		}
	}
	return out, nil
}

// criticallySigned reports whether the phone's approval key signed the
// request, behind its fingerprint or face (or a passkey's assertion, or one
// signature over two requests): the one signature a widening takes. A
// phone's session from before approval modes holds no approval key and
// approves with its device key, as it always has (auth.HeldToApprovalKey),
// so its device key's signature, outside any window, is its approval. A tap
// inside a window, the device key of a session that has an approval key, and
// a request no device signed at all (a session or key with no device) are
// not.
func criticallySigned(r *http.Request) bool {
	with, signed := auth.SignedWithFrom(r.Context())
	if !signed {
		return false
	}
	if with.Critical() {
		return true
	}
	id, err := auth.IdentityFrom(r.Context())
	return err == nil && with.Key == auth.KeyDevice && with.Window == "" && len(id.DeviceKey) > 0 && !id.HeldToApprovalKey()
}

// widensInPlace refuses, with critical_key_required, a change made to a
// Card in place (who holds it, a move, extra room) that widens it, unless
// the phone's approval key signed it. holders, when not nil, are who holds
// the Card after the change, read as a reissue of the Card (mandate.Widens:
// a holder it didn't have before widens). room is extra room on a limit,
// which always widens.
//
// It answers whether the change may go on and, for a holders change the
// approval key didn't sign, the holders it read: the caller passes them to
// the store as the expected list, so the store, under the Card's lock,
// refuses the write if they changed after this check (a holder removed
// between the check and the write can't come back unsigned). A Card not in
// force (revoked, past its end, or not yet valid, as the store reads it) is
// refused here with the store's own answer, 409: passed on, a signed renewal
// between the check and the write would let the change go on unsigned. A
// Card that isn't found reads as no holders, which no Card has.
func (h *MandatesHandler) widensInPlace(w http.ResponseWriter, r *http.Request, tenantID, cardID string, holders []string, room bool) ([]string, bool) {
	if criticallySigned(r) {
		return nil, true
	}
	cards, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the Card in force could not be read"})
		return nil, false
	}
	var card *mandate.Mandate
	for i := range cards {
		if cards[i].ID == cardID {
			card = &cards[i]
		}
	}
	if card == nil {
		if room {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such Card"})
			return nil, false
		}
		return []string{}, true
	}
	read := card.HolderList()
	if !card.Active(h.now()) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this card is revoked or outside its validity window; issue a new card instead"})
		return nil, false
	}
	var ws []cardWidening
	if room {
		ws = append(ws, cardWidening{Card: cardID, Widening: mandate.Widening{Kind: "aggregate", Words: "Gives a limit extra room"}})
	}
	if len(holders) > 0 {
		next := *card
		next.Holders = append([]string(nil), holders...)
		next.Subject = holders[0]
		more, err := h.widensInForce(r, tenantID, []mandate.Mandate{next})
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the Card in force could not be read"})
			return nil, false
		}
		ws = append(ws, more...)
	}
	if len(ws) > 0 {
		criticalKeyRequired(w, ws)
		return nil, false
	}
	return read, true
}

// windowSigned reports whether the request was signed with the device key
// inside an approval window: a routine signature, which a widening refuses.
func windowSigned(r *http.Request) bool {
	with, signed := auth.SignedWithFrom(r.Context())
	return signed && with.Window != ""
}

// windowAgent is the taf whose step opened the approval window a
// window-signed request was signed in ("" for a window opened for none).
func windowAgent(r *http.Request) string {
	with, _ := auth.SignedWithFrom(r.Context())
	return with.WindowAgent
}

// outsideWindow reports whether a window opened for agent may not confirm
// or issue cards (kiff/tafs#494): a tap inside a window speaks for the taf
// whose step opened it, so every holder of each Card, and of the Card in
// force it reissues, must be that taf. A window opened for no taf confirms
// and issues no Card.
func (h *MandatesHandler) outsideWindow(ctx context.Context, tenantID, agent string, cards []mandate.Mandate) (bool, error) {
	if agent == "" {
		return true, nil
	}
	inForce, err := h.store.List(ctx, tenantID)
	if err != nil {
		return false, err
	}
	current := make(map[string]mandate.Mandate, len(inForce))
	for _, m := range inForce {
		if m.RevokedAt == nil {
			current[m.ID] = m
		}
	}
	onlyAgent := func(holders []string) bool {
		if len(holders) == 0 {
			return false
		}
		for _, h := range holders {
			if h != agent {
				return false
			}
		}
		return true
	}
	for _, c := range cards {
		if !onlyAgent(c.HolderList()) {
			return true, nil
		}
		if cur, ok := current[c.ID]; ok && !onlyAgent(cur.HolderList()) {
			return true, nil
		}
	}
	return false, nil
}

// windowScope answers a window-signed Card change for a taf other than the
// one whose step opened the window: nothing changes. Its error is
// critical_key_required, which every shipped app already answers by signing
// again with the approval key behind the fingerprint; reason window_scope
// tells it apart from a widening.
func windowScope(w http.ResponseWriter, agent string) {
	detail := "this approval window was opened for " + agent + ": sign Cards for another taf with the phone's approval key, behind its fingerprint or face, or open a window from that taf's step"
	if agent == "" {
		detail = "this approval window was opened for no taf: sign a Card with the phone's approval key, behind its fingerprint or face, or open a window from the taf's step"
	}
	writeJSON(w, http.StatusForbidden, map[string]any{"error": "critical_key_required", "reason": "window_scope", "detail": detail})
}

// criticalKeyRequired answers a change that widens a Card in force and that
// the approval key didn't sign (a window's tap, the device key alone, or no
// device at all): nothing changes, and the words say each way it widens, so
// the app can say why it asks for the fingerprint.
func criticalKeyRequired(w http.ResponseWriter, ws []cardWidening) {
	writeJSON(w, http.StatusForbidden, map[string]any{"error": "critical_key_required",
		"detail": "this widens a Card in force: sign it with the phone's approval key, behind its fingerprint or face",
		"widens": ws})
}
