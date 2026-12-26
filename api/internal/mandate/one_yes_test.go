package mandate

import "testing"

// Invariant: a yes to a held call passes the very total its owner was shown, and no other
// Category: money and sends
// Attack: the owner says yes to a call past one total, and the same yes is read as one to another: the week's for the day's, a
// money total for a count, one item's for another's, another Card's; or a yes to a Card that holds no limit in the call's unit
// Refused: each differs in one field from the total shown, and still waits; a Card with no limit in the unit takes no yes
func TestAYesPassesNoOtherTotalThanTheOneShown(t *testing.T) {
	shown := Breach{MandateID: "card-day", Outcome: OutcomeLimitReached, Quantity: Quantity{Kind: KindSum, Parameter: "amount"},
		Window: WindowCalendarDay, Measure: MeasureEffects, Resource: "invoice", Value: "in_1", Limit: 13_500, Used: 12_000, Draw: 9_000}
	if unwaivedCumulative([]Breach{shown}, []Breach{shown}) {
		t.Fatal("the total shown isn't passed by the yes to it")
	}
	for name, change := range map[string]func(*Breach){
		"another window":   func(b *Breach) { b.Window = WindowRollingWeek },
		"another measure":  func(b *Breach) { b.Measure = MeasureAttempts },
		"another quantity": func(b *Breach) { b.Quantity = Quantity{Kind: KindCount} },
		"another argument": func(b *Breach) { b.Resource = "customer" },
		"another item":     func(b *Breach) { b.Value = "in_2" },
		"another Card":     func(b *Breach) { b.MandateID = "card-week" },
		"a lower limit":    func(b *Breach) { b.Limit-- },
		"KIFF's ceiling":   func(b *Breach) { b.Origin = OriginGuard },
	} {
		now := shown
		change(&now)
		if !unwaivedCumulative([]Breach{now}, []Breach{shown}) {
			t.Errorf("%s: passed by a yes to the total shown", name)
		}
		if !unwaivedCumulative([]Breach{shown, now}, []Breach{shown}) {
			t.Errorf("%s, beside the total shown: passed by the yes to that one", name)
		}
	}
	unit := Exception{Kind: KindCardUnit, Breaches: []Breach{shown}}
	if unit.CanApproveOnce() {
		t.Error("a Card with no limit in the call's unit takes a yes")
	}
	unit.Kind = ""
	if !unit.CanApproveOnce() {
		t.Error("the same breach on a Card that has one takes none")
	}
}
