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

// A Card signs a kind only as write, irreversible or delete, and says where
// it came from only in the words the apps draw.
func TestAGrantsKindIsValidated(t *testing.T) {
	for _, k := range []string{"write", "irreversible", "delete"} {
		if !mandate.KindValid(k) {
			t.Errorf("%s refused", k)
		}
	}
	for _, k := range []string{"read", "money", "Write", "free"} {
		if mandate.KindValid(k) {
			t.Errorf("%s taken", k)
		}
	}
	if mandate.KindFromValid("coach") {
		t.Error("kind_from coach taken")
	}
}
