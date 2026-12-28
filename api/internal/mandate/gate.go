package mandate

import (
	"github.com/kiff/cloud/contract"
	"slices"
	"strings"
	"time"
)

// The predicates a Card's terms are read by, one set for the decision
// (Evaluate, CountedOpening, BoundedMoney) and for the gate KIFF serves on a
// drafted or issued Card (handlers' gateOf), so the row a person reads and
// what KIFF does with the call are worked out by the same code.

// OnAmount says whether q is a sum of arg, the argument a money call carries
// its amount under (Request.AmountArg, the tool's amount argument). None
// when arg is "": no sum is known to be the amount.
func (q Quantity) OnAmount(arg string) bool {
	return q.Kind == KindSum && arg != "" && strings.EqualFold(q.Parameter, arg)
}

// AllCalls says whether q counts every call of its Card: for no item
// (Per) and no actions (Actions; nil and empty alike). Every reader that
// asks "does this total count every call" asks this.
func (q Quantity) AllCalls() bool { return q.Per == "" && len(q.Actions) == 0 }

// CallsOf says whether q counts every call of action: for no item, and
// every call of the Card or one of the actions it lists.
func (q Quantity) CallsOf(action string) bool { return q.Per == "" && q.countsAction(action) }

// CountsCallsOf says whether a counts every call of action above 0: a
// count, for no item, of every call of the Card or of the actions it lists
// (action among them), with a limit. It may be KIFF's own ceiling, which is
// never for some actions.
func (a Aggregate) CountsCallsOf(action string) bool {
	return a.Quantity.Kind == KindCount && a.Quantity.CallsOf(action) && a.Limit > 0
}

// OwnerCountOf says whether a is a count of action's calls above 0 that its
// owner set (CountsCallsOf): never KIFF's own ceiling, which bounds the
// calls but never answers an ask the owner didn't count.
func (a Aggregate) OwnerCountOf(action string) bool { return a.CountsCallsOf(action) && !a.Guard() }

// OwnerTotalOn says whether a is a total of the owner's above 0, over every
// call of action, that bounds money carried under pay's argument: an owner's count of
// those calls (count × the per-call cap bounds it), or a sum of arg. A total
// for some actions stands only for a call of one it lists. Never KIFF's own
// ceiling, a total per item or one of 0.
func (a Aggregate) OwnerTotalOn(action, arg string) bool {
	if a.Limit <= 0 || a.Guard() || !a.Quantity.CallsOf(action) {
		return false
	}
	return a.Quantity.Kind == KindCount || a.Quantity.OnAmount(arg)
}

// OwnerSumOn says whether a is such a total in arg itself: no payment inside
// it passes it, so it bounds each one with no per-call cap.
func (a Aggregate) OwnerSumOn(action, arg string) bool {
	return a.OwnerTotalOn(action, arg) && a.Quantity.Kind != KindCount
}

// HoldsCallsOf says whether a stops every call of action before it runs: a
// count of 0 calls a calendar day, for no item, of every call or of the
// actions it lists (action among them). With action "" only a count of every
// call of the Card holds: past it a call is held for its owner or refused,
// so no call runs unasked.
func (a Aggregate) HoldsCallsOf(action string) bool {
	return a.Quantity.Per == "" && a.StopsCallsOf(action, nil) && a.Window == WindowCalendarDay
}

// StopsCallsOf says whether a stops every call of action before it runs, as
// the decision breaches it: a count of 0, in any window, of every call or of
// the actions it lists (action among them). declares are the string
// parameters action declares (Request.Declares). A count of 0 per item stops
// every call of an action that declares its item: a call that names one is
// past 0 for it, and one that names none can't be counted, so it is held.
// It stops none of an action that doesn't declare it, which it doesn't
// count, nor any where declares are nil, unread: StopsPerItemOf says where
// such a count may stop them. HoldsCallsOf is a count for no item on a
// calendar day alone, the one the Card's lines word as "Each call asks you
// first".
func (a Aggregate) StopsCallsOf(action string, declares map[string]bool) bool {
	q := a.Quantity
	if q.Kind != KindCount || a.Limit != 0 || !q.countsAction(action) {
		return false
	}
	return q.Per == "" || declares[strings.ToLower(q.Per)]
}

// StopsPerItemOf says whether a is a count of 0 per item over action's
// calls: it stops every one of them if action declares its item, and none
// if it doesn't (StopsCallsOf), so where that wasn't read, whether it stops
// them isn't known.
func (a Aggregate) StopsPerItemOf(action string) bool {
	q := a.Quantity
	return q.Kind == KindCount && a.Limit == 0 && q.Per != "" && q.countsAction(action)
}

// OpensClass says whether g opens class for some of its calls: an opening
// of that class, for every call or for one argument's value.
func (g Grant) OpensClass(class string) bool {
	if g.LooksByMark() && (class == ClassIrreversible || class == ClassMoney) {
		return true // as Opened has it: such a call asks
	}
	for _, o := range g.Opens {
		if o.Class == class {
			return true
		}
	}
	return false
}

// OpensEveryCall says whether g opens class whatever the call's arguments.
func (g Grant) OpensEveryCall(class string) bool {
	for _, o := range g.Opens {
		if o.Class == class && o.Argument == "" {
			return true
		}
	}
	return false
}

// OpensLook says whether g opens a look at somebody else's record that is about this and no more (contract.ClassArgAbout).
func (g Grant) OpensLook(about string) bool {
	return slices.ContainsFunc(g.Opens, func(o Opening) bool { return o.look() && o.Value == about })
}

// look says whether o opens a look at somebody else's record.
func (o Opening) look() bool {
	return o.Class == ClassIrreversible && o.Argument == contract.ClassArgAbout
}

// OpensWithin says whether g opens money under the words that a money call
// runs within the Card's bounds (Opening.Within).
func (g Grant) OpensWithin() bool {
	for _, o := range g.Opens {
		if o.Class == ClassMoney && o.Within {
			return true
		}
	}
	return false
}

// Amount is the argument a money call carries its amount under, and the
// currency it's in; "" for each KIFF doesn't know.
type Amount struct{ Arg, Unit string }

// CapsAmount says whether g caps, on each call, the amount carried under
// arg (a per-action sum on it).
func (g Grant) CapsAmount(arg string) bool {
	for _, l := range g.PerAction {
		if l.Quantity.OnAmount(arg) {
			return true
		}
	}
	return false
}

// OwnerCountsFor says whether m holds an owner's count of action's calls
// above 0 (Aggregate.OwnerCountOf).
func (m Mandate) OwnerCountsFor(action string) bool {
	for _, a := range m.Aggregates {
		if a.OwnerCountOf(action) {
			return true
		}
	}
	return false
}

// NumberedFor says whether m holds a total of the person's own above 0 that
// counts action, in calls, in an amount or for each item: never one of KIFF's.
func (m Mandate) NumberedFor(action string) bool {
	return slices.ContainsFunc(m.Aggregates, func(a Aggregate) bool {
		return a.Origin == "" && a.Limit > 0 && a.Quantity.countsAction(action)
	})
}

// CountsCallsOf says whether m counts every call of action above 0, its
// owner's count or KIFF's own ceiling (Aggregate.CountsCallsOf).
func (m Mandate) CountsCallsOf(action string) bool {
	for _, a := range m.Aggregates {
		if a.CountsCallsOf(action) {
			return true
		}
	}
	return false
}

// OnlyGuardCountsFor says whether m counts action's calls with KIFF's own
// ceiling alone.
func (m Mandate) OnlyGuardCountsFor(action string) bool {
	return m.CountsCallsOf(action) && !m.OwnerCountsFor(action)
}

// OwnerTotalFor says whether m holds a total of the owner's that bounds
// money action's calls carry under arg (Aggregate.OwnerTotalOn).
func (m Mandate) OwnerTotalFor(action, arg string) bool {
	for _, a := range m.Aggregates {
		if a.OwnerTotalOn(action, arg) {
			return true
		}
	}
	return false
}

// OwnerSumFor says whether m holds a total of the owner's in arg itself that
// counts action (Aggregate.OwnerSumOn).
func (m Mandate) OwnerSumFor(action, arg string) bool {
	return slices.ContainsFunc(m.Aggregates, func(a Aggregate) bool { return a.OwnerSumOn(action, arg) })
}

// StopsCallsOf says whether m stops every call of action before it runs, in
// any window (Aggregate.StopsCallsOf), declares being the string parameters
// action declares. A total per an item action doesn't declare, on a Card
// where action is the only one it counts, stops them too, whatever its
// figure: the decision holds each such call, as one naming no item
// (Quantity.forCall). declares nil is unread, and stops none here.
func (m Mandate) StopsCallsOf(action string, declares map[string]bool) bool {
	for _, a := range m.Aggregates {
		if a.StopsCallsOf(action, declares) || a.undeclaredSole(m, action, declares) {
			return true
		}
	}
	return false
}

// undeclaredSole says whether a is a count per an item action's call doesn't
// declare, on m where action is the only action it counts.
func (a Aggregate) undeclaredSole(m Mandate, action string, declares map[string]bool) bool {
	q := a.Quantity
	return declares != nil && q.Kind == KindCount && q.Per != "" && q.countsAction(action) &&
		!declares[strings.ToLower(q.Per)] && q.soleCounted(m, action)
}

// CoveringBeside are the Cards of beside read beside card on a call of g's
// action, in their order: in force, held by card's subject in its tenant,
// domain and environment, with a grant of the action that applies to g's
// calls. The decision reads them with card, every one (Evaluate).
func CoveringBeside(card Mandate, g Grant, beside []Mandate, now time.Time) []Mandate {
	var out []Mandate
	for _, m := range beside {
		if m.ID == card.ID || !m.Active(now) || !sameReader(card, m) {
			continue
		}
		if slices.ContainsFunc(m.Grants, func(x Grant) bool { return strings.EqualFold(x.Action, g.Action) && appliesBeside(x, g) }) {
			out = append(out, m)
		}
	}
	return out
}

// PartlyBeside are the Cards of beside read with card on some of g's calls
// but not on every one: in force, held by card's subject in its tenant,
// domain and environment, with a grant of the action scoped to states that
// share one with g's calls (overlapsBeside), and none that applies to all
// of them (CoveringBeside). The decision reads each on the calls in its
// states alone.
func PartlyBeside(card Mandate, g Grant, beside []Mandate, now time.Time) []Mandate {
	covering := CoveringBeside(card, g, beside, now)
	var out []Mandate
	for _, m := range beside {
		if m.ID == card.ID || !m.Active(now) || !sameReader(card, m) {
			continue
		}
		if slices.ContainsFunc(covering, func(c Mandate) bool { return c.ID == m.ID }) {
			continue
		}
		if slices.ContainsFunc(m.Grants, func(x Grant) bool { return strings.EqualFold(x.Action, g.Action) && overlapsBeside(x, g) }) {
			out = append(out, m)
		}
	}
	return out
}

// StoppedBeside is a Card covering g's calls beside card (CoveringBeside)
// whose count of 0 stops every one of them (StopsCallsOf): past it the call
// is held for that Card's owner or refused. Where several do, it is one that
// refuses if any does, as the decision refuses where any Card does, whatever
// their order; otherwise the first. ok is false where none does.
func StoppedBeside(card Mandate, g Grant, declares map[string]bool, beside []Mandate, now time.Time) (Mandate, bool) {
	var home Mandate
	found := false
	for _, m := range CoveringBeside(card, g, beside, now) {
		if !m.StopsCallsOf(g.Action, declares) {
			continue
		}
		if !m.ComesHome() {
			return m, true
		}
		if !found {
			home, found = m, true
		}
	}
	return home, found
}

// StopsPerItemOf says whether m counts 0 calls of action per item
// (Aggregate.StopsPerItemOf).
func (m Mandate) StopsPerItemOf(action string) bool {
	return slices.ContainsFunc(m.Aggregates, func(a Aggregate) bool { return a.StopsPerItemOf(action) })
}

// HoldsCallsOf says whether m stops every call of action before it runs
// (Aggregate.HoldsCallsOf).
func (m Mandate) HoldsCallsOf(action string) bool {
	for _, a := range m.Aggregates {
		if a.HoldsCallsOf(action) {
			return true
		}
	}
	return false
}

// MoneyBounded says whether a money call of grant g on card runs within the
// Cards' bounds, as BoundedMoney reads a call: g, and each grant of g's
// action on every Card of beside read with card on a call (held by card's
// subject, in the same tenant, domain and environment, in force), opens money
// under within, and together they bound it: an owner's total in the amount
// carried under pay's argument, or an owner's count of the action's calls with a per-call
// cap on that amount.
// The cap and the total may sit on different Cards, as a rule written as two
// Cards is read as one. On card itself, every grant of g's action that
// applies to g's calls is read, as the decision reads the Card. A Card of beside with card's id is card itself, read as
// given. beside nil reads card alone.
//
// assumeWithin reads every money opening as though it said within: whether
// the call would run within its figures once signed again under those words
// (the served reason signed_before_within).
func MoneyBounded(card Mandate, g Grant, pay Amount, beside []Mandate, now time.Time, assumeWithin bool) bool {
	return MoneyBoundsOf(card, g, pay, beside, now, assumeWithin).bound(pay)
}

// MoneyBounds is what MoneyBoundsOf read: whether every Card covering the
// action opens money (under within, or as though it did), and which of the
// two bounds they hold between them: PerCall, by a cap or by an owner's total
// in the amount, which no one payment passes; and Total.
type MoneyBounds struct {
	Opens, PerCall, Total bool
}

// bound says whether b holds a payment carried as pay: opened, with both bounds, in a currency that's known, as BoundedMoney
// asks of a call.
func (b MoneyBounds) bound(pay Amount) bool { return b.Opens && b.PerCall && b.Total && pay.Unit != "" }

// MoneyBoundsOf is MoneyBounded's one read, kept whole: it says which bound
// is missing (the served reason no_owner_figures), from the same Cards and
// the same predicates, with no second read.
func MoneyBoundsOf(card Mandate, g Grant, pay Amount, beside []Mandate, now time.Time, assumeWithin bool) MoneyBounds {
	return moneyBoundsFor(card, g, moneyCallsOf(g), pay, beside, now, assumeWithin)
}

// MoneyOpeningBounded is MoneyBounded for the calls one of g's money openings
// names alone (o, with its argument and value): whether those run within the
// Cards' figures on their own while another of g's openings asks.
func MoneyOpeningBounded(card Mandate, g Grant, o Opening, pay Amount, beside []Mandate, now time.Time) bool {
	call := Request{Action: g.Action, Class: ClassMoney}
	if o.Argument != "" {
		call.ClassArgs = map[string]string{o.Argument: o.Value}
	}
	return moneyBoundsFor(card, g, []Request{call}, pay, beside, now, false).bound(pay)
}

// moneyBoundsFor is MoneyBoundsOf for the given calls of g's action.
func moneyBoundsFor(card Mandate, g Grant, calls []Request, pay Amount, beside []Mandate, now time.Time, assumeWithin bool) MoneyBounds {
	// A Card opens the call's money as the decision reads it (BoundedMoney):
	// any grant of the action opened money, and any opened it within, for a
	// gateway call, which carries no state. Never one grant's opening alone:
	// the call is decided against the whole Card. The calls g's gate stands
	// for are those its money openings name (gate_when): one call for each,
	// with that opening's argument and value, and each must be opened for
	// the gate to say so.
	opens := func(m Mandate) bool {
		for _, call := range calls {
			if !Opened(m, call) || !(assumeWithin || openedAs(m, call, Opening.within)) {
				return false
			}
		}
		return true
	}
	arg := pay.Arg
	// The owner's total in the amount bounds each call where m was signed as
	// saying so in the call's currency (sumBounds).
	sums := func(m Mandate) bool {
		return m.OwnerSumFor(g.Action, arg) && pay.Unit != "" && (assumeWithin || !slices.ContainsFunc(calls, func(call Request) bool { return !openedAs(m, call, totalIn(pay.Unit)) }))
	}
	if !opens(card) {
		return MoneyBounds{}
	}
	b := MoneyBounds{Opens: true, PerCall: sums(card), Total: card.OwnerTotalFor(g.Action, arg)}
	// The served Card's cap, over its grants of the action that apply to the
	// call (perActionBounds reads every one), never g's alone.
	for _, x := range card.Grants {
		if strings.EqualFold(x.Action, g.Action) && appliesBeside(x, g) {
			b.PerCall = b.PerCall || x.CapsAmount(arg)
		}
	}
	for _, m := range beside {
		if m.ID == card.ID || !m.Active(now) || !sameReader(card, m) {
			continue
		}
		covers := false
		for _, x := range m.Grants {
			// Read as the decision reads it: a gateway money call carries no
			// entity state, so only a grant naming no state applies to it
			// (grantsFor). For a state-scoped grant read, one that covers each
			// of its states applies too.
			if !strings.EqualFold(x.Action, g.Action) || !appliesBeside(x, g) {
				continue
			}
			covers = true
			b.PerCall = b.PerCall || x.CapsAmount(arg)
		}
		if covers {
			b.Opens = b.Opens && opens(m)
			b.PerCall = b.PerCall || sums(m)
			b.Total = b.Total || m.OwnerTotalFor(g.Action, arg)
		}
	}
	return b
}

// moneyCallsOf is a gateway call of g's action for each of g's money
// openings: with the opening's argument and value where it names one, and
// one call with no argument when g opens money for every call (or not at
// all, which no Card then opens).
func moneyCallsOf(g Grant) []Request {
	var calls []Request
	for _, o := range g.Opens {
		if o.Class != ClassMoney {
			continue
		}
		if o.Argument == "" {
			return []Request{{Action: g.Action, Class: ClassMoney}}
		}
		calls = append(calls, Request{Action: g.Action, Class: ClassMoney, ClassArgs: map[string]string{o.Argument: o.Value}})
	}
	if len(calls) == 0 {
		return []Request{{Action: g.Action, Class: ClassMoney}}
	}
	return calls
}

// HomeBeside says whether a Card read beside card on g's calls (sameReader),
// in force and set to come home, has a grant of g's action that applies to
// every call g stands for (appliesBeside). withOwnerAsk then gives KIFF's ask
// on those calls to that Card, and card, if it refuses past its limits, gets
// none: the ask is held for the owner, never refused as a spent limit. Card's
// own figures still refuse what goes past them. A Card of beside with card's
// id is card itself, never its own Card beside.
func HomeBeside(card Mandate, g Grant, beside []Mandate, now time.Time) bool {
	for _, m := range beside {
		if m.ID == card.ID || !m.Active(now) || !m.ComesHome() || !sameReader(card, m) {
			continue
		}
		for _, x := range m.Grants {
			if strings.EqualFold(x.Action, g.Action) && appliesBeside(x, g) {
				return true
			}
		}
	}
	return false
}

// AppliesBeside is appliesBeside, for a Card's terms read as shown: whether
// grant x, on a Card beside g's, applies to every call g stands for.
func AppliesBeside(x, g Grant) bool { return appliesBeside(x, g) }

// appliesBeside says whether grant x, on a Card read beside g's, applies to
// every call g's served gate stands for, as grantsFor applies grants: x
// names no state, or g names states and x names each of them.
// overlapsBeside says whether x applies to some of g's calls: either reads
// every state, or a state is in both.
func overlapsBeside(x, g Grant) bool {
	if len(x.EntityStates) == 0 || len(g.EntityStates) == 0 {
		return true
	}
	for _, s := range g.EntityStates {
		if slices.ContainsFunc(x.EntityStates, func(t string) bool { return strings.EqualFold(s, t) }) {
			return true
		}
	}
	return false
}

func appliesBeside(x, g Grant) bool {
	if len(x.EntityStates) == 0 {
		return true
	}
	if len(g.EntityStates) == 0 {
		return false
	}
	for _, s := range g.EntityStates {
		if !slices.ContainsFunc(x.EntityStates, func(t string) bool { return strings.EqualFold(s, t) }) {
			return false
		}
	}
	return true
}
