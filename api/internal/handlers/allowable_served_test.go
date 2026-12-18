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
// its own facts about the hold: each of its breaches is one a change to the
// Card can lift, and it isn't a purchase, a sealed fill, Coach's install or a
// Card's unit count. One function, served on every held call, so no app keeps
// its own copy of the rule. Each answer that isn't allowable says why.
func TestAHeldCallSaysWhetherItCanBeAllowedFromNowOnAndWhyNot(t *testing.T) {
	now := time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC)
	later := now.Add(time.Hour)
	over := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomePerActionExceeded, Limit: 500, Draw: 900}
	held := func(id string, breaches ...mandate.Breach) mandate.Exception {
		if len(breaches) == 0 {
			breaches = []mandate.Breach{over}
		}
		return mandate.Exception{ID: "exc_" + id, TenantID: "t1", ProposalID: "prp_" + id, Status: mandate.ExceptionHeld, Breaches: breaches, ExpiresAt: &later}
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
	total := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomeLimitReached, Limit: 5, Used: 5, Draw: 1}
	outside := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomeResourceOutside, Resource: "customer", Value: "cus_9"}
	uncovered := mandate.Breach{MandateID: "mnd_1", Outcome: mandate.OutcomeNotCovered}
	answered, install, unit, asks := held("done"), held("install"), held("unit"), held("asks")
	asks.Request.OwnerAsk = "money"
	counted := held("counted")
	counted.Request.OwnerAsk, counted.Request.OwnerAskUnlessCounted = "money", true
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
		ok, why, _ := heldAllowable(context.Background(), "t1", c.e, now, only)
		if ok != (c.why == "") || why != c.why {
			t.Errorf("%s: allowable %v, why %q; want why %q", c.name, ok, why, c.why)
		}
	}
	if ok, why, _ := heldAllowable(context.Background(), "t2", held("ok"), now, only); ok || why != allowableNotHeld {
		t.Errorf("another account's hold: allowable %v, why %q", ok, why)
	}
	// With no way to tell a hold only the phone answers, none is allowable.
	if ok, why, _ := heldAllowable(context.Background(), "t1", held("ok"), now, nil); ok || why != allowableUnchecked {
		t.Errorf("no phone-only check: allowable %v, why %q", ok, why)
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
