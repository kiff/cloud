package pages

import (
	"context"
	"html"
	"strings"
	"testing"
	"time"

	"github.com/a-h/templ"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/words"
)

func TestSplitExceptionsOrdersWaitingOldestFirst(t *testing.T) {
	t0 := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	r1, r2 := t0.Add(5*time.Hour), t0.Add(9*time.Hour)
	es := []apiclient.CardException{
		{ID: "new", Status: "held", CreatedAt: t0.Add(2 * time.Hour)},
		{ID: "a", Status: "rejected", CreatedAt: t0, ResolvedAt: &r1},
		{ID: "old", Status: "held", CreatedAt: t0},
		{ID: "b", Status: "consumed", CreatedAt: t0, ResolvedAt: &r2},
	}
	held, answered := SplitExceptions(es, 1)
	if len(held) != 2 || held[0].ID != "old" || held[1].ID != "new" {
		t.Fatalf("held %+v", held)
	}
	if len(answered) != 1 || answered[0].ID != "b" {
		t.Fatalf("answered %+v", answered)
	}
}

func TestHeldForCardMatchesAnyBreach(t *testing.T) {
	es := []apiclient.CardException{
		{ID: "1", Status: "held", Breaches: []apiclient.CardBreach{{MandateID: "a"}, {MandateID: "b"}}},
		{ID: "2", Status: "approved", Breaches: []apiclient.CardBreach{{MandateID: "b"}}},
		{ID: "3", Status: "held", Breaches: []apiclient.CardBreach{{MandateID: "c"}}},
	}
	got := HeldForCard(es, "b")
	if len(got) != 1 || got[0].ID != "1" {
		t.Fatalf("got %+v", got)
	}
}

func TestBreachWording(t *testing.T) {
	per := apiclient.CardBreach{MandateID: "card-refunds", Outcome: "per_action_exceeded", Quantity: "sum(amount_cents)", Limit: 50000, Draw: 150000}
	total := apiclient.CardBreach{MandateID: "card-day", Outcome: "limit_reached", Quantity: "count", Limit: 10, Used: 10, Draw: 1}
	if per.Over() != 100000 || total.Over() != 1 {
		t.Fatalf("over %d %d", per.Over(), total.Over())
	}
	if got := breachAllows(total); got != "10 in its window, 0 left" {
		t.Errorf("total allows %q", got)
	}
	e := apiclient.CardException{Subject: "refund-agent", Action: "REFUND_ORDER", Breaches: []apiclient.CardBreach{per, total}}
	if got := ExceptionSummary(e); got != "refund-agent wants to REFUND_ORDER "+exceptionAmount(e)+", outside card-refunds, card-day" {
		t.Errorf("summary %q", got)
	}
	if outsideCardsLine(1) == outsideCardsLine(2) {
		t.Error("plural")
	}
}

// the cards-for-any-agent design: an expired hold reads as expired
// with its reason, and a held one says when it stops waiting.
func TestExpiredHoldWording(t *testing.T) {
	exp := apiclient.CardException{Status: "expired", Reason: "not answered before the hold expired"}
	if exceptionStatusLabel(exp) != "Expired" || !strings.HasPrefix(exceptionReasonLabel(exp.Reason), "Expired: nobody answered") {
		t.Fatalf("expired: %q / %q", exceptionStatusLabel(exp), exceptionReasonLabel(exp.Reason))
	}
	at := time.Date(2026, 10, 1, 12, 10, 0, 0, time.UTC)
	held := apiclient.CardException{ID: "exc-1", Status: "held", ExpiresAt: &at}
	if answerByLabel(held, time.UTC) != "1 Oct 12:10 UTC" || answerByLabel(apiclient.CardException{Status: "held"}, time.UTC) != "" {
		t.Fatalf("answer by: %q", answerByLabel(held, time.UTC))
	}
	var b strings.Builder
	if err := needsYouItem(held, false, nil).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "Answer by 1 Oct 12:10 UTC.") {
		t.Fatalf("held item lacks its deadline: %s", b.String())
	}
	// In the account's time zone, so it doesn't read as past.
	b.Reset()
	if err := needsYouItem(held, true, nil).Render(components.WithTimeZone(context.Background(), "Europe/Paris"), &b); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(b.String(), "Answer by 1 Oct 14:10 CEST.") || strings.Contains(b.String(), " UTC") {
		t.Fatalf("deadline not in the account's zone: %s", b.String())
	}
}

// Past KIFF's own ceiling on calls a day, no yes helps and neither does the
// Card: both screens say it's KIFF's limit and offer only a refusal. A total
// of the owner's takes a yes, and offers extra room, on both.
func TestPastKIFFsOwnLimitOnlyARefusalIsOffered(t *testing.T) {
	yes, no := true, false
	held := func(can *bool, b apiclient.CardBreach) apiclient.CardException {
		b.MandateID = "card-a"
		return apiclient.CardException{ID: "exc_1", Status: "held", CanApproveOnce: can, Breaches: []apiclient.CardBreach{b}}
	}
	total := apiclient.CardBreach{Outcome: "limit_reached", Quantity: "count", Limit: 10000}
	ceiling := total
	ceiling.Origin = "guard"
	line := words.HeldIn("en").PastKIFFsLimit
	for name, c := range map[string]struct {
		e     apiclient.CardException
		kiffs bool
	}{
		"KIFF's ceiling":     {held(&no, ceiling), true},
		"the owner's total":  {held(&yes, total), false},
		"a total, no yes":    {held(&no, total), false},
		"no limit in a unit": {held(&no, apiclient.CardBreach{Outcome: "unit_mismatch"}), false},
	} {
		screens := map[string]templ.Component{"the list": needsYouItem(c.e, true, nil),
			"the call's screen": heldScreenCall(HeldScreenView{Lang: "en", W: words.HeldIn("en"), E: &c.e}, c.e)}
		for where, screen := range screens {
			var b strings.Builder
			if err := screen.Render(context.Background(), &b); err != nil {
				t.Fatal(err)
			}
			out := html.UnescapeString(b.String())
			if strings.Contains(out, line) != c.kiffs {
				t.Errorf("%s, %s: says it's KIFF's limit %v, want %v", name, where, !c.kiffs, c.kiffs)
			}
			if c.kiffs && (strings.Contains(out, "extra-room") || strings.Contains(out, "change-card") || strings.Contains(out, "approve-once")) {
				t.Errorf("%s, %s: offers what can't let it through", name, where)
			}
			if !strings.Contains(out, "/reject") {
				t.Errorf("%s, %s: no way to refuse", name, where)
			}
		}
	}
	for name, change := range map[string]func(*apiclient.CardException){
		"room unreadable":  func(e *apiclient.CardException) { e.RoomUnavailable = true },
		"approved no room": func(e *apiclient.CardException) { e.Status = "approved_no_room" },
	} {
		e := held(&no, ceiling)
		change(&e)
		if pastKIFFsLimit(e) {
			t.Errorf("%s: said to be KIFF's limit", name)
		}
	}
}

// A call on a resource outside the Card reads as such, not as an amount
// over a limit.
func TestBreachLineNamesTheResource(t *testing.T) {
	b := apiclient.CardBreach{MandateID: "card-a", Outcome: "resource_not_on_card", Resource: "order_id", Value: "ord_9"}
	if got := breachLine(b); got != "order_id ord_9 is not one this Card applies to" {
		t.Errorf("breachLine = %q", got)
	}
	if got := breachAllows(b); got != "this action only for the order_id values it lists" {
		t.Errorf("breachAllows = %q", got)
	}
	b.Value = ""
	if got := breachLine(b); !strings.HasPrefix(got, "No order_id named") {
		t.Errorf("breachLine with no value = %q", got)
	}
	e := apiclient.CardException{Status: "held", Breaches: []apiclient.CardBreach{b}}
	if !e.MayApproveOnce() {
		t.Error("a resource breach can be approved once")
	}
}

func TestCardResourcesLabel(t *testing.T) {
	m := apiclient.Mandate{Grants: []apiclient.MandateGrant{{Action: "refund_order",
		Resources: &apiclient.MandateResources{Parameter: "order_id", Values: []string{"ord_1", "ord_2"}}}, {Action: "get_order"}}}
	if got := cardResourcesLabel(m); got != "order_id ord_1, ord_2" {
		t.Errorf("label = %q", got)
	}
	if cardResourcesLabel(apiclient.Mandate{Grants: []apiclient.MandateGrant{{Action: "x"}}}) != "" {
		t.Error("an unscoped Card has no label")
	}
}

func TestCardNextStepsLabel(t *testing.T) {
	m := apiclient.Mandate{Grants: []apiclient.MandateGrant{
		{Action: "refund_order", NextSteps: []string{"return_first", "proof_first"}},
		{Action: "issue_credit", NextSteps: []string{"return_first"}},
	}}
	if got := cardNextStepsLabel(m); got != "Return first, Proof first" {
		t.Fatalf("label = %q", got)
	}
	if cardNextStepsLabel(apiclient.Mandate{Grants: []apiclient.MandateGrant{{Action: "x"}}}) != "" {
		t.Fatal("a Card without next steps has no label")
	}
}
