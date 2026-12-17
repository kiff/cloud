package mandate_test

import (
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

var actionsNow = time.Date(2026, 12, 17, 12, 0, 0, 0, time.UTC)

// actionsCard is a Card granting a lookup, a purchase and a refund, with
// the totals given, refusing past them.
func actionsCard(aggs ...mandate.Aggregate) mandate.Mandate {
	return mandate.Mandate{ID: "c", TenantID: "t", Subject: "agent://a", Domain: "gateway", OnExceed: mandate.OnExceedRefuse,
		ValidFrom: actionsNow.Add(-time.Hour), ValidUntil: actionsNow.Add(time.Hour),
		Grants:     []mandate.Grant{{Action: "lookup"}, {Action: "purchase"}, {Action: "refund"}},
		Aggregates: aggs}
}

func count(limit int64, actions ...string) mandate.Aggregate {
	return mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Actions: actions}, Limit: limit, Window: mandate.WindowCalendarDay}
}

var actionSpecs = []domain.ActionSpec{{Name: "lookup"}, {Name: "purchase", Parameters: []domain.ParameterSpec{{Name: "amount", Type: "integer"}}}, {Name: "refund"}}

// Invariant: a total for some actions counts only their calls, under its own ledger key, and never stands for a Card-wide count, hold or money bound
// Category: authority
// Attack: a purchase count spent on the Card's lookups (a figure the person didn't agree to); a count of 0 for purchases read as holding every call, so the Card's words say lookups wait while they run; a scoped total sharing the Card-wide total's usage
// Refused: the draw skips other actions' calls; the key names the actions; the Card-wide predicates (CountsCallsOf(""), HoldsCallsOf(""), OwnerTotalOn for another action) are false for it; validation refuses an action the Card doesn't grant, a guard for some actions, and a per-action limit for some actions
func TestATotalForSomeActionsCountsOnlyTheirCalls(t *testing.T) {
	purchases := mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"purchase"}}
	card := actionsCard(mandate.Aggregate{Quantity: purchases, Limit: 1, Window: mandate.WindowCalendarDay})
	full := mandate.UsageFunc(func(_ string, q mandate.Quantity, _ time.Time) (int64, error) {
		if q.Key() != "count for purchase" {
			t.Errorf("drawn under key %q", q.Key())
		}
		return 1, nil // the day's one purchase is used
	})
	for action, want := range map[string]mandate.Outcome{"lookup": mandate.OutcomeWithinLimit, "PURCHASE": mandate.OutcomeLimitReached} {
		d, err := mandate.Evaluate([]mandate.Mandate{card}, mandate.Request{Subject: "agent://a", Domain: "gateway", Action: action}, full, actionsNow)
		if err != nil || d.Outcome != want {
			t.Errorf("%s: %s %v, want %s", action, d.Outcome, err, want)
		}
	}
	if k := (mandate.Quantity{Kind: mandate.KindCount}).Key(); k == purchases.Key() {
		t.Error("a total for purchases shares the Card-wide total's key")
	}
	if !purchases.Same(mandate.Quantity{Kind: mandate.KindCount, Actions: []string{"purchase"}}) || purchases.Same(mandate.Quantity{Kind: mandate.KindCount}) {
		t.Error("Same reads the actions wrong")
	}

	zero := mandate.Aggregate{Quantity: purchases, Limit: 0, Window: mandate.WindowCalendarDay}
	five := mandate.Aggregate{Quantity: purchases, Limit: 5, Window: mandate.WindowCalendarDay}
	sum := mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount", Actions: []string{"purchase"}}, Limit: 500, Window: mandate.WindowCalendarDay}
	if zero.HoldsCallsOf("") || zero.HoldsCallsOf("lookup") || five.CountsCallsOf("") || five.OwnerCountOf("lookup") || sum.OwnerTotalOn("lookup", "amount") || sum.OwnerTotalOn("", "amount") {
		t.Error("a total for some actions read as the Card's, or as another action's")
	}
	if !zero.HoldsCallsOf("purchase") || !five.OwnerCountOf("purchase") || !sum.OwnerTotalOn("purchase", "amount") {
		t.Error("a total for purchases doesn't stand for a purchase's calls")
	}

	ok := card
	ok.Aggregates = append(ok.Aggregates, sum)
	if err := mandate.Validate(ok, actionSpecs); err != nil {
		t.Errorf("a sum for purchase, which declares amount, is refused: %v", err)
	}
	for name, bad := range map[string]func(*mandate.Mandate){
		"an action not granted": func(m *mandate.Mandate) {
			m.Aggregates[0].Quantity.Actions = []string{"cancel"}
		},
		"KIFF's ceiling for some actions": func(m *mandate.Mandate) {
			g := mandate.KIFFGuard()
			g.Quantity.Actions = []string{"purchase"}
			m.Aggregates = []mandate.Aggregate{g}
		},
		"a per-action limit for some actions": func(m *mandate.Mandate) {
			m.Grants[1].PerAction = []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount", Actions: []string{"purchase"}}, Max: 5}}
		},
		"an action listed twice":         func(m *mandate.Mandate) { m.Aggregates[0].Quantity.Actions = []string{"purchase", "purchase"} },
		"an action listed in two cases":  func(m *mandate.Mandate) { m.Aggregates[0].Quantity.Actions = []string{"purchase", "Purchase"} },
		"an action in another case":      func(m *mandate.Mandate) { m.Aggregates[0].Quantity.Actions = []string{"PURCHASE"} },
		"a blank action":                 func(m *mandate.Mandate) { m.Aggregates[0].Quantity.Actions = []string{""} },
		"a padded action":                func(m *mandate.Mandate) { m.Aggregates[0].Quantity.Actions = []string{" purchase"} },
		"the grant it lists is gone":     func(m *mandate.Mandate) { m.Grants = m.Grants[:1] },
		"the grant it lists is replaced": func(m *mandate.Mandate) { m.Grants[1].Action = "cancel" },
	} {
		m := card
		m.Grants = append([]mandate.Grant(nil), card.Grants...)
		m.Aggregates = append([]mandate.Aggregate(nil), card.Aggregates...)
		bad(&m)
		if err := mandate.Validate(m, actionSpecs); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// Invariant: no actions, nil or empty, is one total of every call, stored and keyed as the Card's total always was
// Category: authority
// Attack: an empty list read as "no action counts", so a Card-wide total stops counting; or an empty list keyed apart from the Card's total, so its usage starts again at 0
// Refused: nil and empty read the same by AllCalls, Key, Same and the stored JSON
func TestNoActionsIsATotalOfEveryCall(t *testing.T) {
	none, empty := mandate.Quantity{Kind: mandate.KindCount}, mandate.Quantity{Kind: mandate.KindCount, Actions: []string{}}
	if !none.AllCalls() || !empty.AllCalls() || none.Key() != empty.Key() || none.Key() != "count" || !none.Same(empty) {
		t.Errorf("nil %q and empty %q read apart", none.Key(), empty.Key())
	}
	a, _ := json.Marshal(none)
	b, _ := json.Marshal(empty)
	if string(a) != string(b) || strings.Contains(string(a), "Actions") {
		t.Errorf("stored apart: %s, %s", a, b)
	}
	for _, action := range []string{"lookup", "purchase"} {
		if !count(5).CountsCallsOf(action) || !count(0).HoldsCallsOf(action) {
			t.Errorf("an empty list doesn't count %s", action)
		}
	}
	if !count(5).CountsCallsOf("") || !count(0).HoldsCallsOf("") {
		t.Error("an empty list isn't the Card's total")
	}
}

// Invariant: a listed action's call meets every total that counts it, and the tightest holds it
// Category: authority
// Attack: a Card-wide 5 a day beside a purchase total of 10 a day, and the larger figure lets a 6th purchase run
// Refused: the 6th purchase reaches the Card-wide total; a lookup is not drawn on the purchase total
func TestEveryTotalCountingACallBoundsIt(t *testing.T) {
	card := actionsCard(count(5), count(10, "purchase"))
	used := map[string]int64{"count": 5, "count for purchase": 5}
	usage := mandate.UsageFunc(func(_ string, q mandate.Quantity, _ time.Time) (int64, error) { return used[q.Key()], nil })
	d, err := mandate.Evaluate([]mandate.Mandate{card}, mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "purchase"}, usage, actionsNow)
	if err != nil || d.Outcome != mandate.OutcomeLimitReached {
		t.Fatalf("the 6th purchase: %s %v", d.Outcome, err)
	}
	used["count"] = 4
	d, _ = mandate.Evaluate([]mandate.Mandate{card}, mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "purchase"}, usage, actionsNow)
	if d.Outcome != mandate.OutcomeWithinLimit {
		t.Errorf("within both: %s", d.Outcome)
	}
	used["count for purchase"] = 10
	d, _ = mandate.Evaluate([]mandate.Mandate{card}, mandate.Request{Subject: "agent://a", Domain: "gateway", Action: "lookup"}, usage, actionsNow)
	if d.Outcome != mandate.OutcomeWithinLimit {
		t.Errorf("a lookup met the purchase total: %s", d.Outcome)
	}
}

// Invariant: an irreversible call runs on its own only within an owner's count of its own calls; a count for other actions never answers it
// Category: authority
// Attack: a refund count of 3 a day lets every irreversible purchase run unasked
// Refused: CountedOpening is false for a purchase under a count for refunds, and true for a refund under it
func TestACountForOtherActionsAnswersNoIrreversibleCall(t *testing.T) {
	card := actionsCard(count(3, "refund"))
	for i := range card.Grants {
		card.Grants[i].Opens = []mandate.Opening{{Class: mandate.ClassIrreversible}}
	}
	for action, want := range map[string]bool{"purchase": false, "lookup": false, "refund": true} {
		req := mandate.Request{Subject: "agent://a", Domain: "gateway", Action: action, Class: mandate.ClassIrreversible, K4: true}
		if got := mandate.CountedOpening([]mandate.Mandate{card}, req, actionsNow); got != want {
			t.Errorf("%s: counted %v, want %v", action, got, want)
		}
	}
}
