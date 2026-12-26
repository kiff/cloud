package handlers

import (
	"context"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// A hold tells the agent which limit its call went over, in the words
// the owner reads on the hold: an amount in its Card's unit, else KIFF's
// own reason.
func TestAHoldSaysWhichLimitTheCallWentOver(t *testing.T) {
	ctx := context.Background()
	amount := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}
	store := mandate.NewMemoryStore()
	if err := store.Issue(ctx, mandate.Mandate{ID: "mdt-refunds", TenantID: "t1", Subject: "refund-agent",
		Grants:     []mandate.Grant{{Action: "refund", PerAction: []mandate.PerActionLimit{{Quantity: amount, Max: 10000}}}},
		Aggregates: []mandate.Aggregate{{Quantity: amount, Limit: 25000, Window: mandate.WindowCalendarDay}},
	}, "test"); err != nil {
		t.Fatal(err)
	}
	spec := domain.Spec{Actions: []domain.ActionSpec{{Name: "refund",
		Parameters: []domain.ParameterSpec{{Name: "amount_cents", Type: "int", Unit: "USD", Scale: 2}}}}}
	breaches := []mandate.Breach{
		{MandateID: "mdt-refunds", Outcome: mandate.OutcomePerActionExceeded, Quantity: amount, Limit: 10000, Draw: 15000, Reason: "sum(amount_cents) of 15000 exceeds 10000"},
		{MandateID: "mdt-refunds", Outcome: mandate.OutcomeLimitReached, Quantity: amount, Limit: 25000, Used: 22000, Draw: 4000, Reason: "sum(amount_cents) would reach 26000 of 25000"},
		{MandateID: "mdt-refunds", Outcome: mandate.OutcomeResourceOutside, Resource: "order", Value: "T-9", Reason: `order "T-9" is not one this Card covers`},
		{MandateID: "mdt-gone", Outcome: mandate.OutcomeLimitReached, Quantity: amount, Limit: 1, Draw: 2, Reason: "sum(amount_cents) would reach 2 of 1"},
		{MandateID: "mdt-asks", Outcome: mandate.OutcomeLimitReached, Quantity: mandate.Quantity{Kind: mandate.KindCount}, Window: mandate.WindowCalendarDay, Draw: 1, Reason: "count would reach 1 of 0"},
		{MandateID: "mdt-tens", Outcome: mandate.OutcomeLimitReached, Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Used: 10, Draw: 1, Reason: "count would reach 11 of 10"},
	}
	h := &ProposalsHandler{mandates: mandate.NewAuthorizer(store, nil, nil)}
	got := h.heldWhy(ctx, "t1", spec, breaches)
	want := []string{
		"150.00 USD is above the 100.00 USD limit for one call",
		"40.00 USD would go over the 250.00 USD limit: 220.00 USD is used",
		`order "T-9" is not one this Card covers`,
		"sum(amount_cents) would reach 2 of 1",
		"its Card asks the owner before each call",
		"count would reach 11 of 10",
	}
	if !slices.Equal(got, want) {
		t.Errorf("why = %q\nwant  %q", got, want)
	}

	// Cards that can't be read: KIFF's own reasons, never nothing.
	h = &ProposalsHandler{mandates: coversOnly{}}
	if got := h.heldWhy(ctx, "t1", spec, breaches[:1]); !slices.Equal(got, []string{breaches[0].Reason}) {
		t.Errorf("without Cards, why = %q", got)
	}
}

// Invariant: a call that a Card refuses is told its money as one that waits is, and the owner reads the same figures
// Category: truth of what's said
// Attack: a Card of 410 euros a day with 120 used is asked for 305 more, and refuses: its agent is told "limit 41000" and passes that on
// Refused: the agent is told 410.00 EUR, 120.00 EUR and 305.00 EUR, by the refusal, by the hold and by a trial on a Card nobody has
// signed; the bare count stays in the decision
func TestARefusalSaysItsMoneyAsAHoldDoes(t *testing.T) {
	ctx := context.Background()
	amount := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}
	card := func(id, per string) mandate.Mandate {
		q := amount
		q.Per = per
		return mandate.Mandate{ID: id, TenantID: "t1", Subject: "deposits", Grants: []mandate.Grant{{Action: "take"}},
			Aggregates: []mandate.Aggregate{{Quantity: q, Limit: 41000, Window: mandate.WindowCalendarDay}}}
	}
	store := mandate.NewMemoryStore()
	for _, m := range []mandate.Mandate{card("mdt-day", ""), card("mdt-each", "job")} {
		if err := store.Issue(ctx, m, "test"); err != nil {
			t.Fatal(err)
		}
	}
	spec := domain.Spec{Actions: []domain.ActionSpec{{Name: "take", Parameters: []domain.ParameterSpec{{Name: "amount_cents", Type: "int", Unit: "EUR", Scale: 2}}}}}
	h := &ProposalsHandler{mandates: mandate.NewAuthorizer(store, nil, nil)}
	const bare = "sum(amount_cents) limit 41000 per calendar_day reached: 12000 used, this action draws 30500"
	const said = "305.00 EUR would go over the 410.00 EUR limit: 120.00 EUR is used"
	over := func(id string) mandate.Decision {
		return mandate.Decision{Outcome: mandate.OutcomeLimitReached, MandateID: id, Quantity: amount, Limit: 41000, Used: 12000, Draw: 30500, Reason: bare}
	}
	each := over("mdt-each")
	each.Quantity.Per = "job"
	below := over("mdt-day")
	below.Draw = -5
	calls := over("mdt-day")
	calls.Quantity = mandate.Quantity{Kind: mandate.KindCount}
	for name, c := range map[string]struct {
		got, want string
	}{
		"refused":                                {h.refusedWhy(ctx, "t1", spec, over("mdt-day")), said},
		"held":                                   {h.heldReason(ctx, "t1", spec, mandate.Decision{Reason: bare, Breaches: []mandate.Breach{{MandateID: "mdt-day", Outcome: mandate.OutcomeLimitReached, Quantity: amount, Limit: 41000, Used: 12000, Draw: 30500, Reason: bare}}}), said},
		"held, with no limit named":              {h.heldReason(ctx, "t1", spec, mandate.Decision{Reason: "it can't be undone"}), "it can't be undone"},
		"a total for each job":                   {h.refusedWhy(ctx, "t1", spec, each), said + ", for this job"},
		"on a Card nobody knows":                 {h.refusedWhy(ctx, "t1", spec, over("mdt-new")), bare},
		"on a Card nobody signed yet, a trial's": {h.refusedWhy(ctx, "t1", spec, over("mdt-new"), card("mdt-new", "")), said},
		"an amount below zero":                   {h.refusedWhy(ctx, "t1", spec, below), bare},
		"a count of calls":                       {h.refusedWhy(ctx, "t1", spec, calls), bare},
		"in a unit nobody knows":                 {h.refusedWhy(ctx, "t1", domain.Spec{}, over("mdt-day")), bare},
	} {
		if c.got != c.want {
			t.Errorf("%s: %q, want %q", name, c.got, c.want)
		}
	}
	// As its owner reads the same limit, in their own language.
	view := breachView(mandate.Breach{MandateID: "mdt-day", Outcome: mandate.OutcomeLimitReached, Quantity: amount, Limit: 41000, Used: 12000, Draw: 30500, Reason: bare})
	for _, figure := range []string{"410,00 EUR", "120,00 EUR", "305,00 EUR"} {
		if got := reasonInUnit(view, "EUR", 2, langES); !strings.Contains(got, figure) {
			t.Errorf("in Spanish %q, want %s in it", got, figure)
		}
	}
}

// coversOnly is a mandate gate that can't list Cards.
type coversOnly struct{}

func (coversOnly) Authorize(context.Context, string, string, mandate.Request) (mandate.Decision, error) {
	return mandate.Decision{}, nil
}

func (coversOnly) Covers(context.Context, string, mandate.Request) (bool, error) { return true, nil }
