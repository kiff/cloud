package mandate

import (
	"cmp"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
)

// A change is judged by what its holder may do, and never by which Card says it. Every Card that covers a call binds it (Evaluate), so
// one that moves a limit to another Card, or writes one more Card with a limit of its own, gives nothing. Held Card against Card, such a
// change read as three and seven widenings of a person who had asked for less.

// TogetherWidening is one way a change lets a holder's calls do more, with the Card it was bound by and the one it stands on now, where
// there is one.
type TogetherWidening struct {
	Widening
	Was, Now *Mandate
	// Alone are the tools that this lets go by themselves where they asked: each of its calls (Kind GoesAlone), or one past the figure
	// it's about. Bounds are all the Cards that bind them then: their figures are how far they go, and none where they differ.
	Alone  []string
	Bounds []*Mandate
}

// GoesAlone is the kind of a widening that lets a tool's calls go by themselves where each asked its owner.
const GoesAlone = "goes_alone"

// KIFF's own stop on a taf that loops, where a change moves it: in words, and never with KIFF's figure.
const (
	CeilingGone  = "Removes KIFF's own stop on a taf that loops"
	CeilingAsks  = "If it ever runs far more than usual in a day, KIFF asks you first."
	CeilingOwn   = "Puts a limit of your own in place of KIFF's own stop"
	CeilingStays = "Your limit goes, and KIFF's own stop on a taf that loops stands in its place"
)

// What a rule for buying had counted begins at nought: all its limits, since what was bought is counted by its Card and it's on another, or
// those of a day alone, whose day is another place's.
const (
	BuyingAgain    = "Starts the counts of %s's purchases again"
	BuyingDayAgain = "Starts the counts of %s's purchases of the day again"
)

// boughtAgain says which of them is so of w, on was, once it's n, on is; "" where neither.
func boughtAgain(was, is *Mandate, w, n *PurchaseRule) string {
	if w.Mode == PurchaseAsksAbove && n.Mode == PurchaseAskEachTime {
		return "" // it only asked past them, and each asks now
	}
	day := w.PerDay > 0 && n.PerDay > 0 || w.PerDayCount > 0 && n.PerDayCount > 0
	switch {
	case was.ID != is.ID && (day || w.PerWeek > 0 && n.PerWeek > 0 || w.PerMonth > 0 && n.PerMonth > 0 || w.PerHour > 0 && n.PerHour > 0 ||
		len(w.Totals()) > 0 && len(n.Totals()) > 0 || w.PerHour+w.PerDayCount > 0 && n.PerHour+n.PerDayCount > 0):
		return BuyingAgain
	case day && !strings.EqualFold(cmp.Or(was.Location, "UTC"), cmp.Or(is.Location, "UTC")):
		return BuyingDayAgain
	}
	return ""
}

// WidensTogether says how after, all the Cards that one holder would have, lets its calls do more than before, all that it has. It holds
// each thing that bound a tool before against what binds the tool after: a figure is kept by one that counts the same, as tight, over
// every tool it counted; what refused by one that refuses; what asked by one that asks or refuses, or by an ask at each call; and what
// ran by itself is worked out by KIFF's own decision on both. sure is false where that can't be told: a Card with a term this doesn't
// know, or one it leaves to Widens, Card by Card, which calls any difference a widening.
//
// KIFF's own stop on a taf that loops is kept wherever one stands over a tool after as before, on whichever Card.
func WidensTogether(holder string, before, after []Mandate, now time.Time) (out []TogetherWidening, sure bool) {
	if len(before) == 0 || len(after) == 0 || !comparable(slices.Concat(before, after)) {
		return nil, false
	}
	b, a := together{holder, before, now}, together{holder, after, now}
	for _, action := range slices.Concat(b.actions(), a.actions()) {
		_, was := b.buys(action)
		if _, is := a.buys(action); !was || !is {
			return nil, false
		}
	}
	var said []int // which of out was said last, once for two limits that read the same
	add := func(w Widening, was, is *Mandate) {
		i := slices.IndexFunc(out, func(x TogetherWidening) bool { return x.Kind == w.Kind && x.Words == w.Words })
		if i < 0 {
			i, out = len(out), append(out, TogetherWidening{Widening: w, Was: was, Now: is})
		}
		said = append(said, i)
	}
	// past marks what was said of one figure, where a call of one of tools past it asked, and goes by itself now.
	past := func(q Quantity, figure int64, tools ...string) {
		for _, i := range said {
			if len(out[i].Alone) > 0 {
				continue
			}
			for _, x := range tools {
				if !a.goesPast(b, x, q, figure) {
					continue
				}
				if out[i].Alone = append(out[i].Alone, x); len(out[i].Alone) == 1 {
					out[i].Bounds = a.covering(x)
				} else if !slices.Equal(out[i].Bounds, a.covering(x)) {
					out[i].Bounds = nil
				}
			}
		}
	}
	say := func(action, kind string, was, is *Mandate, format string, args ...any) {
		add(Widening{Kind: kind, Words: English(format, args), Format: format, Args: args, Action: action}, was, is)
	}
	for _, action := range a.actions() {
		if a.stopped(action) {
			continue // nothing of it runs, or asks
		}
		// One whose every call was refused is one that nobody could call.
		had := len(b.covering(action)) > 0 && !b.stopped(action)
		on := a.covering(action)[0]
		if !had {
			say(action, "action", nil, on, "Adds the action %s", action)
		}
		wasRule, _ := b.buys(action)
		isRule, _ := a.buys(action)
		if len(wasRule) > 0 && had || !had {
			for _, p := range purchaseWidenings(wasRule, isRule) {
				var was *Mandate
				if had {
					was = b.covering(action)[0]
				}
				say(action, "purchase", was, on, p.format, p.args...)
			}
			if had {
				was, is := b.buyer(action), a.buyer(action)
				if f := boughtAgain(was, is, wasRule[0].Purchase, isRule[0].Purchase); f != "" {
					say(action, "purchase", was, is, f, action)
				}
			}
		}
		// What fills in a shop's pages goes under the purchase's yes, where it asked: said of it, and not only of the purchase.
		alone := had && (a.runsWhereAsked(b, action) || a.fillsToBuy(action) && !b.fillsToBuy(action) && b.asksOf(action, ClassIrreversible))
		for _, o := range a.opens(action) {
			// What was open stays what it was, however two Cards spell it: that a payment runs within the Card's bounds, and in
			// which currency, opens nothing. Where one goes by itself now that asked, it's said as that (alone).
			plain := o
			plain.Within, plain.Total = false, ""
			if had && b.opened(action, plain) {
				continue
			}
			add(actionOpening{action, o}.widening(), nil, on)
		}
		if !had {
			continue
		}
		if b.kindIsAboveIn(a, action) {
			say(action, "kind", b.covering(action)[0], on, "Lowers the kind of %s, so it may ask you less", action)
		}
		if alone {
			f := "Lets %s go by itself, where each call asked you first"
			out = append(out, TogetherWidening{Widening: Widening{Kind: GoesAlone, Words: English(f, []any{action}), Format: f, Args: []any{action}, Action: action},
				Was: b.covering(action)[0], Now: on, Alone: []string{action}, Bounds: a.covering(action)})
		}
		// A Card that refuses past its limits refuses what KIFF asks about too, unless one beside it comes home: that's a question, on a
		// tool that KIFF asks about at all.
		if !b.anyHome(action) && a.anyHome(action) && a.askedAbout(action) {
			say("", "on_exceed", b.covering(action)[0], on, "Holds work outside the Card for you instead of refusing it")
		}
	}
	for i := range before {
		m := &before[i]
		for _, g := range m.Grants {
			if len(a.covering(g.Action)) == 0 {
				continue // it's no longer the holder's to call
			}
			if g.Resources != nil {
				switch extra, any := a.beyond(g.Action, *g.Resources, m); {
				case any:
					say(g.Action, "resources", m, a.covering(g.Action)[0], "Lets %s act on any resource", g.Action)
				case len(extra) > 0:
					say(g.Action, "resources", m, a.covering(g.Action)[0], "Lets %s act on %s too", g.Action, strings.Join(extra, ", "))
				}
			}
			for _, p := range g.PerAction {
				said = nil
				a.heldEach(m, g.Action, p, say)
				past(p.Quantity, p.Max, g.Action)
			}
		}
		for _, t := range m.Aggregates {
			said = nil
			a.held(b, m, t, add)
			if !t.Guard() {
				past(t.Quantity, t.Limit, a.countedStill(m, t)...)
			}
		}
	}
	return out, true
}

// comparable says whether every Card is made of terms that WidensTogether holds against each other, all in one domain. One with a start
// or an end stops binding on a day of its own; states and extra room each have rules of their own. A purchase has too, and it's held
// against the purchase that was (buys), where one rule alone says how a tool buys.
func comparable(ms []Mandate) bool {
	for _, m := range ms {
		if !strings.EqualFold(m.Domain, ms[0].Domain) || !strings.EqualFold(m.Environment, ms[0].Environment) || !m.ValidFrom.IsZero() || !m.ValidUntil.IsZero() || m.RevokedAt != nil {
			return false
		}
		rest := *otherTerms(m)
		rest.Grants = nil // the next steps alone, each compared below
		if !reflect.DeepEqual(rest, Mandate{}) {
			return false
		}
		for _, g := range m.Grants {
			if len(g.EntityStates) > 0 || len(g.NextSteps) > 0 || !buysAlone(ms, g.Action) {
				return false
			}
			known := Grant{Action: g.Action, PerAction: g.PerAction, Resources: g.Resources, Opens: g.Opens, Kind: g.Kind, KindFrom: g.KindFrom, Purchase: g.Purchase}
			known.EntityStates, known.NextSteps = g.EntityStates, g.NextSteps
			if !reflect.DeepEqual(g, known) {
				return false
			}
		}
		for _, t := range m.Aggregates {
			if len(t.ExtraRoom) > 0 || !reflect.DeepEqual(t, Aggregate{Quantity: t.Quantity, Limit: t.Limit, Window: t.Window, Measure: t.Measure, ExtraRoom: t.ExtraRoom, Origin: t.Origin}) || windowLooseness(t.Window) > 5 {
				return false
			}
		}
	}
	return true
}

// buysAlone says whether nothing but purchase rules binds action on ms, or none does: a figure, a kind or a count of its own beside one, or
// a tool that bought by a count and buys by a rule, isn't held together.
func buysAlone(ms []Mandate, action string) bool {
	buys, other := false, false
	for _, m := range ms {
		for _, g := range m.Grants {
			if !strings.EqualFold(g.Action, action) {
				continue
			}
			if buys = buys || g.Purchase != nil; g.Purchase == nil || len(g.PerAction) > 0 || g.Resources != nil || strings.TrimSpace(g.Kind) != "" ||
				slices.ContainsFunc(m.Aggregates, func(a Aggregate) bool { return !a.Guard() && a.Quantity.countsAction(action) }) {
				other = true
			}
		}
	}
	return !buys || !other
}

// buys is the rule by which action buys on t's Cards, as KIFF finds it (BuyingGrant), and one where two say so.
func (t together) buys(action string) (rules []Grant, one bool) {
	for _, m := range t.cards {
		for _, g := range m.Grants {
			if g.Purchase != nil && strings.EqualFold(g.Action, action) {
				rules = append(rules, g)
			}
		}
	}
	return rules, len(rules) < 2
}

// buyer is the Card of t whose rule action buys by, or nil.
func (t together) buyer(action string) *Mandate {
	for i, m := range t.cards {
		if slices.ContainsFunc(m.Grants, func(g Grant) bool { return g.Purchase != nil && strings.EqualFold(g.Action, action) }) {
			return &t.cards[i]
		}
	}
	return nil
}

// fillsToBuy says whether action goes under a purchase's yes: every Card of t that covers it holds it so (ToBuy).
func (t together) fillsToBuy(action string) bool {
	return t.each(func(m Mandate) bool { return m.FillsToBuy(action) }, action)
}

// together is all the Cards one holder has, as a call is decided against them.
type together struct {
	holder string
	cards  []Mandate
	now    time.Time
}

func (t together) actions() (out []string) {
	for _, m := range t.cards {
		for _, g := range m.Grants {
			if !slices.ContainsFunc(out, func(a string) bool { return strings.EqualFold(a, g.Action) }) {
				out = append(out, g.Action)
			}
		}
	}
	slices.Sort(out)
	return out
}

// covering are the Cards that grant action: each binds its calls.
func (t together) covering(action string) (out []*Mandate) {
	for i := range t.cards {
		if t.cards[i].Covers(action, "") {
			out = append(out, &t.cards[i])
		}
	}
	return out
}

// openingCovered says whether p opens all that o does, on one action, as newOpenings reads it.
func openingCovered(p, o Opening) bool {
	return p.Class == o.Class && (p.Within || !o.Within) && (o.Total == "" || p.Total == o.Total) &&
		(p.Argument == "" && !contract.NarrowOpening(o.Argument) || p.Argument == o.Argument && p.Value == o.Value)
}

// opened says whether every Card that covers action opens o: one that doesn't keeps it closed.
func (t together) opened(action string, o Opening) bool {
	cards := t.covering(action)
	return len(cards) > 0 && !slices.ContainsFunc(cards, func(m *Mandate) bool {
		return !slices.ContainsFunc(m.Grants, func(g Grant) bool {
			return strings.EqualFold(g.Action, action) && slices.ContainsFunc(g.Opens, func(p Opening) bool { return openingCovered(p, o) })
		})
	})
}

// opens are the openings of action that every Card covering it opens. A money opening that some Card opens without the words that it runs
// within its bounds is one that asks each payment.
func (t together) opens(action string) (out []Opening) {
	for _, m := range t.covering(action) {
		for _, g := range m.Grants {
			if !strings.EqualFold(g.Action, action) {
				continue
			}
			for _, o := range g.Opens {
				if !t.opened(action, o) {
					if o.Within, o.Total = false, ""; !t.opened(action, o) {
						continue
					}
				}
				if !slices.ContainsFunc(out, func(x Opening) bool { return openingCovered(x, o) }) {
					out = append(out, o)
				}
			}
		}
	}
	return out
}

func (t together) anyHome(action string) bool {
	return slices.ContainsFunc(t.covering(action), func(m *Mandate) bool { return m.ComesHome() })
}

// asksEach says whether each call of action waits for its owner whatever else is true of it: a Card that asks counts 0 of them, or one
// that refuses does, which stops them all.
func (t together) asksEach(action string) bool {
	return slices.ContainsFunc(t.covering(action), func(m *Mandate) bool { return m.HoldsCallsOf(action) })
}

// stopped says whether every call of action is refused: a Card that refuses counts 0 of them.
func (t together) stopped(action string) bool {
	return slices.ContainsFunc(t.covering(action), func(m *Mandate) bool { return m.HoldsCallsOf(action) && !m.ComesHome() })
}

// kindIsAboveIn says whether after's Cards sign a lower kind for action than t's do: the strictest over every Card is what decides, and
// a Card that signs none reads KIFF's class, which may be stricter than any.
func (t together) kindIsAboveIn(after together, action string) bool {
	strictest := func(t together) (kind string, none bool) {
		for _, m := range t.covering(action) {
			k := m.kindFor(action, "")
			none = none || k == ""
			if k != "" && (kind == "" || ClassRank(k) > ClassRank(kind)) {
				kind = k
			}
		}
		return kind, none
	}
	was, wasNone := strictest(t)
	is, isNone := strictest(after)
	switch {
	case wasNone && isNone:
		// KIFF's class is among them on both, and a kind beside it only makes the call stricter.
		return was != "" && kindLowered(was, is)
	case wasNone != isNone:
		return true
	}
	return kindLowered(was, is)
}

// askedAbout says whether KIFF may ask about a call of action by itself: one of a class t's Cards open, or one a person said the kind of.
func (t together) askedAbout(action string) bool {
	return len(t.opens(action)) > 0 || t.each(func(m Mandate) bool { return m.kindFor(action, "") != "" }, action)
}

// runsWhereAsked says whether some call of action would go by itself on t's Cards that was's would have asked about, by KIFF's own
// decision on both: one of a class they open, for each value they open it for, and each amount and currency that either side counts. One
// that was closed on was's is a tool opened, and said as that.
func (t together) runsWhereAsked(was together, action string) bool {
	if t.asksEach(action) {
		return false
	}
	open := func(t together, req Request) bool {
		return !GatedClass(req.Class) || t.each(func(m Mandate) bool { return Opened(m, req) }, action)
	}
	asks := func(t together, req Request) bool {
		return t.asksEach(action) || StoppedOnly(t.cards, CardsAnswer(t.cards, req, t.now), t.now).OwnerAsk != ""
	}
	return slices.ContainsFunc(asked(t.holder, slices.Concat(t.cards, was.cards), action, t.now), func(req Request) bool {
		return open(t, req) && open(was, req) && !asks(t, req) && asks(was, req)
	})
}

// asksOf says whether some call of action, of class, asks its owner on t's Cards.
func (t together) asksOf(action, class string) bool {
	return t.asksEach(action) || slices.ContainsFunc(asked(t.holder, t.cards, action, t.now), func(req Request) bool {
		return req.Class == class && StoppedOnly(t.cards, CardsAnswer(t.cards, req, t.now), t.now).OwnerAsk != ""
	})
}

// answer is what KIFF decides of one call on t's Cards: it goes by itself, it asks its owner, or neither. used is what each total of q
// has counted by then, and every other counted nothing.
func (t together) answer(req Request, q Quantity, used int64) (goes, asks bool) {
	req = StoppedOnly(t.cards, CardsAnswer(t.cards, req, t.now), t.now)
	usage := UsageFunc(func(_ string, x Quantity, _ time.Time) (int64, error) {
		if x.Kind == q.Kind && strings.EqualFold(x.Parameter, q.Parameter) {
			return used, nil
		}
		return 0, nil
	})
	cards := t.covering(req.Action)
	if len(cards) == 0 || req.OwnerAsk != "" && !t.anyHome(req.Action) {
		return false, false
	}
	asks = req.OwnerAsk != ""
	for _, m := range cards {
		d, err := Evaluate([]Mandate{*m}, req, usage, t.now)
		switch {
		case err == nil && d.Outcome == OutcomeWithinLimit:
		case err == nil && m.ComesHome() && (d.Outcome == OutcomeLimitReached || d.Outcome == OutcomePerActionExceeded):
			asks = true
		default:
			return false, false
		}
	}
	return !asks, asks
}

// tries are the calls of action that carry amount of q's, on t's Cards and was's.
func (t together) tries(was together, action string, q Quantity, amount int64) (out []Request) {
	in := map[string]string{} // what each is made on: something its Cards list, or any item where a total is for each
	for _, m := range slices.Concat(was.cards, t.cards) {
		for _, g := range m.Grants {
			if g.Resources != nil && strings.EqualFold(g.Action, action) && len(g.Resources.Values) > 0 && in[strings.ToLower(g.Resources.Parameter)] == "" {
				in[strings.ToLower(g.Resources.Parameter)] = g.Resources.Values[0]
			}
		}
	}
	for _, m := range slices.Concat(was.cards, t.cards) {
		for _, a := range m.Aggregates {
			if per := strings.ToLower(a.Quantity.Per); per != "" && in[per] == "" {
				in[per] = "one"
			}
		}
	}
	for _, req := range asked(t.holder, slices.Concat(t.cards, was.cards), action, t.now) {
		req.Resources = in
		if q.Kind == KindSum {
			req.Parameters = map[string]int64{q.Parameter: amount}
			if req.Class == ClassMoney {
				req.AmountArg = q.Parameter
			}
		}
		out = append(out, req)
	}
	return out
}

// try is what one call carries, and what was counted before it.
type try struct{ amount, used int64 }

// at is one call that reaches figure of q's, and one that passes it by one.
func at(q Quantity, figure int64) []try {
	if q.Kind == KindSum {
		return []try{{figure, 0}, {figure + 1, 0}}
	}
	return []try{{1, figure - 1}, {1, figure}}
}

// goesPast says whether a call of action one past figure asked its owner on was's Cards, and goes by itself on t's.
func (t together) goesPast(was together, action string, q Quantity, figure int64) bool {
	past := at(q, figure)[1]
	return slices.ContainsFunc(t.tries(was, action, q, past.amount), func(req Request) bool {
		goes, _ := t.answer(req, q, past.used)
		if !goes {
			return false
		}
		_, asked := was.answer(req, q, past.used)
		return asked
	})
}

// countedStill are the tools that a, on was, counted and the holder may still call.
func (t together) countedStill(was *Mandate, a Aggregate) (over []string) {
	for _, g := range was.Grants {
		if a.Quantity.countsAction(g.Action) && len(t.covering(g.Action)) > 0 && !slices.ContainsFunc(over, func(x string) bool { return strings.EqualFold(x, g.Action) }) {
			over = append(over, g.Action)
		}
	}
	return over
}

func (t together) each(is func(Mandate) bool, action string) bool {
	cards := t.covering(action)
	return len(cards) > 0 && !slices.ContainsFunc(cards, func(m *Mandate) bool { return !is(*m) })
}

// asked are the calls of action that KIFF asks about by itself unless its Cards answer: a change that can't be undone, a payment, one that
// can reach anybody, and one whose kind alone a person gave.
func asked(holder string, ms []Mandate, action string, now time.Time) (out []Request) {
	args := []map[string]string{nil}
	params, units, by := []string{""}, []string{"EUR"}, []string{""}
	keep := func(to *[]string, v string) {
		if v != "" && !slices.Contains(*to, v) {
			*to = append(*to, v)
		}
	}
	whole, kinded, domainID := false, false, ""
	for _, m := range ms {
		domainID = cmp.Or(domainID, m.DomainID)
		for _, g := range m.Grants {
			if !strings.EqualFold(g.Action, action) {
				continue
			}
			kinded = kinded || strings.TrimSpace(g.Kind) != ""
			for _, o := range g.Opens {
				keep(&units, strings.ToUpper(o.Total))
				if o.Argument != "" {
					args = append(args, map[string]string{o.Argument: o.Value})
				}
				whole = whole || o.Argument == ""
			}
			for _, p := range g.PerAction {
				keep(&params, p.Quantity.Parameter)
			}
			if g.Resources != nil {
				keep(&by, g.Resources.Parameter)
			}
		}
		for _, a := range m.Aggregates {
			keep(&params, a.Quantity.Parameter)
		}
	}
	base := Request{K4: true, Subject: holder, Domain: ms[0].Domain, DomainID: domainID, Environment: ms[0].Environment, Action: action}
	reaching := func(req Request) {
		out = append(out, req)
		for _, b := range by {
			r := req
			r.ReachesUnbound, r.ReachesBy = true, b
			out = append(out, r)
		}
		r := req
		r.RecipientChecked, r.RecipientWroteAt = true, now
		out = append(out, r)
	}
	for _, arg := range args {
		gated := base
		gated.OwnerAsk, gated.OwnerAskUnlessCounted, gated.ClassArgs = contract.OwnerAskEachCall, true, arg
		gated.Class = ClassIrreversible
		reaching(gated)
		gated.Class = ClassMoney
		for _, p := range params {
			for _, u := range units {
				pays := gated
				pays.AmountArg, pays.AmountUnit = p, u
				if p != "" {
					pays.Parameters = map[string]int64{p: 1}
				}
				out = append(out, pays)
			}
		}
	}
	// A tool that some Card opens whole is of that class at each call; any other may be a look, or a plain change.
	if !whole {
		plain := base
		plain.Class = ClassWrite
		reaching(plain)
		if plain.ReachUnsaid = kinded; kinded { // a change by the kind a person signed alone
			out = append(out, plain)
		}
	}
	return out
}

// binds says whether what m does past a figure is as hard as what was did: a refusal is kept by a refusal alone.
func binds(was, m *Mandate) bool { return was.ComesHome() || !m.ComesHome() }

// beyond is what action may act on now that r didn't list: nothing where some Card holds it to that list, as hard; any where none lists
// what it may act on, and else what the narrowest of them adds.
func (t together) beyond(action string, r ResourceScope, was *Mandate) (extra []string, any bool) {
	any = true
	for _, m := range t.covering(action) {
		for _, g := range m.Grants {
			if !strings.EqualFold(g.Action, action) || g.Resources == nil || !strings.EqualFold(g.Resources.Parameter, r.Parameter) || !binds(was, m) {
				continue
			}
			var adds []string
			for _, v := range g.Resources.Values {
				if !slices.Contains(r.Values, v) {
					adds = append(adds, g.Resources.Parameter+" "+v)
				}
			}
			if any || len(adds) < len(extra) {
				extra, any = adds, false
			}
		}
	}
	return extra, any
}

// heldEach says it where a cap on each call of action, on was, is kept by none of t's Cards.
func (t together) heldEach(was *Mandate, action string, p PerActionLimit, say func(action, kind string, was, is *Mandate, format string, args ...any)) {
	if was.ComesHome() && t.asksEach(action) || t.stopped(action) {
		return
	}
	var next *Mandate
	max := int64(0)
	softer := false
	for _, m := range t.covering(action) {
		for _, g := range m.Grants {
			for _, q := range g.PerAction {
				if !strings.EqualFold(g.Action, action) || !q.Quantity.Same(p.Quantity) {
					continue
				}
				if q.Max <= p.Max && binds(was, m) {
					return
				}
				softer = softer || q.Max <= p.Max
				if next == nil || q.Max < max {
					next, max = m, q.Max
				}
			}
		}
	}
	q := p.Quantity.String()
	switch {
	case softer:
		say("", "on_exceed", was, next, "Holds work outside the Card for you instead of refusing it")
	case next != nil:
		say(action, "per_action", was, next, "Raises the limit on %s for each %s from %d to %d", q, action, p.Max, max)
	default:
		say(action, "per_action", was, t.covering(action)[0], "Removes the limit of %d on %s for each %s", p.Max, q, action)
	}
}

// countsMore says whether b, on m, counts a tool that isn't one of over: a total for each item then passes over a call that names no
// item, where it held it (Quantity.forCall).
func (t together) countsMore(b Aggregate, m *Mandate, over []string) bool {
	return slices.ContainsFunc(m.Grants, func(g Grant) bool {
		return b.Quantity.countsAction(g.Action) && !slices.ContainsFunc(over, func(x string) bool { return strings.EqualFold(x, g.Action) })
	})
}

// counted says whether b, on m, begins with all that a, on was, had counted. A total does, on whichever Card it lands (carried), but
// for one for each item, which is kept by its Card and by what it counts: on another it begins anew, and a day would be had twice.
// So would it in another place's day.
func (t together) counted(was, m *Mandate, b, a Aggregate, over []string) bool {
	if a.Window == WindowCalendarDay && !strings.EqualFold(cmp.Or(was.Location, "UTC"), cmp.Or(m.Location, "UTC")) {
		return false
	}
	if a.Quantity.Per == "" {
		return true
	}
	at := slices.IndexFunc(t.cards, func(c Mandate) bool { return c.ID == m.ID })
	if at < 0 {
		return false
	}
	return slices.ContainsFunc(t.cards[at].Aggregates, func(x Aggregate) bool {
		return x.Quantity.Key() == b.Quantity.Key() && measureOf(x) == measureOf(b) &&
			!slices.ContainsFunc(over, func(tool string) bool { return !t.cards[at].Covers(tool, "") || !x.Quantity.countsAction(tool) })
	})
}

// held says it where a total on was is kept by none of t's.
func (t together) held(before together, was *Mandate, a Aggregate, add func(Widening, *Mandate, *Mandate)) {
	over := t.countedStill(was, a)
	all := func(is func(string) bool) bool {
		return !slices.ContainsFunc(over, func(x string) bool { return !is(x) })
	}
	// A count of none says that each call asks, or that none runs: that's told tool by tool, by what KIFF decides.
	if len(over) == 0 || all(t.stopped) || slices.ContainsFunc(over, a.HoldsCallsOf) || was.ComesHome() && !a.Guard() && all(t.asksEach) {
		return
	}
	say := func(next *Aggregate, on *Mandate, format string, args ...any) {
		add(Widening{Kind: "aggregate", Words: English(format, args), Format: format, Args: args, Total: &a, Next: next}, was, cmp.Or(on, t.covering(over[0])[0]))
	}
	of := fmt.Sprint(a.Quantity)
	if a.Guard() {
		// KIFF's own stop is never told as a person's limit, and never with its figure.
		stands := func(x string, as func(m *Mandate, b Aggregate) bool) bool {
			return slices.ContainsFunc(t.covering(x), func(m *Mandate) bool {
				return slices.ContainsFunc(m.Aggregates, func(b Aggregate) bool {
					return b.Quantity.Kind == KindCount && b.Quantity.Per == "" && b.Quantity.countsAction(x) && b.Limit <= a.Limit && windowLooseness(b.Window) <= windowLooseness(a.Window) && as(m, b)
				})
			})
		}
		if !all(func(x string) bool { return stands(x, func(*Mandate, Aggregate) bool { return true }) }) {
			say(nil, nil, CeilingGone)
		} else if !all(func(x string) bool {
			return stands(x, func(m *Mandate, b Aggregate) bool { return !b.Guard() || binds(was, m) })
		}) {
			say(nil, nil, CeilingAsks)
		}
		return
	}
	var next *Aggregate
	var on *Mandate
	softer := false
	var again *Aggregate
	for i := range t.cards {
		m := &t.cards[i]
		if !all(func(x string) bool { return m.Covers(x, "") }) {
			continue
		}
		for j := range m.Aggregates {
			b := &m.Aggregates[j]
			if b.Guard() || !strings.EqualFold(b.Quantity.Parameter, a.Quantity.Parameter) || b.Quantity.Kind != a.Quantity.Kind || !strings.EqualFold(b.Quantity.Per, a.Quantity.Per) ||
				measureOf(*b) != measureOf(a) || !all(b.Quantity.countsAction) || a.Quantity.Per != "" && t.countsMore(*b, m, over) {
				continue
			}
			if b.Limit <= a.Limit && windowLooseness(b.Window) <= windowLooseness(a.Window) {
				switch {
				case !binds(was, m):
					softer = true
				case !before.counted(was, m, *b, a, over):
					again = b
				default:
					return
				}
				on = m
				continue
			}
			// The one to say it beside: on the same time first, then the tightest.
			if next == nil || (b.Window == a.Window) != (next.Window == a.Window) && b.Window == a.Window || (b.Window == a.Window) == (next.Window == a.Window) && b.Limit < next.Limit {
				next, on = b, cmp.Or(on, m)
			}
		}
	}
	switch {
	case again != nil:
		say(again, on, "Starts the count of the limit of %d on %s %s again", a.Limit, of, a.Window)
	case softer:
		f := "Holds work outside the Card for you instead of refusing it"
		add(Widening{Kind: "on_exceed", Words: f, Format: f}, was, on)
	case next == nil:
		say(nil, nil, "Removes the limit of %d on %s %s", a.Limit, of, a.Window)
	default:
		if next.Limit > a.Limit {
			say(next, on, "Raises the limit on %s %s from %d to %d", of, a.Window, a.Limit, next.Limit)
		}
		if windowLooseness(next.Window) > windowLooseness(a.Window) {
			say(next, on, "Makes the limit on %s reset %s instead of %s", of, next.Window, a.Window)
		}
	}
}
