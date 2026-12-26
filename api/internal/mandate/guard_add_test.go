package mandate_test

import (
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: KIFF adds its own safety ceiling only to a held money Card with no total of its own, whose every action another Card read beside it bounds with an owner's total over all items, a sum or a count of that action's calls; the ceiling it adds is exactly the one validateGuard accepts, and it never answers an ask
// Category: authority
// Attack: a ceiling added where nothing else bounds the money, so a figure the owner never set reads as theirs; one added beside a sibling in another domain, for another subject or out of force; one that lets a money call run without asking
// Refused: each vector below; KIFFGuard validates; a Card holding only the ceiling still has no owner's count or total
func TestKIFFAddsItsCeilingOnlyWhereAnotherCardBoundsTheMoney(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	held := func() mandate.Mandate {
		return mandate.Mandate{ID: "held", TenantID: "t1", Subject: "agent://a", Domain: "gateway", Environment: "prod", OnExceed: mandate.OnExceedOwner,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour),
			Grants: []mandate.Grant{{Action: "refund", Opens: []mandate.Opening{{Class: mandate.ClassMoney}},
				PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Max: 500}}}}}
	}
	refused := func() mandate.Mandate {
		return mandate.Mandate{ID: "refused", TenantID: "t1", Subject: "agent://a", Domain: "gateway", Environment: "prod", OnExceed: mandate.OnExceedRefuse,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour),
			Grants:     []mandate.Grant{{Action: "REFUND", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}}},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: 5000, Window: mandate.WindowCalendarDay}}}
	}
	for name, c := range map[string]struct {
		card   func(*mandate.Mandate)
		others func(*mandate.Mandate)
		want   bool
	}{
		"a sibling bounds the money": {nil, nil, true},
		"the Card refuses past it":   {func(m *mandate.Mandate) { m.OnExceed = mandate.OnExceedRefuse }, nil, false},
		"the Card has a total": {func(m *mandate.Mandate) {
			m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}}
		}, nil, false},
		"the Card opens no money":            {func(m *mandate.Mandate) { m.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassIrreversible}} }, nil, false},
		"another action unbounded":           {func(m *mandate.Mandate) { m.Grants = append(m.Grants, mandate.Grant{Action: "payout"}) }, nil, false},
		"the sibling in another domain":      {nil, func(o *mandate.Mandate) { o.Domain = "orders" }, false},
		"the sibling for another subject":    {nil, func(o *mandate.Mandate) { o.Subject = "agent://b" }, false},
		"the sibling in another tenant":      {nil, func(o *mandate.Mandate) { o.TenantID = "t2" }, false},
		"the sibling in another environment": {nil, func(o *mandate.Mandate) { o.Environment = "test" }, false},
		"the sibling out of force":           {nil, func(o *mandate.Mandate) { o.ValidUntil = now.Add(-time.Minute) }, false},
		"the sibling's total per item":       {nil, func(o *mandate.Mandate) { o.Aggregates[0].Quantity.Per = "customer" }, false},
		// A count of the action's calls bounds the call as a sum does: the owner's own rule (tafs builds this pair for money).
		"the sibling's total a count of the calls": {nil, func(o *mandate.Mandate) { o.Aggregates[0].Quantity = mandate.Quantity{Kind: mandate.KindCount} }, true},
		"the sibling's count per item": {nil, func(o *mandate.Mandate) {
			o.Aggregates[0].Quantity = mandate.Quantity{Kind: mandate.KindCount, Per: "customer"}
		}, false},
		"the sibling's count of 0": {nil, func(o *mandate.Mandate) {
			o.Aggregates[0] = mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay}
		}, false},
		"the sibling's count for another action": {nil, func(o *mandate.Mandate) {
			o.Grants = append(o.Grants, mandate.Grant{Action: "payout"})
			o.Aggregates[0].Quantity = mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"payout"}}
		}, false},
		"the sibling's total of 0":        {nil, func(o *mandate.Mandate) { o.Aggregates[0].Limit = 0 }, false},
		"the sibling's only total KIFF's": {nil, func(o *mandate.Mandate) { o.Aggregates = []mandate.Aggregate{mandate.KIFFGuard()} }, false},
		"no sibling":                      {nil, func(o *mandate.Mandate) { o.Grants[0].Action = "charge" }, false},
		// A total for some actions bounds only theirs: one for payouts never bounds a refund.
		"the sibling's total for another action": {nil, func(o *mandate.Mandate) {
			o.Grants = append(o.Grants, mandate.Grant{Action: "payout"})
			o.Aggregates[0].Quantity.Actions = []string{"payout"}
		}, false},
		"the sibling's total for this action": {nil, func(o *mandate.Mandate) {
			o.Grants = append(o.Grants, mandate.Grant{Action: "payout"})
			o.Aggregates[0].Quantity.Actions = []string{"REFUND"}
		}, true},
	} {
		m, o := held(), refused()
		if c.card != nil {
			c.card(&m)
		}
		if c.others != nil {
			c.others(&o)
		}
		if got := mandate.NeedsGuard(m, []mandate.Mandate{m, o}, nil, now); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// The ceiling KIFF adds is the one KIFF accepts, and it answers nothing.
	m := held()
	m.Aggregates = []mandate.Aggregate{mandate.KIFFGuard()}
	if err := mandate.Validate(m, []domain.ActionSpec{{Name: "refund", Parameters: []domain.ParameterSpec{{Name: "amount_cents", Type: "integer"}}}}); err != nil {
		t.Errorf("KIFF's own ceiling doesn't validate: %v", err)
	}
	if m.OwnerCountsFor("") || m.OwnerTotalFor("", "amount_cents") || !m.OnlyGuardCountsFor("") {
		t.Errorf("KIFF's ceiling reads as the owner's: counts %v total %v", m.OwnerCountsFor(""), m.OwnerTotalFor("", "amount_cents"))
	}
}

// Invariant: KIFF adds its ceiling to a Card of money lookups alone and to a Card of reads alone, and to nothing that resembles them but isn't
// Category: authority
// Attack: a ceiling added to a Card that caps its money, opens another class, or covers a write, where the owner set the figures, so KIFF's count reads beside or for theirs
// Refused: each vector below
func TestKIFFAddsItsCeilingToLookupsAndReadsAlone(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	classes := map[string]string{"get_balance": "money", "list_payments": "money", "list_orders": "read", "get_order": "read", "update_order": "write",
		"browse_checkout_describe": "read", "browse_pay": "money"}
	classOf := func(a string) string { return classes[a] }
	card := func(on string, gs ...mandate.Grant) mandate.Mandate {
		return mandate.Mandate{ID: "c", TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: on, Grants: gs,
			ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour)}
	}
	money := []mandate.Opening{{Class: mandate.ClassMoney}}
	rule := &mandate.PurchaseRule{Mode: mandate.PurchaseWithinLimits, Currency: "EUR", PerPurchase: 500, PerDay: 1500, PerDayCount: 3, Categories: []string{"stationery"}}
	pay := mandate.Grant{Action: "browse_pay", Opens: money, Purchase: rule}
	describe := mandate.Grant{Action: "browse_checkout_describe"}
	for name, c := range map[string]struct {
		m    mandate.Mandate
		want bool
	}{
		"lookups, held":                   {card(mandate.OnExceedOwner, mandate.Grant{Action: "get_balance", Opens: money}, mandate.Grant{Action: "list_payments", Opens: money}), true},
		"lookups, refused":                {card(mandate.OnExceedRefuse, mandate.Grant{Action: "get_balance", Opens: money}), false},
		"a lookup with a cap":             {card(mandate.OnExceedOwner, mandate.Grant{Action: "get_balance", Opens: money, PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 5}}}), false},
		"a lookup scoped":                 {card(mandate.OnExceedOwner, mandate.Grant{Action: "get_balance", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Argument: "livemode", Value: "false"}}}), false},
		"a lookup opening two":            {card(mandate.OnExceedOwner, mandate.Grant{Action: "get_balance", Opens: []mandate.Opening{{Class: mandate.ClassMoney}, {Class: mandate.ClassDelete}}}), false},
		"reads, refused":                  {card(mandate.OnExceedRefuse, mandate.Grant{Action: "list_orders"}, mandate.Grant{Action: "get_order"}), true},
		"reads, held":                     {card(mandate.OnExceedOwner, mandate.Grant{Action: "list_orders"}), true},
		"reads with a write":              {card(mandate.OnExceedRefuse, mandate.Grant{Action: "list_orders"}, mandate.Grant{Action: "update_order"}), false},
		"a read opening something":        {card(mandate.OnExceedRefuse, mandate.Grant{Action: "list_orders", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}), false},
		"a read KIFF has no class for":    {card(mandate.OnExceedRefuse, mandate.Grant{Action: "unclassed"}), false},
		"a money read":                    {card(mandate.OnExceedRefuse, mandate.Grant{Action: "get_balance"}), false},
		"a pay and its describe, held":    {card(mandate.OnExceedOwner, describe, pay), true},
		"a pay and its describe, refused": {card(mandate.OnExceedRefuse, describe, pay), true},
		"a pay alone, refused":            {card(mandate.OnExceedRefuse, pay), true},
		"a pay with its page tool":        {card(mandate.OnExceedOwner, pay, mandate.Grant{Action: "browse_act", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}), true},
		"a pay with another's page tool":  {card(mandate.OnExceedOwner, pay, mandate.Grant{Action: "browse_act_q1q1", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}), false},
		"a pay beside a write":            {card(mandate.OnExceedRefuse, pay, mandate.Grant{Action: "update_order"}), false},
		"a pay beside a read that opens":  {card(mandate.OnExceedRefuse, pay, mandate.Grant{Action: "list_orders", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}), false},
		"a pay opening for one value":     {card(mandate.OnExceedRefuse, describe, mandate.Grant{Action: "browse_pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Argument: "livemode", Value: "false"}}, Purchase: rule}), false},
		"a pay opening delete too":        {card(mandate.OnExceedRefuse, describe, mandate.Grant{Action: "browse_pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}, {Class: mandate.ClassDelete}}, Purchase: rule}), false},
		"a money grant that doesn't buy":  {card(mandate.OnExceedRefuse, describe, mandate.Grant{Action: "browse_pay", Opens: money}), false},
	} {
		if got := mandate.NeedsGuard(c.m, nil, classOf, now); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// A Card that holds any total of its own gets none, whatever its grants.
	reads := card(mandate.OnExceedRefuse, mandate.Grant{Action: "list_orders"})
	reads.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 50, Window: mandate.WindowCalendarDay}}
	if mandate.NeedsGuard(reads, nil, classOf, now) {
		t.Error("a Card with the owner's count got KIFF's ceiling")
	}
}

// Invariant: a Card KIFF gave its ceiling still asks on every call it asked on before: the ceiling bounds nothing the owner didn't
// Category: authority
// Attack: KIFF's 10,000 a day read as the owner's count or total, so a money lookup on a rule-2 Card, or an irreversible read, runs alone
// Refused: with the ceiling present, BoundedMoney and CountedOpening are false for its calls; a read-only tool KIFF classes irreversible gets no ceiling by rule 3
func TestKIFFsCeilingAnswersNoAsk(t *testing.T) {
	now := time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)
	lookups := mandate.Mandate{ID: "c", TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedOwner,
		ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour),
		Grants:     []mandate.Grant{{Action: "get_balance", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}}},
		Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}}
	money := mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "get_balance", Class: mandate.ClassMoney, AmountArg: "amount",
		Parameters: map[string]int64{"amount": 1}}
	if mandate.BoundedMoney([]mandate.Mandate{lookups}, money, now) {
		t.Error("a money lookup runs alone on KIFF's ceiling")
	}
	// The same with a per-call cap on the amount: the ceiling is still no total of the owner's.
	capped := lookups
	capped.Grants = []mandate.Grant{{Action: "get_balance", Opens: []mandate.Opening{{Class: mandate.ClassMoney, Within: true}},
		PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 500}}}}
	if mandate.BoundedMoney([]mandate.Mandate{capped}, money, now) {
		t.Error("a capped money call runs alone on KIFF's ceiling")
	}
	reads := lookups
	reads.Grants = []mandate.Grant{{Action: "get_file", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}}
	if mandate.CountedOpening([]mandate.Mandate{reads}, mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "get_file", Class: mandate.ClassIrreversible}, now) {
		t.Error("an irreversible call runs alone on KIFF's ceiling")
	}
	// A read-only tool KIFF classes irreversible (a link it hands out) gets no ceiling by rule 3.
	card := mandate.Mandate{ID: "r", TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedRefuse,
		ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Grants: []mandate.Grant{{Action: "get_file"}}}
	if mandate.NeedsGuard(card, nil, func(string) string { return mandate.ClassIrreversible }, now) {
		t.Error("a read KIFF classes irreversible got KIFF's ceiling by rule 3")
	}
}
