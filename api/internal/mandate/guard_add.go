package mandate

import (
	"slices"
	"strings"
	"time"
)

// KIFFGuard is KIFF's safety ceiling as validateGuard accepts it: GuardLimit
// calls a calendar day, for no item, marked as KIFF's.
func KIFFGuard() Aggregate {
	return Aggregate{Quantity: Quantity{Kind: KindCount}, Limit: GuardLimit, Window: WindowCalendarDay, Origin: OriginGuard}
}

// countsWhatWasDone says whether card counts calls and leaves out those proved to have done nothing (MeasureEffects), with no count of every
// try beside it: then nothing on it would stop a taf that goes on trying what's refused.
func countsWhatWasDone(card Mandate) bool {
	done := false
	for _, a := range card.Aggregates {
		if a.Quantity.Kind != KindCount || a.Guard() {
			continue
		}
		if measureOf(a) == MeasureAttempts && a.Quantity.AllCalls() {
			return false
		}
		done = done || measureOf(a) == MeasureEffects
	}
	return done
}

// NeedsGuard says whether KIFF adds its safety ceiling to card: one that counts what was done alone (countsWhatWasDone), or a Card with
// no total of its own, by the four rules tafs wrote it under before KIFF
// did (each a Card whose other terms already bind its calls, so a count of
// its own would read as a figure the owner never set):
//
//  1. a Card that holds what's past it for its owner, opens money on a grant,
//     and whose every granted action another Card read beside it bounds
//     with an owner's total over all items: a sum, or a count of that
//     action's calls (boundedElsewhere). Rule 1 checks no per-call cap: a
//     money call runs unasked only where BoundedMoney finds a cap and an
//     owner's total on it, call by call, so a Card with neither still asks;
//  2. a Card of money lookups: held for its owner, every grant opening money
//     for every call and nothing else, with no per-call cap. KIFF asks before
//     each of those calls; the ceiling only stops a loop;
//  3. a Card whose every call flows or asks (flowsOrAsks): each grant's tool,
//     in the class KIFF decides its calls in (classOf), is a read or a write
//     the grant opens nothing on, or money or a call that can't be undone,
//     opened for every call, a search on a page by itself beside it
//     (SearchesAlone). With no total of the owner's, KIFF asks before
//     each of the last two, but for that search. A Card with a write or an opening comes home, so
//     past the ceiling a call asks and is never refused. Reads alone may
//     refuse there;
//  4. a browser pay's Card, held or refused: at least one grant buys
//     (Grant.Purchase, opening money for every call and nothing else), and
//     every other grant opens nothing on a tool classed read (the
//     checkout's describe), or is what a purchase that goes by itself needs
//     on the shop's pages (FillsToBuy). The purchase rule bounds what each purchase
//     spends; the ceiling only stops a loop.
//
// The ceiling only narrows: it never answers an ask (OwnerCountsFor and
// OwnerTotalFor exclude it), so a Card that leaves force later leaves card
// asking, never wider.
func NeedsGuard(card Mandate, others []Mandate, classOf func(action string) string, now time.Time) bool {
	if len(card.Grants) == 0 {
		return false
	}
	if slices.ContainsFunc(card.Grants, func(g Grant) bool { return g.SaidOf != "" }) {
		return !card.StopsEveryTry() // a tool that goes by its owner's word alone
	}
	if len(card.Aggregates) > 0 {
		return countsWhatWasDone(card)
	}
	return heldBoundedElsewhere(card, others, now) || moneyLookups(card) || flowsOrAsks(card, classOf) || payAndReads(card, classOf)
}

// heldBoundedElsewhere is rule 1.
func heldBoundedElsewhere(card Mandate, others []Mandate, now time.Time) bool {
	if card.OnExceed != OnExceedOwner {
		return false
	}
	money := false
	for _, g := range card.Grants {
		money = money || g.OpensClass(ClassMoney)
	}
	if !money {
		return false
	}
	for _, g := range card.Grants {
		if !boundedElsewhere(card, g.Action, others, now) {
			return false
		}
	}
	return true
}

// moneyLookups is rule 2.
func moneyLookups(card Mandate) bool {
	if card.OnExceed != OnExceedOwner {
		return false
	}
	for _, g := range card.Grants {
		if len(g.Opens) != 1 || !g.OpensEveryCall(ClassMoney) || len(g.PerAction) > 0 {
			return false
		}
	}
	return true
}

// flowsOrAsks is rule 3. A look at somebody else's record that its owner opened flows as any look does. A tool KIFF has no
// class for, a delete, an opening for some calls or beside a per-call cap, and a kind the Card signs in place
// of the tool's class are none of it.
func flowsOrAsks(card Mandate, classOf func(string) string) bool {
	if classOf == nil {
		return false
	}
	for _, g := range card.Grants {
		c := classOf(g.Action)
		if g.Purchase != nil || g.Kind != "" && g.Kind != c {
			return false
		}
		switch c {
		case ClassRead:
			if len(g.Opens) > 0 {
				return false
			}
		case ClassWrite:
			if len(g.Opens) > 0 || !card.ComesHome() {
				return false
			}
		case ClassMoney, ClassIrreversible:
			one := len(g.Opens) == 1 && (g.OpensEveryCall(c) || g.Opens[0].look())
			steps := len(g.Opens) == 2 && c == ClassIrreversible && g.OpensClass(c) && g.SearchesAlone()
			if !one && !steps || len(g.PerAction) > 0 || !card.ComesHome() {
				return false
			}
		default:
			return false
		}
	}
	return true
}

// payAndReads is rule 4. A Card with no pay that passes it is reads
// alone, which rule 3 already covers.
func payAndReads(card Mandate, classOf func(string) string) bool {
	for _, g := range card.Grants {
		if g.Purchase != nil {
			if len(g.Opens) != 1 || !g.OpensEveryCall(ClassMoney) {
				return false
			}
			continue
		}
		if len(g.Opens) == 1 && g.OpensEveryCall(ClassIrreversible) && card.FillsToBuy(g.Action) {
			continue
		}
		if len(g.Opens) > 0 || classOf == nil || classOf(g.Action) != ClassRead {
			return false
		}
	}
	return true
}

// boundedElsewhere says whether another Card of others, read beside card,
// grants action and holds an owner's total over all items: a sum, or a
// count of action's calls (OwnerCountOf), which bounds the call as a sum
// does. Never KIFF's own ceiling, never per item, never 0.
func boundedElsewhere(card Mandate, action string, others []Mandate, now time.Time) bool {
	for _, o := range others {
		if o.ID == card.ID || !o.Active(now) || !sameReader(card, o) {
			continue
		}
		grants := false
		for _, g := range o.Grants {
			grants = grants || strings.EqualFold(g.Action, action)
		}
		if !grants {
			continue
		}
		for _, a := range o.Aggregates {
			// A total bounds the call only when it counts its action's calls.
			sum := a.Quantity.Kind == KindSum && a.Limit > 0 && !a.PerItem() && !a.Guard() && a.Quantity.CallsOf(action)
			if sum || a.OwnerCountOf(action) {
				return true
			}
		}
	}
	return false
}

// InForceByHolder groups the Cards of an account that are in force by who holds them, once, and gives for a Card those in force
// that its subject holds, itself among them, in ms's order. No other can be read beside it (sameReader, and Active), so whoever
// reads many Cards beside each other gives each its own few, where every Card beside every other grows with the square of what
// the account ever had.
func InForceByHolder(ms []Mandate, now time.Time) func(card Mandate) []Mandate {
	held := map[string][]Mandate{}
	for _, m := range ms {
		if !m.Active(now) {
			continue
		}
		for i, h := range m.HolderList() {
			if !slices.Contains(m.HolderList()[:i], h) {
				held[h] = append(held[h], m)
			}
		}
	}
	return func(card Mandate) []Mandate { return held[card.Subject] }
}

// SameReader is sameReader, for the Cards a reader of lines reads together:
// one predicate, whoever asks.
func SameReader(card, o Mandate) bool { return sameReader(card, o) }

// sameReader says whether o is read beside card on a call: held by card's
// subject, in the same tenant, domain and environment.
func sameReader(card, o Mandate) bool {
	if o.TenantID != card.TenantID || !o.HeldBy(card.Subject) {
		return false
	}
	if card.DomainID != "" || o.DomainID != "" {
		if o.DomainID != card.DomainID {
			return false
		}
	} else if !strings.EqualFold(o.Domain, card.Domain) {
		return false
	}
	return strings.EqualFold(o.Environment, card.Environment)
}
