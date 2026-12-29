package mandate

import (
	"fmt"
	"github.com/kiff/cloud/contract"
	"reflect"
	"slices"
	"strings"
	"time"
)

// A Card revision is routine only if every term is the same as or narrower
// than the Card in force; anything else widens it, and confirming it takes
// the owner's fingerprint every time (kiff/tafs#494). Widens says each way
// a revision widens, in words for the owner, so the app can say why it
// asks. It compares what the Card allows, never how it reads: a title, a
// location or how long a hold waits is not authority.

// Widening is one way a revision widens a Card.
type Widening struct {
	// Kind is the term that widens: action, entity_states, per_action,
	// resources, aggregate, valid_until, valid_from, holders, on_exceed,
	// scope.
	Kind string `json:"kind"`
	// Words say it for the owner, such as "Adds the action refund".
	Words string `json:"words"`
	// Action is the action the line is about, "" for a line about the whole
	// Card or one of its totals: the API says it by its tool's title. Opening
	// is, for an opening (Kind "opens"), how it opens it, so the API can word
	// a reviewed category's line in the reader's language.
	Action  string   `json:"-"`
	Opening *Opening `json:"-"`
	// Format and Args are Words before they're put together: the English
	// format, the key the API words it by in the reader's language, and its
	// arguments as they are (numbers, dates as time.Time, windows as Window).
	Format string `json:"-"`
	Args   []any  `json:"-"`
	// Total and Next are, for a total's line (Kind "aggregate"), the Card
	// in force's total it's about and, when it's kept, the next Card's, so
	// the API can say both as the Card's own lines say them (cardwords): an
	// amount in its unit, a count as calls, a per-item total for each item.
	Total *Aggregate `json:"-"`
	Next  *Aggregate `json:"-"`
}

// phrase is one widening's words before they're put together.
type phrase struct {
	format string
	args   []any
}

// English puts a widening's format and arguments together in English, the
// words a Widening carries: a date as "2 Jan 2006", a window as its phrase.
func English(format string, args []any) string {
	out := make([]any, len(args))
	for i, a := range args {
		switch v := a.(type) {
		case time.Time:
			out[i] = day(v)
		case Window:
			out[i] = windowWords(v)
		default:
			out[i] = a
		}
	}
	return fmt.Sprintf(format, out...)
}

// Widens lists how next widens cur, both as issued (AsIssuedOver). A new
// Card, with no Card in force, has nothing to compare with: nil. It fails
// closed: the terms it knows are compared one by one, and any other
// difference between the two Cards, a term added later included, widens.
func Widens(cur *Mandate, next Mandate) []Widening {
	if cur == nil {
		return nil
	}
	var out []Widening
	add := func(kind, format string, a ...any) {
		out = append(out, Widening{Kind: kind, Words: English(format, a), Format: format, Args: a})
	}
	// of adds a line about action.
	of := func(action, kind, format string, a ...any) {
		add(kind, format, a...)
		out[len(out)-1].Action = action
	}
	// total adds a total's line, with the totals it's about.
	total := func(was Aggregate, next *Aggregate, format string, a ...any) {
		add("aggregate", format, a...)
		out[len(out)-1].Total, out[len(out)-1].Next = &was, next
	}
	if next.Domain != cur.Domain || next.Environment != cur.Environment {
		add("scope", "Moves the Card to another domain or environment")
	}
	was, now := actionTerms(cur.Grants), actionTerms(next.Grants)
	for _, action := range sortedKeys(now) {
		n := now[action]
		w, ok := was[action]
		if !ok {
			of(action, "action", "Adds the action %s", action)
			continue
		}
		if p := widerSet(w.states, n.states); p != nil {
			of(action, "entity_states", p.format, append([]any{action}, p.args...)...)
		}
		for _, q := range sortedKeys(w.perAction) {
			max, kept := n.perAction[q]
			switch {
			case !kept:
				of(action, "per_action", "Removes the limit of %d on %s for each %s", w.perAction[q], q, action)
			case max > w.perAction[q]:
				of(action, "per_action", "Raises the limit on %s for each %s from %d to %d", q, action, w.perAction[q], max)
			}
		}
		if p := widerResources(w.resources, n.resources); p != nil {
			of(action, "resources", p.format, append([]any{action}, p.args...)...)
		}
	}
	// K4: a category opened that wasn't is a widening, on an action kept or
	// added alike.
	for _, o := range newOpenings(cur.Grants, next.Grants) {
		out = append(out, o.widening())
	}
	// A kind signed lower than the Card in force's is a widening: calls that
	// asked before may then run on the Card. A grant that signed none reads
	// KIFF's class, which may be stricter than any kind, so signing one where
	// none was, or dropping one, widens too. Raising a kind doesn't.
	// Compared state by state, as KindClass decides a call.
	for _, action := range sortedKeys(now) {
		if _, kept := was[action]; kept && (kindLoweredIn(cur.Grants, next.Grants, action) || saidIn(cur.Grants, next.Grants, action)) {
			of(action, "kind", "Lowers the kind of %s, so it may ask you less", action)
		}
	}
	for _, p := range purchaseWidenings(cur.Grants, next.Grants) {
		// Each names the tool that buys first.
		action, _ := p.args[0].(string)
		of(action, "purchase", p.format, p.args...)
	}
	for _, a := range cur.Aggregates {
		if a.Guard() && !slices.ContainsFunc(next.Aggregates, Aggregate.Guard) {
			// KIFF's safety ceiling gone from the next Card is always listed,
			// matched on its own and never to a count beside or in its place,
			// where its going would read as that count tightened and list
			// nothing: an owner's total at its figure or more is the guard
			// made theirs, and anything else is the ceiling removed.
			mine := slices.IndexFunc(next.Aggregates, func(b Aggregate) bool {
				return b.Quantity.Same(a.Quantity) && measureOf(b) == measureOf(a) && b.Window == a.Window && b.Limit >= a.Limit
			})
			if mine < 0 {
				total(a, nil, CeilingGone)
				continue
			}
			b := next.Aggregates[mine]
			if b.Limit > a.Limit {
				total(a, &b, "Raises the limit on %s %s from %d to %d", fmt.Sprint(a.Quantity), a.Window, a.Limit, b.Limit)
			}
			total(a, &b, CeilingOwn)
			continue
		}
		b, ok := matchingAggregate(next.Aggregates, a)
		if !ok {
			total(a, nil, "Removes the limit of %d on %s %s", a.Limit, fmt.Sprint(a.Quantity), a.Window)
			continue
		}
		if b.Limit > a.Limit {
			total(a, &b, "Raises the limit on %s %s from %d to %d", fmt.Sprint(a.Quantity), a.Window, a.Limit, b.Limit)
		}
		if windowLooseness(b.Window) > windowLooseness(a.Window) {
			total(a, &b, "Makes the limit on %s reset %s instead of %s", fmt.Sprint(a.Quantity), b.Window, a.Window)
		}
		// Whose a total is changes how the Card says it, never what it
		// enforces: still a change the owner reads and signs, so an owner's
		// limit is never relabelled as KIFF's without them.
		switch {
		case b.Guard() && !a.Guard():
			total(a, &b, CeilingStays)
		}
	}
	if !cur.ValidUntil.IsZero() && (next.ValidUntil.IsZero() || next.ValidUntil.After(cur.ValidUntil)) {
		if next.ValidUntil.IsZero() {
			add("valid_until", "Removes the Card's end date")
		} else {
			add("valid_until", "Moves the Card's end from %s to %s", cur.ValidUntil, next.ValidUntil)
		}
	}
	if !next.ValidFrom.IsZero() && !cur.ValidFrom.IsZero() && next.ValidFrom.Before(cur.ValidFrom) {
		add("valid_from", "Starts the Card earlier, on %s", next.ValidFrom)
	}
	for _, h := range cardHolders(next) {
		if !slices.Contains(cardHolders(*cur), h) {
			add("holders", "Gives the Card to another holder")
			break
		}
	}
	if policyOf(*cur) == OnExceedRefuse && policyOf(next) == OnExceedOwner {
		add("on_exceed", "Holds work outside the Card for you instead of refusing it")
	}
	if !reflect.DeepEqual(otherTerms(*cur), otherTerms(next)) {
		add("other", "Changes another term of the Card")
	}
	return out
}

// otherTerms is the Card with every term Widens compares itself, and what
// is no authority (its name, ids, the draft that issued it, location,
// hold time, revocation and archive), set aside: what remains must be the same, or the revision
// widens. Next steps are compared as one set across the Card's grants.
// Extra room is left out: a draft never carries it, and adding it is
// critical through its own route.
func otherTerms(m Mandate) *Mandate {
	o := m
	o.ID, o.TenantID, o.Subject, o.Holders, o.Domain, o.DomainID, o.Environment, o.DraftID = "", "", "", nil, "", "", "", ""
	o.ValidFrom, o.ValidUntil, o.RevokedAt, o.ArchivedAt = time.Time{}, time.Time{}, nil, nil
	o.Location, o.DefaultLocation, o.OnExceed, o.HoldExpiry, o.Title = "", "", "", 0, ""
	o.Revision, o.SignedAt = 0, time.Time{} // what a change sends back, read from the store: no authority
	var steps []string
	for _, g := range m.Grants {
		for _, st := range g.NextSteps {
			if !slices.Contains(steps, st) {
				steps = append(steps, st)
			}
		}
	}
	slices.Sort(steps)
	o.Grants = nil
	if len(steps) > 0 {
		o.Grants = []Grant{{NextSteps: steps}}
	}
	o.Aggregates = nil
	return &o
}

// actionTerm is what every grant for one action allows together: a call
// matches any of them, so the widest of each term counts.
type actionTerm struct {
	states    []string // nil: any state
	perAction map[string]int64
	resources map[string][]string // nil: any resource
}

func actionTerms(gs []Grant) map[string]actionTerm {
	out := map[string]actionTerm{}
	for _, g := range gs {
		t, ok := out[g.Action]
		if !ok {
			t = actionTerm{perAction: map[string]int64{}}
			if len(g.EntityStates) > 0 {
				t.states = slices.Clone(g.EntityStates)
			}
			for _, p := range g.PerAction {
				t.perAction[p.Quantity.String()] = p.Max
			}
			if g.Resources != nil {
				t.resources = map[string][]string{g.Resources.Parameter: slices.Clone(g.Resources.Values)}
			}
			out[g.Action] = t
			continue
		}
		// Another grant for the same action: any state if either is, the
		// higher of each per-action limit and none if either has none, any
		// resource if either is.
		if t.states != nil && len(g.EntityStates) > 0 {
			for _, s := range g.EntityStates {
				if !slices.Contains(t.states, s) {
					t.states = append(t.states, s)
				}
			}
		} else {
			t.states = nil
		}
		limits := map[string]int64{}
		for _, p := range g.PerAction {
			limits[p.Quantity.String()] = p.Max
		}
		for q, max := range t.perAction {
			other, ok := limits[q]
			switch {
			case !ok:
				delete(t.perAction, q)
			case other > max:
				t.perAction[q] = other
			}
		}
		if t.resources != nil && g.Resources != nil {
			t.resources[g.Resources.Parameter] = append(t.resources[g.Resources.Parameter], g.Resources.Values...)
		} else {
			t.resources = nil
		}
		out[g.Action] = t
	}
	return out
}

// widerSet says, in words, what next allows that was doesn't (nil is any),
// or "" when next is the same or narrower.
func widerSet(was, next []string) *phrase {
	if was == nil {
		return nil
	}
	if next == nil {
		return &phrase{format: "Lets %s act in any state"}
	}
	var extra []string
	for _, s := range next {
		if !slices.Contains(was, s) {
			extra = append(extra, s)
		}
	}
	if len(extra) == 0 {
		return nil
	}
	return &phrase{format: "Lets %s act in %s too", args: []any{strings.Join(extra, ", ")}}
}

func widerResources(was, next map[string][]string) *phrase {
	if was == nil {
		return nil
	}
	if next == nil {
		return &phrase{format: "Lets %s act on any resource"}
	}
	var extra []string
	for _, p := range sortedKeys(next) {
		for _, v := range next[p] {
			if !slices.Contains(was[p], v) {
				extra = append(extra, p+" "+v)
			}
		}
	}
	if len(extra) == 0 {
		return nil
	}
	return &phrase{format: "Lets %s act on %s too", args: []any{strings.Join(extra, ", ")}}
}

// matchingAggregate is next's limit on the same quantity and measure, of the
// same origin first.
// Several on one quantity (a day's and a lifetime's): the one with the
// same window, else the loosest, since any of them can be the one met.
func matchingAggregate(next []Aggregate, a Aggregate) (Aggregate, bool) {
	// A Card may count calls a day twice, the owner's and KIFF's safety
	// ceiling: each is matched to its own first, so neither reads as the
	// other relabelled.
	for _, b := range next {
		if b.Quantity.Same(a.Quantity) && keepsMeasure(a, b) && b.Window == a.Window && b.Origin == a.Origin {
			return b, true
		}
	}
	var found []Aggregate
	for _, b := range next {
		if b.Quantity.Same(a.Quantity) && keepsMeasure(a, b) {
			if b.Window == a.Window {
				return b, true
			}
			found = append(found, b)
		}
	}
	if len(found) == 0 {
		return Aggregate{}, false
	}
	loosest := found[0]
	for _, b := range found[1:] {
		if windowLooseness(b.Window) > windowLooseness(loosest.Window) {
			loosest = b
		}
	}
	return loosest, true
}

// windowLooseness orders windows by how much the same limit allows: one
// that resets every hour allows the most, a calendar day can allow twice
// across midnight, the last 24 hours never more than once, the last 7 days
// once a week, and a lifetime total never resets.
func windowLooseness(w Window) int {
	switch w {
	case WindowRollingHour:
		return 5
	case WindowCalendarDay:
		return 4
	case WindowRollingDay:
		return 3
	case WindowRollingWeek:
		return 2
	case WindowLifetime:
		return 1
	}
	return 6 // unknown: the loosest, so a change to it is never taken as narrower
}

func windowWords(w Window) string {
	switch w {
	case WindowRollingHour:
		return "each hour"
	case WindowCalendarDay:
		return "each day"
	case WindowRollingDay:
		return "in any 24 hours"
	case WindowRollingWeek:
		return "in any 7 days"
	case WindowLifetime:
		return "for the Card's whole life"
	}
	return string(w)
}

// keepsMeasure says whether b counts what a did: the same measure, or an owner's count of every try (attempts) that counts now what was done
// (effects). "Three a day" was never three tries, and all that leaves the count is a call that's proved to have done nothing. That one
// move alone, and never of KIFF's own stop.
func keepsMeasure(a, b Aggregate) bool {
	return measureOf(b) == measureOf(a) || a.Quantity.Kind == KindCount && !a.Guard() && !b.Guard() && measureOf(a) == MeasureAttempts && measureOf(b) == MeasureEffects
}

func measureOf(a Aggregate) Measure {
	if a.Measure != "" {
		return a.Measure
	}
	if a.Quantity.Kind == KindSum {
		return MeasureEffects
	}
	return MeasureAttempts
}

func cardHolders(m Mandate) []string {
	if len(m.Holders) > 0 {
		return m.Holders
	}
	return []string{m.Subject}
}

func day(t time.Time) string { return t.UTC().Format("2 Jan 2006") }

func sortedKeys[V any](m map[string]V) []string {
	keys := make([]string, 0, len(m))
	for k := range m {
		keys = append(keys, k)
	}
	slices.Sort(keys)
	return keys
}

type actionOpening struct {
	action  string
	opening Opening
}

// newOpenings are next's openings that cur doesn't have, by action. An opening
// for every value covers one for a single value. One that runs money within
// the bounds is never covered by one that asks each money call, nor one the
// Card's total alone bounds (Total) by one with none, or in another currency.
func newOpenings(cur, next []Grant) []actionOpening {
	var had, out []actionOpening
	for _, g := range cur {
		for _, o := range g.Opens {
			had = append(had, actionOpening{g.Action, o})
		}
	}
	for _, g := range next {
		for _, o := range g.Opens {
			if slices.ContainsFunc(had, func(h actionOpening) bool {
				p := h.opening
				return h.action == g.Action && p.Class == o.Class && p.Within == o.Within && (o.Total == "" || p.Total == o.Total) &&
					(p.Argument == "" && !contract.NarrowOpening(o.Argument) || p.Argument == o.Argument && p.Value == o.Value)
			}) {
				continue
			}
			k := actionOpening{g.Action, o}
			had, out = append(had, k), append(out, k)
		}
	}
	return out
}

// OpensOnNew lists a new Card's openings (K4), each its own widening: with
// no Card in force to compare with, every category it opens is one the
// owner reads before the fingerprint.
func OpensOnNew(m Mandate) []Widening {
	var out []Widening
	for _, o := range newOpenings(nil, m.Grants) {
		out = append(out, o.widening())
	}
	return out
}

// widening is the line an opening is read as, on a Card revised or new
// alike: one place for its words.
func (o actionOpening) widening() Widening {
	op := o.opening
	p := openingPhrase(o.action, o.opening)
	return Widening{Kind: "opens", Words: English(p.format, p.args), Format: p.format, Args: p.args, Action: o.action, Opening: &op}
}

// UnprovedFormat is the widening line of an irreversible opening on a tool
// whose write no review proves: KIFF can't tell what its calls do, so the
// line says the app doesn't say, rather than that it can't be undone.
const UnprovedFormat = "Lets %s do what its app doesn't say: it could charge you, send, delete or share, maybe for good"

// Unproved is w as it reads for a tool whose write no review proves
// (gateway.tools.class_unproved): an irreversible opening's line says the
// app doesn't say what it does (UnprovedFormat). Any other line is w.
func (w Widening) Unproved() Widening {
	if w.Kind != "opens" || w.Opening == nil || w.Opening.Class != ClassIrreversible {
		return w
	}
	p := phrase{UnprovedFormat, []any{w.Action}}
	if w.Opening.Argument != "" {
		p.format += " (only %s %s)"
		p.args = append(p.args, w.Opening.Argument, w.Opening.Value)
	}
	w.Words, w.Format, w.Args = English(p.format, p.args), p.format, p.args
	return w
}

// openingPhrase is what the agent may now do, as the other widening lines
// say it; never a class name.
func openingPhrase(action string, o Opening) phrase {
	var p phrase
	switch o.Class {
	case ClassMoney:
		p = phrase{"Lets %s move money", []any{action}}
	case ClassDelete:
		p = phrase{"Lets %s delete", []any{action}}
	case ClassIrreversible:
		p = phrase{"Lets %s do what can't be undone", []any{action}}
	default:
		p = phrase{"Opens %s for %s", []any{string(o.Class), action}}
	}
	if o.Argument != "" {
		p.format += " (only %s %s)"
		p.args = append(p.args, o.Argument, o.Value)
	}
	return p
}

// kindLoweredIn says whether next signs a lower kind than cur for action in
// any entity state a call can be in: each state either Card's grants name,
// none, and one neither names (what a grant with no states covers), read as
// KindClass reads them (kindAt). A state next covers and cur didn't is an
// entity_states widening of its own, so it's skipped here.
func kindLoweredIn(cur, next []Grant, action string) bool {
	states := map[string]bool{"": true, "\x00any other state": true}
	for _, gs := range [][]Grant{cur, next} {
		for _, g := range gs {
			if strings.EqualFold(g.Action, action) {
				for _, st := range g.EntityStates {
					states[strings.ToUpper(st)] = true
				}
			}
		}
	}
	for st := range states {
		n, nextCovers := kindAt(next, action, st)
		w, curCovered := kindAt(cur, action, st)
		if nextCovers && curCovered && kindLowered(w, n) {
			return true
		}
	}
	return false
}

// saidIn says whether next signs its owner's whole word on action's tool (Grant.SaidOf) where cur signs none, or one of another tool.
func saidIn(cur, next []Grant, action string) bool {
	said := func(gs []Grant, of string) bool {
		return slices.ContainsFunc(gs, func(g Grant) bool { return strings.EqualFold(g.Action, action) && g.SaidOf == of })
	}
	return slices.ContainsFunc(next, func(g Grant) bool {
		return strings.EqualFold(g.Action, action) && g.SaidOf != "" && !said(cur, g.SaidOf)
	})
}

// kindAt is the kind gs sign for action in entityState, as KindClass reads
// one Card (Mandate.kindFor), and whether any grant covers that state.
func kindAt(gs []Grant, action, entityState string) (string, bool) {
	m := Mandate{Grants: gs}
	if len(m.grantsFor(action, entityState)) == 0 {
		return "", false
	}
	return m.kindFor(action, entityState), true
}

// kindLowered says whether next signs a lower kind than was: a kind below
// was's, a kind where was signed none (KIFF's class, which may be
// stricter), or none where was signed one.
func kindLowered(was, next string) bool {
	switch {
	case was == next:
		return false
	case was == "" || next == "":
		return true
	}
	return ClassRank(next) < ClassRank(was)
}
