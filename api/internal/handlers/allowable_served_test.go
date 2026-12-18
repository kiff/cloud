package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Whether a held call offers "Allow this from now on" is KIFF's to say, from
// its own facts about the hold: mandate.Allow finds a change to its Cards
// that lets it go on its own, and it isn't a purchase, a sealed fill, Coach's
// install or a Card's unit count. One function, served on every held call and
// drafted by, so no app keeps its own copy of the rule and the button never
// offers what allow-draft refuses. Each answer that isn't allowable says why.
func TestAHeldCallSaysWhetherItCanBeAllowedFromNowOnAndWhyNot(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	amount := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}
	count := mandate.Quantity{Kind: mandate.KindCount}
	perInvoice := mandate.Quantity{Kind: mandate.KindCount, Per: "invoice"}
	card := mandate.Mandate{ID: "mnd_1", TenantID: "t1", Subject: "agent://a", OnExceed: mandate.OnExceedOwner,
		Grants: []mandate.Grant{{Action: "REFUND", PerAction: []mandate.PerActionLimit{{Quantity: amount, Max: 500}, {Quantity: count, Max: 1}},
			Resources: &mandate.ResourceScope{Parameter: "customer", Values: []string{"cus_1"}}}},
		Aggregates: []mandate.Aggregate{{Quantity: amount, Limit: 5, Window: mandate.WindowCalendarDay}, {Quantity: perInvoice, Limit: 1, Window: mandate.WindowCalendarDay}}}
	shared := card
	shared.ID, shared.Holders = "mnd_shared", []string{"agent://a", "agent://b"}
	lapsed := card
	lapsed.ID, lapsed.ValidUntil = "mnd_lapsed", now.Add(-time.Hour)
	cards := []mandate.Mandate{card, shared, lapsed}

	over := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomePerActionExceeded, Quantity: amount, Limit: 500, Draw: 900}
	held := func(id string, breaches ...mandate.Breach) mandate.Exception {
		if len(breaches) == 0 {
			breaches = []mandate.Breach{over}
		}
		return mandate.Exception{ID: "exc_" + id, TenantID: "t1", ProposalID: "prp_" + id, Subject: "agent://a", Status: mandate.ExceptionHeld,
			Request: mandate.Request{Subject: "agent://a", Action: "REFUND"}, Breaches: breaches, ExpiresAt: &later}
	}
	only := phoneOnlyFunc(func(e mandate.Exception) (bool, error) {
		switch e.ProposalID {
		case "prp_purchase", "prp_sealed":
			return true, nil
		case "prp_unread":
			return false, errors.New("the held call's arguments can't be read here")
		}
		return false, nil
	})
	total := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomeLimitReached, Quantity: amount, Window: mandate.WindowCalendarDay, Limit: 5, Used: 5, Draw: 1}
	outside := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomeResourceOutside, Resource: "customer", Value: "cus_9"}
	uncovered := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomeNotCovered}
	perCallCount := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomePerActionExceeded, Quantity: count, Limit: 1, Draw: 2}
	perItem := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomeLimitReached, Quantity: perInvoice, Window: mandate.WindowCalendarDay, Limit: 1, Used: 1, Draw: 1}
	noValue := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomeResourceOutside, Resource: "customer"}
	moved := over
	moved.Limit = 400
	onShared, onLapsed, onNone := over, over, over
	onShared.MandateID, onLapsed.MandateID, onNone.MandateID = "mnd_shared", "mnd_lapsed", "mnd_gone"
	answered, install, unit, asks := held("done"), held("install"), held("unit"), held("asks")
	asks.Request.OwnerAsk = "money"
	counted := held("counted")
	counted.Request.OwnerAsk, counted.Request.OwnerAskUnlessCounted = "money", true
	trial := held("trial")
	trial.Subject = "agent://a" + mandate.TrialSuffix
	answered.Status = mandate.ExceptionApproved
	install.Action = installAction
	unit.Kind = mandate.KindCardUnit
	for _, c := range []struct {
		name string
		e    mandate.Exception
		why  string // "": allowable
	}{
		{"a per-call limit passed", held("ok"), ""},
		{"a total reached", held("total", total), ""},
		{"a value outside the Card's scope", held("outside", outside), ""},
		{"all three at once", held("three", over, total, outside), ""},
		{"a hold already answered", answered, allowableNotHeld},
		{"a hold with no breach", held("none", []mandate.Breach{}...), allowableNoBreach},
		{"one breach no Card change lifts", held("uncovered", over, uncovered), allowableNotLiftable},
		{"a per-call count passed", held("count", perCallCount), allowableNotLiftable},
		{"a per-item total reached", held("peritem", perItem), allowableNotLiftable},
		{"a scope breach with no value", held("novalue", noValue), allowableNotLiftable},
		{"a limit the Card no longer has", held("moved", moved), allowableNotLiftable},
		{"a Card held by more than one", held("shared", onShared), allowableNotLiftable},
		{"a Card no longer in force", held("lapsed", onLapsed), allowableNotLiftable},
		{"a Card KIFF doesn't hold", held("gone", onNone), allowableNotLiftable},
		{"a trial's hold", trial, allowableNotLiftable},
		{"a call that asks its owner whatever its Cards count", asks, allowableAsksEachTime},
		{"a call that asks only past what its Cards count", counted, ""},
		{"a purchase", held("purchase"), allowablePhoneOnly},
		{"a sealed fill", held("sealed"), allowablePhoneOnly},
		{"Coach's install", install, allowableInstall},
		{"a Card's unit count", unit, allowableUnit},
		{"a hold KIFF can't check", held("unread"), allowableUnchecked},
	} {
		if c.name == "a hold with no breach" {
			c.e.Breaches = nil
		}
		ok, why, _ := heldAllowable(context.Background(), "t1", c.e, now, only, cards, true)
		if ok != (c.why == "") || why != c.why {
			t.Errorf("%s: allowable %v, why %q; want why %q", c.name, ok, why, c.why)
		}
	}
	if ok, why, _ := heldAllowable(context.Background(), "t2", held("ok"), now, only, cards, true); ok || why != allowableNotHeld {
		t.Errorf("another account's hold: allowable %v, why %q", ok, why)
	}
	// With no way to tell a hold only the phone answers, or the Cards
	// unread, none is allowable.
	if ok, why, _ := heldAllowable(context.Background(), "t1", held("ok"), now, nil, cards, true); ok || why != allowableUnchecked {
		t.Errorf("no phone-only check: allowable %v, why %q", ok, why)
	}
	if ok, why, _ := heldAllowable(context.Background(), "t1", held("ok"), now, only, nil, false); ok || why != allowableUnchecked {
		t.Errorf("Cards unread: allowable %v, why %q", ok, why)
	}
}

// The card exceptions list and a single exception carry allowable, and
// allowable_reason when it isn't: what every app draws "Allow this from now
// on" from.
func TestTheCardExceptionsServeWhetherEachCanBeAllowedFromNowOn(t *testing.T) {
	mux, store := mandatesServer(t, owner())
	ctx := context.Background()
	card := mandate.Mandate{ID: "card-x", TenantID: "t1", Subject: "agent://a", OnExceed: mandate.OnExceedOwner,
		Grants: []mandate.Grant{{Action: "REFUND_INVOICE", PerAction: []mandate.PerActionLimit{{
			Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 100}}}}}
	if err := store.Issue(ctx, card, "owner"); err != nil {
		t.Fatal(err)
	}
	a := mandate.NewAuthorizer(store, nil, time.Now)
	d, err := a.Authorize(ctx, "t1", "p-1", mandate.Request{Subject: "agent://a", Action: "REFUND_INVOICE",
		Parameters: map[string]int64{"amount": 500}})
	if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("hold: %+v %v", d, err)
	}
	paths := []string{"/v1/me/card-exceptions", "/v1/me/card-exceptions/" + d.ExceptionID}
	for _, path := range paths {
		if v := readOneException(t, mux, path); v["allowable"] != true || v["allowable_reason"] != nil {
			t.Errorf("%s, held over a per-call limit: allowable %v, reason %v", path, v["allowable"], v["allowable_reason"])
		}
	}
	if rr := do(t, mux, owner(), http.MethodPost, "/v1/me/card-exceptions/"+d.ExceptionID+"/reject", nil); rr.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", rr.Code, rr.Body.String())
	}
	for _, path := range paths {
		if v := readOneException(t, mux, path); v["allowable"] != false || v["allowable_reason"] != allowableNotHeld {
			t.Errorf("%s, answered: allowable %v, reason %v", path, v["allowable"], v["allowable_reason"])
		}
	}
}

// A held call whose Card is held by more than one agent is served as not
// allowable, over the Cards KIFF read for the list and the one exception:
// mandate.Allow drafts nothing for it, so the button doesn't offer it.
func TestASharedCardsHoldIsServedAsNotAllowable(t *testing.T) {
	mux, store := mandatesServer(t, owner())
	ctx := context.Background()
	card := mandate.Mandate{ID: "card-s", TenantID: "t1", Subject: "agent://a", Holders: []string{"agent://a", "agent://b"}, OnExceed: mandate.OnExceedOwner,
		Grants: []mandate.Grant{{Action: "REFUND_INVOICE", PerAction: []mandate.PerActionLimit{{
			Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 100}}}}}
	if err := store.Issue(ctx, card, "owner"); err != nil {
		t.Fatal(err)
	}
	a := mandate.NewAuthorizer(store, nil, time.Now)
	d, err := a.Authorize(ctx, "t1", "p-1", mandate.Request{Subject: "agent://a", Action: "REFUND_INVOICE",
		Parameters: map[string]int64{"amount": 500}})
	if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
		t.Fatalf("hold: %+v %v", d, err)
	}
	for _, path := range []string{"/v1/me/card-exceptions", "/v1/me/card-exceptions/" + d.ExceptionID} {
		if v := readOneException(t, mux, path); v["allowable"] != false || v["allowable_reason"] != allowableNotLiftable {
			t.Errorf("%s, on a shared Card: allowable %v, reason %v", path, v["allowable"], v["allowable_reason"])
		}
	}
}

// readOneException reads path, the list or one exception, and gives the one
// exception it holds.
func readOneException(t *testing.T, mux *http.ServeMux, path string) map[string]any {
	t.Helper()
	rr := do(t, mux, owner(), http.MethodGet, path, nil)
	var out map[string]any
	if rr.Code != http.StatusOK || json.Unmarshal(rr.Body.Bytes(), &out) != nil {
		t.Fatalf("%s: %d %s", path, rr.Code, rr.Body.String())
	}
	if list, ok := out["exceptions"].([]any); ok {
		if len(list) != 1 {
			t.Fatalf("%s: %d exceptions", path, len(list))
		}
		out, _ = list[0].(map[string]any)
	}
	return out
}
