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

// Whether a computer may ask its phone to approve a held call once is KIFF's
// to say, by the rule an approve-once ask is checked against: one function, so
// an app never offers an ask KIFF refuses, and no app keeps its own copy of the
// rule. Each answer that isn't askable says why.
func TestAHeldCallSaysWhetherItCanBeAskedOfAPhoneAndWhyNot(t *testing.T) {
	now := time.Date(2026, 12, 16, 12, 0, 0, 0, time.UTC)
	later, before := now.Add(time.Hour), now.Add(-time.Minute)
	once := []mandate.Breach{{MandateID: "mnd_1", Outcome: mandate.OutcomePerActionExceeded, Limit: 500, Draw: 900}}
	held := func(id string) mandate.Exception {
		return mandate.Exception{ID: "exc_" + id, TenantID: "t1", ProposalID: "prp_" + id, Status: mandate.ExceptionHeld, Breaches: once, ExpiresAt: &later}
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
	answered, past, day, install := held("done"), held("past"), held("day"), held("install")
	answered.Status = mandate.ExceptionApproved
	past.ExpiresAt = &before
	day.Breaches = []mandate.Breach{{MandateID: "mnd_1", Outcome: mandate.OutcomeLimitReached, Limit: 5, Used: 5, Draw: 1}}
	guard := held("guard")
	guard.Breaches = []mandate.Breach{{MandateID: "mnd_1", Outcome: mandate.OutcomeLimitReached, Limit: 10_000, Used: 10_000, Draw: 1, Origin: mandate.OriginGuard}}
	install.Action = installAction
	for _, c := range []struct {
		name string
		e    mandate.Exception
		why  string // "": askable
	}{
		{"a held call", held("ok"), ""},
		{"a hold already answered", answered, askableNotHeld},
		{"a hold past its time", past, askableExpired},
		{"a hold past a day's total", day, ""},
		{"a hold at KIFF's own ceiling", guard, askableNotOnce},
		{"a purchase", held("purchase"), askablePhoneOnly},
		{"a sealed fill", held("sealed"), askablePhoneOnly},
		{"a held version, no phone that draws one", install, askableInstall},
		{"a hold KIFF can't check", held("unread"), askableUnchecked},
	} {
		ok, why, _ := heldAskable(context.Background(), "t1", c.e, now, only, func() bool { return false })
		if ok != (c.why == "") || why != c.why {
			t.Errorf("%s: askable %v, why %q; want why %q", c.name, ok, why, c.why)
		}
	}
	if ok, why, _ := heldAskable(context.Background(), "t2", held("ok"), now, only, func() bool { return true }); ok || why != askableNotHeld {
		t.Errorf("another account's hold: askable %v, why %q", ok, why)
	}
	// A held version is asked of a phone that draws one, by the same rule as any hold.
	gone := install
	gone.Status = mandate.ExceptionRejected
	for why, e := range map[string]mandate.Exception{"": install, askableNotHeld: gone} {
		if ok, got, _ := heldAskable(context.Background(), "t1", e, now, only, func() bool { return true }); ok != (why == "") || got != why {
			t.Errorf("a held version, a phone that draws one: askable %v, why %q; want why %q", ok, got, why)
		}
	}
	// With no way to tell a hold only the phone answers, none is askable.
	if ok, why, _ := heldAskable(context.Background(), "t1", held("ok"), now, nil, func() bool { return true }); ok || why != askableUnchecked {
		t.Errorf("no phone-only check: askable %v, why %q", ok, why)
	}
}

// The card exceptions list and a single exception carry askable, and
// askable_reason when it isn't: what every app draws Ask your phone from.
func TestTheCardExceptionsServeWhetherEachCanBeAskedOfAPhone(t *testing.T) {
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
	read := func(path string) map[string]any {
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
	for _, path := range []string{"/v1/me/card-exceptions", "/v1/me/card-exceptions/" + d.ExceptionID} {
		if v := read(path); v["askable"] != true || v["askable_reason"] != nil {
			t.Errorf("%s, held: askable %v, reason %v", path, v["askable"], v["askable_reason"])
		}
	}
	if rr := do(t, mux, owner(), http.MethodPost, "/v1/me/card-exceptions/"+d.ExceptionID+"/reject", nil); rr.Code != http.StatusOK {
		t.Fatalf("reject: %d %s", rr.Code, rr.Body.String())
	}
	for _, path := range []string{"/v1/me/card-exceptions", "/v1/me/card-exceptions/" + d.ExceptionID} {
		if v := read(path); v["askable"] != false || v["askable_reason"] != askableNotHeld {
			t.Errorf("%s, answered: askable %v, reason %v", path, v["askable"], v["askable_reason"])
		}
	}
}
