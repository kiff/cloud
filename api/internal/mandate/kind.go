package mandate

import (
	"encoding/hex"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
)

// ClassRead and ClassWrite are the two classes K4 lets through ungated, as
// the contract lists them.
const (
	ClassRead  = contract.ClassRead
	ClassWrite = contract.ClassWrite
)

// KindValid says whether k may stand as a grant's Kind, signed from from
// (KindFrom): write, irreversible or delete, and a read only when the person
// signed it. A read nothing but the person says is never signed (reads come
// from the tables), and money is never the person's to set or lower. A
// person's read lowers nothing by itself: the gateway's floor allows it only
// where the tool's vendor marks it read-only and no rule knows its verb, and
// even there KIFF decides the call as irreversible, answered only by a Card
// that opened it and holds a count (handlers.classInto).
func KindValid(k, from string) bool {
	return k == ClassWrite || k == ClassIrreversible || k == ClassDelete || (k == ClassRead && from == "person")
}

// KindFromValid says whether f may stand as a grant's KindFrom.
func KindFromValid(f string) bool {
	switch f {
	case "", "reviewed", "app", "guess", "person":
		return true
	}
	return false
}

// worseClass is the stricter of two classes; an unknown class is the
// strictest there is, so nothing unread lowers a call.
func worseClass(a, b string) string {
	if !contract.KnownClass(a) {
		return a
	}
	if contract.ClassRank(b) > contract.ClassRank(a) {
		return b
	}
	return a
}

// KindClass is the class a call is decided by once the owner's signed kinds
// are read: for each Card in force that covers the call, its grant's Kind
// for the action floored at what the gateway read from its tables now
// (Request.ClassFloor), or the gateway's class when the grant signed none;
// and the strictest of those over every covering Card. A floor the gateway
// didn't send is the class itself, so nothing is lowered. With no covering
// Card it's the gateway's class.
func KindClass(ms []Mandate, req Request, now time.Time) string {
	floor := req.ClassFloor
	// A floor the contract doesn't list is kept: it is the strictest there
	// is, so the Card's kind floored at it reads as that floor, never lower.
	// A class it doesn't list is its own floor, so nothing reads below it.
	if floor == "" || !contract.KnownClass(req.Class) || (contract.KnownClass(floor) && ClassRank(floor) > ClassRank(req.Class)) {
		floor = req.Class
	}
	out, found := "", false
	for _, m := range ms {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		c := req.Class
		if k := m.kindFor(req.Action, req.EntityState); k != "" {
			switch {
			case m.saysOf(req.Action, req.EntityState, req.SaidOf):
				c = k // their whole word on this very tool, where nothing else says more
			case slices.ContainsFunc(m.grantsFor(req.Action, req.EntityState), Grant.LooksByMark):
				// The Card named a look, and this tool isn't that one any more, or this call carries more: it's of its own class.
			default:
				c = worseClass(k, floor)
			}
		}
		if !found {
			out, found = c, true
			continue
		}
		out = worseClass(out, c)
	}
	if !found {
		return req.Class
	}
	return out
}

// saysOf says whether each grant of m for action signs its owner's whole word on the tool whose digest of is (Grant.SaidOf), or names it
// as a look by its app's mark. A digest where no Card may carry one says nothing (saidOfValid), however it came to be there.
func (m Mandate) saysOf(action, entityState, of string) bool {
	gs := m.grantsFor(action, entityState)
	return of != "" && len(gs) > 0 && !slices.ContainsFunc(gs, func(g Grant) bool { return g.SaidOf != of || !saidOfValid(g) })
}

// LooksByMark says whether g names its tool as a look by its app's own mark, of the very tool that was read (Grant.SaidOf). Its calls go
// as looks do; one the mark doesn't speak for, since the tool changed or the call carries a sum, asks (Opened, CountedOpening).
func (g Grant) LooksByMark() bool { return g.Kind == ClassRead && g.SaidOf != "" }

// saidOfValid says whether g's SaidOf may stand on it: a digest, beside a kind of write that the person said, or a read that the app's
// own mark says and the yes to the Card confirms.
func saidOfValid(g Grant) bool {
	hash, ok := strings.CutPrefix(g.SaidOf, "sha256:")
	_, err := hex.DecodeString(hash)
	return ok && err == nil && len(hash) == 64 && (g.Kind == ClassWrite && g.KindFrom == "person" || g.Kind == ClassRead && g.KindFrom == "app")
}

// StopsEveryTry says whether m counts each try of every call it lets through, whoever's count it is: what stops a taf that loops.
func (m Mandate) StopsEveryTry() bool {
	return slices.ContainsFunc(m.Aggregates, func(a Aggregate) bool {
		return a.Quantity.Kind == KindCount && a.Quantity.Per == "" && a.Quantity.AllCalls() && measureOf(a) == MeasureAttempts
	})
}

// kindFor is the strictest Kind m's grants for action sign, or "" when
// any grant for it signs none: that grant reads KIFF's class.
func (m Mandate) kindFor(action, entityState string) string {
	out := ""
	for _, g := range m.grantsFor(action, entityState) {
		k := strings.TrimSpace(g.Kind)
		if k == "" {
			return ""
		}
		if out == "" {
			out = k
			continue
		}
		out = worseClass(out, k)
	}
	return out
}

// ClassRank is how strict class is, from read (0) to money (4); an unknown
// class ranks above money (contract.ClassRank).
func ClassRank(class string) int { return contract.ClassRank(class) }
