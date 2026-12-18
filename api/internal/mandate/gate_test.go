package mandate_test

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: the predicates a Card's terms are read by say what the decision and the served gate need, each pinned case by case
// Category: authority
// Attack: a predicate widened in one place (a guard read as the owner's, a sum on any number read as the amount, a count of 0 in any window read as asking every call) so the gate or the decision reads a Card more loosely than signed
// Refused: each case below holds; HoldsCallsOf keeps the calendar day the draft lines have always read; a count of 0 per item stops the calls of an action that declares its item, and where the declares are unread it is only one that may
func TestThePredicateSetReadsCardsAsSigned(t *testing.T) {
	sum := func(p string) mandate.Quantity { return mandate.Quantity{Kind: mandate.KindSum, Parameter: p} }
	count := mandate.Quantity{Kind: mandate.KindCount}
	day := mandate.WindowCalendarDay
	owner := mandate.Aggregate{Quantity: count, Limit: 5, Window: day}
	guard := mandate.Aggregate{Quantity: count, Limit: mandate.GuardLimit, Window: day, Origin: mandate.OriginGuard}
	perItem := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "invoice"}, Limit: 1, Window: mandate.WindowLifetime}
	zeroDay := mandate.Aggregate{Quantity: count, Limit: 0, Window: day}
	zeroHour := mandate.Aggregate{Quantity: count, Limit: 0, Window: mandate.WindowRollingHour}
	zeroPer := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "Invoice"}, Limit: 0, Window: mandate.WindowLifetime}
	none := map[string]bool{}
	amountDay := mandate.Aggregate{Quantity: sum("amount_cents"), Limit: 5000, Window: day}
	feeDay := mandate.Aggregate{Quantity: sum("fee_cents"), Limit: 5000, Window: day}

	for name, c := range map[string]struct{ got, want bool }{
		"a sum on the amount":          {sum("amount_cents").OnAmount("AMOUNT_CENTS"), true},
		"a sum on a fee":               {sum("fee_cents").OnAmount("amount_cents"), false},
		"no amount argument":           {sum("amount_cents").OnAmount(""), false},
		"no parameter, no argument":    {sum("").OnAmount(""), false},
		"a count isn't on the amount":  {count.OnAmount("amount_cents"), false},
		"the owner's count counts":     {owner.CountsCallsOf("") && owner.OwnerCountOf(""), true},
		"the guard counts":             {guard.CountsCallsOf(""), true},
		"the guard isn't the owner's":  {guard.OwnerCountOf("") || guard.OwnerTotalOn("", "amount_cents"), false},
		"per item counts no calls":     {perItem.CountsCallsOf("") || perItem.OwnerTotalOn("", "amount_cents"), false},
		"a count of 0 counts no calls": {zeroDay.CountsCallsOf("") || zeroDay.OwnerTotalOn("", "amount_cents"), false},
		"a day sum on the amount":      {amountDay.OwnerTotalOn("", "amount_cents"), true},
		"a day sum on a fee":           {feeDay.OwnerTotalOn("", "amount_cents"), false},
		"0 a calendar day holds":       {zeroDay.HoldsCallsOf(""), true},
		"0 in a rolling hour":          {zeroHour.HoldsCallsOf(""), false},
		"0 in a rolling hour stops":    {zeroHour.StopsCallsOf("", nil), true},
		"0 per another action":         {mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "invoice", Actions: []string{"refund"}}, Limit: 0}.StopsPerItemOf("lookup"), false},
		"0 a calendar day stops":       {zeroDay.StopsCallsOf("", none), true},
		"0 per item, declared, stops":  {zeroPer.StopsCallsOf("", map[string]bool{"invoice": true}), true},
		"0 per item, undeclared":       {zeroPer.StopsCallsOf("", map[string]bool{"customer": true}), false},
		"0 per item, declares none":    {zeroPer.StopsCallsOf("", none), false},
		"0 per item, unread":           {zeroPer.StopsCallsOf("", nil), false},
		"0 per item may stop":          {zeroPer.StopsPerItemOf("") && !zeroDay.StopsPerItemOf("") && !owner.StopsPerItemOf(""), true},
		"5 a day stops nothing":        {owner.StopsCallsOf("", nil), false},
		"0 per item holds no call":     {mandate.Aggregate{Quantity: zeroPer.Quantity, Limit: 0, Window: day}.HoldsCallsOf(""), false},
		"5 a day holds nothing":        {owner.HoldsCallsOf(""), false},
	} {
		if c.got != c.want {
			t.Errorf("%s: %v, want %v", name, c.got, c.want)
		}
	}

	g := mandate.Grant{Action: "refund", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: true}, {Class: mandate.ClassIrreversible, Argument: "livemode", Value: "false"}},
		PerAction: []mandate.PerActionLimit{{Quantity: sum("amount_cents"), Max: 500}}}
	for name, c := range map[string]struct{ got, want bool }{
		"opens money":                {g.OpensClass(mandate.ClassMoney), true},
		"opens irreversible, scoped": {g.OpensClass(mandate.ClassIrreversible), true},
		"scoped isn't every call":    {g.OpensEveryCall(mandate.ClassIrreversible), false},
		"money is every call":        {g.OpensEveryCall(mandate.ClassMoney), true},
		"within":                     {g.OpensWithin(), true},
		"caps the amount":            {g.CapsAmount("amount_cents"), true},
		"doesn't cap a fee":          {g.CapsAmount("fee_cents"), false},
		"without within":             {mandate.Grant{Opens: []mandate.Opening{{Class: mandate.ClassMoney}}}.OpensWithin(), false},
		"within on another class":    {mandate.Grant{Opens: []mandate.Opening{{Class: mandate.ClassDelete, Within: true}}}.OpensWithin(), false},
	} {
		if c.got != c.want {
			t.Errorf("%s: %v, want %v", name, c.got, c.want)
		}
	}

	for name, c := range map[string]struct {
		m                               mandate.Mandate
		owner, counts, onlyGuard, total bool
	}{
		"owner's count":     {mandate.Mandate{Aggregates: []mandate.Aggregate{owner}}, true, true, false, true},
		"guard only":        {mandate.Mandate{Aggregates: []mandate.Aggregate{guard}}, false, true, true, false},
		"guard and owner's": {mandate.Mandate{Aggregates: []mandate.Aggregate{guard, owner}}, true, true, false, true},
		"a fee total":       {mandate.Mandate{Aggregates: []mandate.Aggregate{feeDay}}, false, false, false, false},
		"an amount total":   {mandate.Mandate{Aggregates: []mandate.Aggregate{amountDay}}, false, false, false, true},
		"nothing":           {mandate.Mandate{}, false, false, false, false},
	} {
		if c.m.OwnerCountsFor("") != c.owner || c.m.CountsCallsOf("") != c.counts || c.m.OnlyGuardCountsFor("") != c.onlyGuard || c.m.OwnerTotalFor("", "amount_cents") != c.total {
			t.Errorf("%s: owner %v counts %v guard only %v total %v", name, c.m.OwnerCountsFor(""), c.m.CountsCallsOf(""), c.m.OnlyGuardCountsFor(""), c.m.OwnerTotalFor("", "amount_cents"))
		}
	}
}
