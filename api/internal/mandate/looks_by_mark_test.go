package mandate

import (
	"strings"
	"testing"
	"time"
)

// Invariant: a look that a Card names by its app's mark goes as a look, for that very tool, and never by a count once it isn't that one
// Category: authority
// Attack: the tool changed after the yes, its mark was taken away, or a call carries a sum, and the Card's name or its count lets it go
// Refused: each asks its owner, whatever the Card counts; and so does a Card signed before, that names nothing
func TestALookThatACardNames(t *testing.T) {
	now := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	look := Grant{Action: "log", Kind: ClassRead, KindFrom: "app", SaidOf: saidOfThis}
	of := func(g Grant, more ...Aggregate) Mandate {
		return heldCard("a", OnExceedOwner, append([]Aggregate{KIFFGuard()}, more...), g)
	}
	before := of(Grant{Action: "log", Opens: []Opening{{Class: ClassIrreversible}}})
	beside := before
	beside.ID = "b"
	twenty, changed := countOf(20, WindowCalendarDay), "sha256:"+strings.Repeat("b2", 32)
	for name, c := range map[string]struct {
		cards []Mandate
		class string
		of    string
		looks bool
	}{
		"named":                        {[]Mandate{of(look)}, ClassIrreversible, saidOfThis, true},
		"named, with a count beside":   {[]Mandate{of(look, twenty)}, ClassIrreversible, saidOfThis, true},
		"the tool changed":             {[]Mandate{of(look, twenty)}, ClassIrreversible, changed, false},
		"the call carries a sum":       {[]Mandate{of(look, twenty)}, ClassIrreversible, "", false},
		"money, by what it carries":    {[]Mandate{of(look, twenty)}, ClassMoney, "", false},
		"a Card signed before":         {[]Mandate{before}, ClassIrreversible, saidOfThis, false},
		"another Card doesn't name it": {[]Mandate{of(look), beside}, ClassIrreversible, saidOfThis, false},
	} {
		for _, floor := range []string{ClassRead, ClassWrite, ClassIrreversible} { // whatever the gateway says a kind could do
			req := Request{K4: true, Subject: "rae", Domain: "gateway", Action: "log", Class: c.class, ClassFloor: floor, SaidOf: c.of}
			k := KindClass(c.cards, req, now)
			if (k == ClassRead) != c.looks {
				t.Errorf("%s, floor %s: decided as %s, want a look: %v", name, floor, k, c.looks)
			}
			if k == ClassRead {
				continue
			}
			req.Class, req.OwnerAsk, req.OwnerAskUnlessCounted = k, "each_call", true
			if !Opened(c.cards[0], req) || CardsAnswer(c.cards, req, now).OwnerAsk == "" {
				t.Errorf("%s, floor %s: it doesn't ask (as %s)", name, floor, k)
			}
		}
	}
	if (Mandate{Grants: []Grant{look}}).Grants[0].OpensClass(ClassDelete) {
		t.Error("a look's Card opens a delete")
	}
	for name, g := range map[string]Grant{
		"a read a person said":  {Action: "log", Kind: ClassRead, KindFrom: "person", SaidOf: saidOfThis},
		"a read from a guess":   {Action: "log", Kind: ClassRead, KindFrom: "guess", SaidOf: saidOfThis},
		"a change from the app": {Action: "log", Kind: ClassWrite, KindFrom: "app", SaidOf: saidOfThis},
		"a look of no tool":     {Action: "log", Kind: ClassRead, KindFrom: "app"},
	} {
		if saidOfValid(g) || KindValid(g.Kind, g.KindFrom) && g.Kind == ClassRead && g.KindFrom == "app" {
			t.Errorf("%s stands on a Card", name)
		}
	}
	if !saidOfValid(look) {
		t.Error("a look by its app's mark can't be signed")
	}
	was := of(Grant{Action: "log"})
	if ws := Widens(&was, of(look)); len(ws) != 1 {
		t.Errorf("a Card that comes to name it: %v", ws)
	}
}
