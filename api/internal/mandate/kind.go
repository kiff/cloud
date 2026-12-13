package mandate

import (
	"strings"
	"time"
)

// ClassRead and ClassWrite are the two classes K4 lets through ungated.
const (
	ClassRead  = "read"
	ClassWrite = "write"
)

// classRank orders the classes from the least to the most strict.
var classRank = map[string]int{ClassRead: 0, ClassWrite: 1, ClassIrreversible: 2, ClassDelete: 3, ClassMoney: 4}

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
	ra, okA := classRank[a]
	rb, okB := classRank[b]
	if !okA {
		return a
	}
	if !okB || rb > ra {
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
	if floor == "" || classRank[floor] > classRank[req.Class] {
		floor = req.Class
	}
	out, found := "", false
	for _, m := range ms {
		if !appliesTo(m, req) || !m.Active(now) {
			continue
		}
		c := req.Class
		if k := m.kindFor(req.Action, req.EntityState); k != "" {
			c = worseClass(k, floor)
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
// class ranks above money.
func ClassRank(class string) int {
	if r, ok := classRank[class]; ok {
		return r
	}
	return len(classRank)
}
