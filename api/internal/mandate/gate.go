package mandate

import "strings"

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

// CountsAllCalls says whether a counts every call of the Card above 0: a
// count, for no item (Quantity.Per), with a limit. It may be KIFF's own
// ceiling (Guard).
func (a Aggregate) CountsAllCalls() bool {
	return a.Quantity.Kind == KindCount && a.Quantity.Per == "" && a.Limit > 0
}

// OwnerCount says whether a is a count of all the Card's calls above 0 that
// its owner set: never KIFF's own ceiling, which bounds the calls but never
// answers an ask the owner didn't count.
func (a Aggregate) OwnerCount() bool { return a.CountsAllCalls() && !a.Guard() }

// OwnerTotalOn says whether a is a total of the owner's above 0, over all
// the Card's calls, that bounds money carried under arg: an owner's count of
// all calls (count × the per-call cap bounds it), or a sum of arg. Never
// KIFF's own ceiling, a total per item or one of 0.
func (a Aggregate) OwnerTotalOn(arg string) bool {
	if a.Limit <= 0 || a.PerItem() || a.Guard() {
		return false
	}
	return a.Quantity.Kind == KindCount || a.Quantity.OnAmount(arg)
}

// HoldsEveryCall says whether a stops every call before it runs: a count of
// 0 calls a calendar day, for no item.
func (a Aggregate) HoldsEveryCall() bool {
	return a.Quantity.Kind == KindCount && a.Quantity.Per == "" && a.Window == WindowCalendarDay && a.Limit == 0
}

// OpensClass says whether g opens class for some of its calls: an opening
// of that class, for every call or for one argument's value.
func (g Grant) OpensClass(class string) bool {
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

// OwnerCounts says whether m holds an owner's count of all its calls above 0
// (Aggregate.OwnerCount).
func (m Mandate) OwnerCounts() bool {
	for _, a := range m.Aggregates {
		if a.OwnerCount() {
			return true
		}
	}
	return false
}

// CountsCalls says whether m counts all its calls above 0, its owner's count
// or KIFF's own ceiling (Aggregate.CountsAllCalls).
func (m Mandate) CountsCalls() bool {
	for _, a := range m.Aggregates {
		if a.CountsAllCalls() {
			return true
		}
	}
	return false
}

// OnlyGuardCounts says whether m counts its calls with KIFF's own ceiling
// alone.
func (m Mandate) OnlyGuardCounts() bool { return m.CountsCalls() && !m.OwnerCounts() }

// OwnerTotal says whether m holds a total of the owner's that bounds money
// carried under arg (Aggregate.OwnerTotalOn).
func (m Mandate) OwnerTotal(arg string) bool {
	for _, a := range m.Aggregates {
		if a.OwnerTotalOn(arg) {
			return true
		}
	}
	return false
}

// HoldsEveryCall says whether m stops every call before it runs
// (Aggregate.HoldsEveryCall): past it a call is held for its owner or
// refused, so no call runs unasked.
func (m Mandate) HoldsEveryCall() bool {
	for _, a := range m.Aggregates {
		if a.HoldsEveryCall() {
			return true
		}
	}
	return false
}
