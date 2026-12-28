package mandate

import (
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
)

var saidOfThis = "sha256:" + strings.Repeat("a1", 32)

// Invariant: a tool nobody reviewed goes by itself, with no number, once its owner said that it only changes something and that
// nobody else sees what it does, and for that very tool alone
// Category: authority
// Attack: the word is taken for a tool that has changed since, for a call that carries a sum (the gateway names no tool then), or from one
// Card where another that covers the call says nothing
// Refused: the call is one with the tool's digest as it is now, signed on every covering Card; any other asks as it did
func TestTheOwnersWholeWordOnATool(t *testing.T) {
	now := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	of := func(g Grant) Mandate {
		return heldCard("a", OnExceedOwner, []Aggregate{KIFFGuard()}, g)
	}
	said := Grant{Action: "log", Kind: ClassWrite, KindFrom: "person", SaidOf: saidOfThis}
	kind := Grant{Action: "log", Kind: ClassWrite, KindFrom: "person"}
	plain := Grant{Action: "log"}
	beside := of(plain)
	beside.ID = "b"
	for name, c := range map[string]struct {
		cards []Mandate
		floor string // as the gateway sends it: a verb nobody knows keeps the class
		of    string
		goes  bool
	}{
		"said, a verb nobody knows":          {[]Mandate{of(said)}, ClassIrreversible, saidOfThis, true},
		"said, a change nothing proves":      {[]Mandate{of(said)}, ClassWrite, saidOfThis, true},
		"the tool changed since":             {[]Mandate{of(said)}, ClassIrreversible, "sha256:" + strings.Repeat("b2", 32), false},
		"the tool changed, a known verb":     {[]Mandate{of(said)}, ClassWrite, "sha256:" + strings.Repeat("b2", 32), false},
		"the call says more than they can":   {[]Mandate{of(said)}, ClassIrreversible, "", false},
		"the same, a known verb":             {[]Mandate{of(said)}, ClassWrite, "", false},
		"their kind alone":                   {[]Mandate{of(kind)}, ClassWrite, saidOfThis, false},
		"nothing said":                       {[]Mandate{of(plain)}, ClassIrreversible, saidOfThis, false},
		"another Card says nothing":          {[]Mandate{of(said), beside}, ClassIrreversible, saidOfThis, false},
		"another says nothing, a known verb": {[]Mandate{of(said), beside}, ClassWrite, saidOfThis, false},
	} {
		req := Request{K4: true, Subject: "rae", Domain: "gateway", Action: "log", Class: ClassIrreversible, ClassFloor: c.floor, SaidOf: c.of}
		k := KindClass(c.cards, req, now)
		req.ReachUnsaid = k == ClassWrite
		req.Class = k
		if goes := k == ClassWrite && CardsAnswer(c.cards, req, now).OwnerAsk == ""; goes != c.goes {
			t.Errorf("%s: goes by itself %v, want %v (decided as %s)", name, goes, c.goes, k)
		}
	}
	// An address the call reaches holds it whatever was said.
	req := Request{K4: true, Subject: "rae", Domain: "gateway", Action: "log", Class: ClassWrite, SaidOf: saidOfThis, ReachUnsaid: true, ReachesUnbound: true}
	if CardsAnswer([]Mandate{of(said)}, req, now).OwnerAsk == "" {
		t.Error("a call that reaches somebody nothing binds goes by its owner's word")
	}
}

// Invariant: what an owner says of a tool stands on a Card only as their own kind of write, of a tool named by its digest, with a count
// of every try beside it
// Category: authority
// Attack: the word is signed with no stop, on another kind, from a guess, or of no tool
// Refused: no such Card is one; KIFF adds its stop to one that has none, whatever else it counts; and a Card that comes to say it says more
func TestTheOwnersWholeWordOnACard(t *testing.T) {
	now := time.Date(2026, 3, 2, 10, 0, 0, 0, time.UTC)
	good := Grant{Action: "log", Kind: ClassWrite, KindFrom: "person", SaidOf: saidOfThis}
	with := func(f func(*Grant)) Grant { g := good; f(&g); return g }
	for name, c := range map[string]struct {
		g  Grant
		ok bool
	}{
		"as it's signed":     {good, true},
		"another kind":       {with(func(g *Grant) { g.Kind = ClassIrreversible }), false},
		"no kind":            {with(func(g *Grant) { g.Kind = "" }), false},
		"a guess":            {with(func(g *Grant) { g.KindFrom = "guess" }), false},
		"of no tool":         {with(func(g *Grant) { g.SaidOf = "yes" }), false},
		"a digest cut short": {with(func(g *Grant) { g.SaidOf = saidOfThis[:60] }), false},
	} {
		if saidOfValid(c.g) != c.ok {
			t.Errorf("%s: valid %v, want %v", name, !c.ok, c.ok)
		}
	}
	specs := []domain.ActionSpec{{Name: "log", Parameters: []domain.ParameterSpec{{Name: "amount", Type: "integer"}}}, {Name: "mail", Parameters: []domain.ParameterSpec{{Name: "amount", Type: "integer"}}}}
	done := countOf(3, WindowCalendarDay)
	done.Measure = MeasureEffects
	some := countOf(3, WindowCalendarDay)
	some.Quantity.Actions = []string{"mail"}
	for name, c := range map[string]struct {
		totals []Aggregate
		stops  bool
	}{
		"nothing": {nil, false}, "three done a day": {[]Aggregate{done}, false}, "a count of another tool": {[]Aggregate{some}, false}, "a sum": {[]Aggregate{sumOf(100, WindowCalendarDay)}, false},
		"KIFF's stop": {[]Aggregate{KIFFGuard()}, true}, "twenty tries a day": {[]Aggregate{countOf(20, WindowCalendarDay)}, true},
	} {
		m := heldCard("a", OnExceedOwner, c.totals, good, Grant{Action: "mail"})
		if m.StopsEveryTry() != c.stops || NeedsGuard(m, nil, nil, now) == c.stops {
			t.Errorf("%s: stops every try %v, and KIFF adds its stop: %v", name, m.StopsEveryTry(), NeedsGuard(m, nil, nil, now))
		}
		// A Card with no such count is never signed: nothing would stop a taf that loops on a tool nobody reviewed.
		err := Validate(m, specs)
		if (err == nil) != c.stops || err != nil && len(c.totals) > 0 && !strings.Contains(err.Error(), "a count of every try") {
			t.Errorf("%s: signed %v, want %v: %v", name, err == nil, c.stops, err)
		}
	}
	before := heldCard("a", OnExceedOwner, []Aggregate{KIFFGuard()}, with(func(g *Grant) { g.SaidOf = "" }))
	after := heldCard("a", OnExceedOwner, []Aggregate{KIFFGuard()}, good)
	if ws := Widens(&before, after); len(ws) != 1 {
		t.Errorf("a Card that comes to say it: %v", ws)
	}
	if ws := Widens(&after, before); len(ws) != 0 {
		t.Errorf("a Card that says it no longer: %v", ws)
	}
	if ws, sure := WidensTogether("rae", []Mandate{before}, []Mandate{after}, now); !sure || len(ws) == 0 {
		t.Errorf("of all its holder may do, a tool that goes by their word now: %v, sure %v", ws, sure)
	}
	if ws, sure := WidensTogether("rae", []Mandate{after}, []Mandate{before}, now); !sure || len(ws) != 0 {
		t.Errorf("of all its holder may do, one that asks again: %v, sure %v", ws, sure)
	}
}

// Invariant: the owner's whole word counts beside a kind of write alone, though a Card with another got past its own check
// Category: authority
// Attack: a digest stands beside a kind of delete, of money or none, on a Card that came to be there without KIFF's validation
// Refused: it says nothing there, and says it beside a write
func TestTheWholeWordCountsBesideAWriteAlone(t *testing.T) {
	for kind, want := range map[string]bool{ClassWrite: true, ClassDelete: false, ClassMoney: false, ClassIrreversible: false, ClassRead: false, "": false} {
		m := heldCard("a", OnExceedOwner, []Aggregate{KIFFGuard()}, Grant{Action: "log", Kind: kind, KindFrom: "person", SaidOf: saidOfThis})
		if got := m.saysOf("log", "", saidOfThis); got != want {
			t.Errorf("beside a kind of %q it counts: %v, want %v", kind, got, want)
		}
	}
	for from, want := range map[string]bool{"app": true, "person": false, "": false} { // a look is its app's word, and nobody else's
		m := heldCard("a", OnExceedOwner, []Aggregate{KIFFGuard()}, Grant{Action: "log", Kind: ClassRead, KindFrom: from, SaidOf: saidOfThis})
		if got := m.saysOf("log", "", saidOfThis); got != want {
			t.Errorf("a look by the word of %q counts: %v, want %v", from, got, want)
		}
	}
}
