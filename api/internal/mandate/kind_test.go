package mandate_test

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

func kindReq(class, floor string) mandate.Request {
	r := k4Req(class, nil)
	r.ClassFloor = floor
	return r
}

func kindCard(id, kind string) mandate.Mandate {
	m := spendMandate(500000)
	m.ID = id
	m.Grants[0].Kind = kind
	return m
}

// The owner's signed kind decides a call's class, never below the floor the
// gateway read from its tables for that call; the strictest covering Card's
// wins, and a Card that signed none reads KIFF's class.
// Category: authority
// Attack: a Card signs a tool lower than its reviewed row, its row is added after signing, or a second Card covering the call signs it lower
// Refused: the call is decided at the floor or the strictest Card's kind, never lower
func TestKindClass(t *testing.T) {
	for _, c := range []struct {
		name         string
		cards        []mandate.Mandate
		class, floor string
		want         string
	}{
		{"no kind reads KIFF's class", []mandate.Mandate{kindCard("a", "")}, "irreversible", "write", "irreversible"},
		{"a guessed kind lowered one step", []mandate.Mandate{kindCard("a", "write")}, "irreversible", "write", "write"},
		{"a kind below a reviewed row", []mandate.Mandate{kindCard("a", "write")}, "irreversible", "irreversible", "irreversible"},
		{"a floor that rose after signing", []mandate.Mandate{kindCard("a", "irreversible")}, "delete", "delete", "delete"},
		{"a raised kind", []mandate.Mandate{kindCard("a", "delete")}, "write", "write", "delete"},
		{"no floor sent lowers nothing", []mandate.Mandate{kindCard("a", "write")}, "irreversible", "", "irreversible"},
		{"a floor above the class is the class", []mandate.Mandate{kindCard("a", "write")}, "write", "money", "write"},
		{"two Cards, one lower", []mandate.Mandate{kindCard("a", "write"), kindCard("b", "irreversible")}, "irreversible", "write", "irreversible"},
		{"two Cards, one with no kind", []mandate.Mandate{kindCard("a", "write"), kindCard("b", "")}, "irreversible", "write", "irreversible"},
		{"no covering Card", nil, "irreversible", "write", "irreversible"},
		{"a floor no list holds is kept as the strictest", []mandate.Mandate{kindCard("a", "read")}, "irreversible", "spend", "spend"},
		{"a class no list holds is its own floor", []mandate.Mandate{kindCard("a", "read")}, "spend", "write", "spend"},
	} {
		if got := mandate.KindClass(c.cards, kindReq(c.class, c.floor), base); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
	}
	// A Card out of force signs nothing for the call.
	old := kindCard("a", "write")
	old.ValidUntil = base.Add(-1)
	if got := mandate.KindClass([]mandate.Mandate{old}, kindReq("irreversible", "write"), base); got != "irreversible" {
		t.Errorf("an expired Card's kind: %s", got)
	}
	// Two grants for the action on one Card, one signing no kind: KIFF's
	// class, never the other grant's lower kind.
	mixed := kindCard("a", "")
	mixed.Grants = append(mixed.Grants, mandate.Grant{Action: "REFUND_INVOICE", EntityStates: []string{"PAID"}, Kind: "write"})
	if got := mandate.KindClass([]mandate.Mandate{mixed}, kindReq("irreversible", "write"), base); got != "irreversible" {
		t.Errorf("two grants on one Card, one with no kind: %s", got)
	}
	// Two grants for the action on one Card: the stricter.
	two := kindCard("a", "write")
	two.Grants = append(two.Grants, mandate.Grant{Action: "REFUND_INVOICE", Kind: "delete"})
	if got := mandate.KindClass([]mandate.Mandate{two}, kindReq("irreversible", "write"), base); got != "delete" {
		t.Errorf("two grants on one Card: %s", got)
	}
}

// A Card signs a kind as write, irreversible or delete, and as read only
// when the person signed it; it says where it came from only in the words the
// apps draw.
func TestAGrantsKindIsValidated(t *testing.T) {
	for _, from := range []string{"", "reviewed", "app", "guess", "person"} {
		for _, k := range []string{"write", "irreversible", "delete"} {
			if !mandate.KindValid(k, from) {
				t.Errorf("%s from %q refused", k, from)
			}
		}
		for _, k := range []string{"money", "Write", "free"} {
			if mandate.KindValid(k, from) {
				t.Errorf("%s from %q taken", k, from)
			}
		}
	}
	if !mandate.KindValid("read", "person") {
		t.Error("the person's read refused")
	}
	for _, from := range []string{"", "reviewed", "app", "guess", "coach"} {
		if mandate.KindValid("read", from) {
			t.Errorf("a read from %q taken: only the person signs that a tool only reads", from)
		}
	}
	if mandate.KindFromValid("coach") {
		t.Error("kind_from coach taken")
	}
}

// A kind lowered on one entity state's grant widens the Card, as KindClass
// decides that state on its own; so does a kind dropped, which reads KIFF's
// class (lower than delete for a write). Raising, or keeping, widens nothing.
// Category: authority
// Attack: a Card in force is reissued with one state's kind lowered beside a stricter state, or with its kind dropped, so the reissue needs no fingerprint
// Refused: each is listed as a widening, so it takes the approval key
func TestALoweredKindWidensTheCardStateByState(t *testing.T) {
	twoStates := func(paid, open string) mandate.Mandate {
		m := spendMandate(500000)
		m.Grants = []mandate.Grant{{Action: "REFUND_INVOICE", EntityStates: []string{"PAID"}, Kind: paid},
			{Action: "REFUND_INVOICE", EntityStates: []string{"OPEN"}, Kind: open}}
		return m
	}
	lowers := func(ws []mandate.Widening) bool {
		for _, w := range ws {
			if w.Kind == "kind" {
				return true
			}
		}
		return false
	}
	for _, c := range []struct {
		name      string
		cur, next mandate.Mandate
		widens    bool
	}{
		{"one state lowered beside a stricter one", twoStates("irreversible", "irreversible"), twoStates("write", "irreversible"), true},
		{"one state lowered beside delete", twoStates("irreversible", "delete"), twoStates("write", "delete"), true},
		{"a kind dropped", kindCard("a", "delete"), kindCard("a", ""), true},
		{"a kind signed where none was", kindCard("a", ""), kindCard("a", "write"), true},
		{"a kind raised", twoStates("write", "irreversible"), twoStates("irreversible", "irreversible"), false},
		{"the same kinds", twoStates("write", "delete"), twoStates("write", "delete"), false},
	} {
		cur := c.cur
		if got := lowers(mandate.Widens(&cur, c.next)); got != c.widens {
			t.Errorf("%s: a kind widening %v, want %v", c.name, got, c.widens)
		}
	}
	// A state dropped from the Card narrows it: no kind line.
	cur := twoStates("irreversible", "irreversible")
	next := spendMandate(500000)
	next.Grants = []mandate.Grant{{Action: "REFUND_INVOICE", EntityStates: []string{"OPEN"}, Kind: "irreversible"}}
	if lowers(mandate.Widens(&cur, next)) {
		t.Error("dropping a state's grant read as lowering its kind")
	}
}
