package mandate_test

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// Invariant: a look at somebody else's pay, ids, bank or health asks its owner until their Card opens it by what it reads, whole; then it runs, with no count
// Category: authority
// Attack: the Card opens the class whole, or by one of the two things the answer has, or by another; the call says nothing of an ask
// Refused: each of those: the call is held for its owner, and with no ask to hold it by it's refused as closed
func TestALookAtSomebodyElsesRecordRunsOnlyByItsOwnOpening(t *testing.T) {
	opened := func(os ...mandate.Opening) mandate.Mandate {
		m := spendMandate(500000)
		m.OnExceed = mandate.OnExceedOwner
		for i := range m.Grants {
			m.Grants[i].Opens = os
		}
		return m
	}
	by := func(v string) mandate.Opening {
		return mandate.Opening{Class: mandate.ClassIrreversible, Argument: contract.ClassArgAbout, Value: v}
	}
	look := func(about string) mandate.Request {
		r := k4Req(mandate.ClassIrreversible, map[string]string{contract.ClassArgAbout: about})
		r.OwnerAsk, r.OwnerAskWhy, r.OwnerAskUnlessCounted = words.OwnerAskEachCall, "it waits", true
		return r
	}
	decide := func(m mandate.Mandate, r mandate.Request) mandate.Decision {
		t.Helper()
		d, err := mandate.Trial([]mandate.Mandate{m}, r, used(0), base) // as Authorize decides, with nothing kept
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	for name, c := range map[string]struct {
		opens []mandate.Opening
		about string
		runs  bool
	}{
		"nothing opened":              {nil, "pay", false},
		"opened by what it reads":     {[]mandate.Opening{by("pay")}, "pay", true},
		"opened for both":             {[]mandate.Opening{by("pay health")}, "pay health", true},
		"pay opened, health in it":    {[]mandate.Opening{by("pay")}, "pay health", false},
		"each opened, never together": {[]mandate.Opening{by("pay"), by("health")}, "pay health", false},
		"another opened":              {[]mandate.Opening{by("bank")}, "pay", false},
		"the class whole":             {[]mandate.Opening{{Class: mandate.ClassIrreversible}}, "pay", false},
	} {
		d := decide(opened(c.opens...), look(c.about))
		if d.Allowed() != c.runs || !c.runs && d.Outcome == mandate.OutcomeCategoryClosed {
			t.Errorf("%s: %+v", name, d)
		}
	}
	bare := look("pay")
	bare.OwnerAsk, bare.OwnerAskUnlessCounted = "", false
	if d := decide(opened(), bare); d.Outcome != mandate.OutcomeCategoryClosed {
		t.Errorf("with nothing to hold it by: %+v", d)
	}
	refuses := opened()
	refuses.OnExceed = mandate.OnExceedRefuse
	if d := decide(refuses, look("pay")); d.Allowed() {
		t.Errorf("on a Card that refuses: %+v", d)
	}
	// It opens nothing else: another act that can't be undone, on the same tool, is still closed.
	if d := decide(opened(by("pay")), k4Req(mandate.ClassIrreversible, nil)); d.Outcome != mandate.OutcomeCategoryClosed {
		t.Errorf("another act: %+v", d)
	}
	// And a Card that opened the class whole says something new when it opens the look.
	whole := opened(mandate.Opening{Class: mandate.ClassIrreversible})
	if ws := mandate.Widens(&whole, opened(by("pay"))); len(ws) != 1 || ws[0].Kind != "opens" {
		t.Errorf("opening it is a widening: %+v", ws)
	}
}

// Invariant: a call that only a value from the person's records raised asks them, on a Card that opens nothing for its tool, and one yes
// is for one call
// Category: authority
// Attack: such a call is let go by a Card's count, or by nothing to hold it by; or another act of that tool goes with it
// Refused: the count answers it on no Card, with no ask it's closed, and what isn't raised by a record is closed as before
func TestAValueOfTheirsLeavingAsksWhateverTheCardOpens(t *testing.T) {
	card := func(os ...mandate.Opening) mandate.Mandate {
		m := spendMandate(500000)
		m.OnExceed = mandate.OnExceedOwner
		for i := range m.Grants {
			m.Grants[i].Opens = os
		}
		return m
	}
	leaves := k4Req(mandate.ClassIrreversible, nil)
	leaves.RecordLeaves, leaves.OwnerAsk, leaves.OwnerAskWhy = true, words.OwnerAskEachCall, "it carries a value of theirs"
	bare, plain, refuses := leaves, k4Req(mandate.ClassIrreversible, nil), card()
	bare.OwnerAsk, refuses.OnExceed = "", mandate.OnExceedRefuse
	for name, c := range map[string]struct {
		m      mandate.Mandate
		r      mandate.Request
		closed bool
	}{
		"nothing opened":             {card(), leaves, false},
		"the class opened":           {card(mandate.Opening{Class: mandate.ClassIrreversible}), leaves, false},
		"with nothing to hold it by": {card(), bare, true},
		"another act of the tool":    {card(), plain, true},
		"a Card that refuses":        {refuses, leaves, false},
	} {
		d, err := mandate.Trial([]mandate.Mandate{c.m}, c.r, used(0), base)
		if err != nil {
			t.Fatal(err)
		}
		if d.Allowed() || (d.Outcome == mandate.OutcomeCategoryClosed) != c.closed {
			t.Errorf("%s: %+v, want it closed: %v", name, d, c.closed)
		}
	}
}
