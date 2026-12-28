package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// askBreach is the breach a hold's owner ask makes on a Card (a count of 0),
// with the ask's code, as the view carries it.
func askBreach(code string) map[string]any {
	return map[string]any{"outcome": string(mandate.OutcomeLimitReached), "quantity": "count", "limit": int64(0), "used": int64(0),
		"draw": int64(1), "owner_ask": code, "reason": "every call of this tool waits for approval"}
}

// A held irreversible call no review classed (a rule's verb, "unknown is
// closed", or a write no review proves), whose amount KIFF didn't read, says
// why it waits: KIFF can't tell what it does, whether it can be undone or
// whether it moves money or gives up money. In every language KIFF writes a hold's reason in, the
// eight and the languages with the Card's lines. Anything else keeps its own
// reason: a call with an amount read, a reviewed or money call (each_call), an
// invoice's ask (said from what KIFF read of it, first), and a spent count (which
// call this would be).
func TestAnUnreviewedIrreversibleHoldSaysKIFFCantTellIfItMovesMoney(t *testing.T) {
	e := mandate.Exception{Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}
	en := wordsIn(langEN)
	for _, lang := range []string{"en", "de", "fr", "es", "it", "pt", "nl", "pl", "ko", "ar", "sl", "zh", "ka", "el"} {
		w := wordsIn(lang)
		line := w.HeldUnknownMoney
		if line == "" || !strings.Contains(line, "KIFF") || line == w.EachCallAsks || (lang != "en" && line == en.HeldUnknownMoney) {
			t.Errorf("%s: the line is %q", lang, line)
			continue
		}
		if got := heldReason(e, []map[string]any{askBreach(words.OwnerAskUnknownMoney)}, heldMoney{}, false, w); got != line {
			t.Errorf("%s: no amount read: %q, want %q", lang, got, line)
		}
		// A Card that already asks each call keeps its own breach, with no
		// code; the request's ask on another Card still says why.
		own := askBreach("")
		delete(own, "owner_ask")
		if got := heldReason(e, []map[string]any{own, askBreach(words.OwnerAskUnknownMoney)}, heldMoney{}, false, w); got != line {
			t.Errorf("%s: with a Card's own ask first: %q", lang, got)
		}
		// An amount read in a currency: KIFF knows money is involved, so the
		// hold asks as any call that asks each time.
		for _, unit := range []string{"EUR", "usd", "JPY"} {
			if got := heldReason(e, []map[string]any{askBreach(words.OwnerAskUnknownMoney)}, heldMoney{minor: 500, unit: unit, scale: 2}, true, w); got != w.EachCallAsks {
				t.Errorf("%s: an amount in %s: %q", lang, unit, got)
			}
		}
		// A bare number a Card's sum reads, a unit that isn't a currency, or
		// ISO's own "no currency": it may be a count of items, and KIFF still
		// can't tell.
		for _, unit := range []string{"", "seats", "XXX"} {
			if got := heldReason(e, []map[string]any{askBreach(words.OwnerAskUnknownMoney)}, heldMoney{minor: 4500, unit: unit}, true, w); got != line {
				t.Errorf("%s: an amount in %q: %q", lang, unit, got)
			}
		}
		// A reviewed irreversible call, or a money call: each_call, as before.
		if got := heldReason(e, []map[string]any{askBreach(words.OwnerAskEachCall)}, heldMoney{}, false, w); got != w.EachCallAsks {
			t.Errorf("%s: each_call: %q", lang, got)
		}
	}
	// An invoice's ask is said from what KIFF read of the invoice, first.
	v := map[string]string{"number": "F-1", "client": "Client A", "amount": "120.00", "currency": "EUR"}
	inv := askBreach(words.OwnerAskInvoiceFinalise)
	inv["owner_ask_values"] = v
	if got, want := heldReason(e, []map[string]any{inv, askBreach(words.OwnerAskUnknownMoney)}, heldMoney{}, false, en), en.OwnerAskText(words.OwnerAskInvoiceFinalise, v); got != want || got == en.HeldUnknownMoney {
		t.Errorf("an invoice's ask: %q, want %q", got, want)
	}
	// A spent count is named first: which call this would be.
	spent := map[string]any{"outcome": string(mandate.OutcomeLimitReached), "quantity": "count", "limit": int64(20), "used": int64(20), "draw": int64(1), "window": "calendar_day"}
	if got := heldReason(e, []map[string]any{spent, askBreach(words.OwnerAskUnknownMoney)}, heldMoney{}, false, en); got != "20 calls a day: this would be the 21st" {
		t.Errorf("a spent count: %q", got)
	}
}

// The same through the owner's API, in their language: the hold's reason_text
// and its breach's reason say KIFF can't tell whether it moves money when no
// amount was read, and say each call asks when one was.
func TestAnUnreviewedIrreversibleHoldReadsSoThroughTheAPI(t *testing.T) {
	at := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	store := mandate.NewMemoryStore()
	store.SetClock(func() time.Time { return at })
	count := mandate.Quantity{Kind: mandate.KindCount}
	if err := store.Issue(context.Background(), mandate.Mandate{ID: "mdt-u", TenantID: "t1", Subject: "claude",
		Grants:     []mandate.Grant{{Action: "send_note"}, {Action: "refund"}},
		Aggregates: []mandate.Aggregate{{Quantity: count, Limit: 10, Window: mandate.WindowCalendarDay}}}, "tester"); err != nil {
		t.Fatalf("seed card: %v", err)
	}
	expires := at.Add(10 * time.Minute)
	why := ownerAskLine(words.OwnerAskUnknownMoney)
	hold := func(id, action, dom string, params map[string]int64) {
		t.Helper()
		if err := store.SaveException(context.Background(), mandate.Exception{
			ID: id, TenantID: "t1", Subject: "claude", ProposalID: "p-" + id, Action: action, CreatedAt: at, ExpiresAt: &expires,
			Request: mandate.Request{Domain: dom, Parameters: params, K4: true, Class: mandate.ClassIrreversible,
				OwnerAsk: words.OwnerAskUnknownMoney, OwnerAskWhy: why},
			Status:   mandate.ExceptionHeld,
			Breaches: []mandate.Breach{{MandateID: "mdt-u", Outcome: mandate.OutcomeLimitReached, Quantity: count, Limit: 0, Draw: 1, Reason: why, OwnerAsk: words.OwnerAskUnknownMoney}},
		}); err != nil {
			t.Fatalf("seed %s: %v", id, err)
		}
	}
	hold("exc-none", "send_note", "notes", map[string]int64{})
	hold("exc-amount", "refund", "shop-us", map[string]int64{"amount_cents": 4500})
	hold("exc-seats", "refund", "shop-seats", map[string]int64{"amount_cents": 3})

	h := NewMandatesHandler(store, unitDomains{yaml: map[string]string{"shop-us": unitDomainYAML("shop-us", "USD", 2), "shop-seats": unitDomainYAML("shop-seats", "seats", 0)}},
		WithMandatesClock(func() time.Time { return at }))
	mux := http.NewServeMux()
	h.Register(mux)
	for _, lang := range []string{"en", "fr", "ko"} {
		req := httptest.NewRequest(http.MethodGet, "/v1/me/card-exceptions", nil)
		req.Header.Set("Accept-Language", lang)
		req = req.WithContext(auth.WithIdentity(req.Context(), owner()))
		rr := httptest.NewRecorder()
		mux.ServeHTTP(rr, req)
		var list struct {
			Exceptions []struct {
				ID         string `json:"id"`
				ReasonText string `json:"reason_text"`
				AmountText string `json:"amount_text"`
				Breaches   []struct {
					Reason string `json:"reason"`
				} `json:"breaches"`
			}
		}
		if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil || len(list.Exceptions) != 3 {
			t.Fatalf("%s: list: %v %s", lang, err, rr.Body.String())
		}
		w := wordsIn(lang)
		for _, x := range list.Exceptions {
			if len(x.Breaches) != 1 {
				t.Fatalf("%s %s: breaches %+v", lang, x.ID, x.Breaches)
			}
			switch x.ID {
			case "exc-none", "exc-seats":
				// No amount, or one in a unit that isn't a currency.
				if x.ReasonText != w.HeldUnknownMoney || (x.ID == "exc-none") != (x.AmountText == "") {
					t.Errorf("%s: %s: %+v", lang, x.ID, x)
				}
				if want := w.OwnerAskText(words.OwnerAskUnknownMoney, nil); x.Breaches[0].Reason != want {
					t.Errorf("%s: its breach: %q, want %q", lang, x.Breaches[0].Reason, want)
				}
			case "exc-amount":
				if x.ReasonText != w.EachCallAsks || x.AmountText == "" || strings.Contains(x.ReasonText, "KIFF") {
					t.Errorf("%s: an amount read: %+v", lang, x)
				}
				if want := w.OwnerAskText(words.OwnerAskEachCall, nil); x.Breaches[0].Reason != want {
					t.Errorf("%s: its breach, with an amount: %q, want %q", lang, x.Breaches[0].Reason, want)
				}
			}
		}
	}
}

// One Card that already asks each call for its tools: the authorizer keeps the
// Card's own breach, with no code (mandate.withOwnerAsk), so the hold says why
// from the request's own code. Through classInto and the authorizer, as a
// gateway call is decided: an unreviewed irreversible call with no amount
// read says KIFF can't tell whether it moves money, one with an amount says
// each call asks. The agent's and a trial's English (the decision's reason,
// the hold's) never say "can't tell": whether an amount was read isn't known
// where they're written.
func TestACardThatAsksEachCallStillSaysKIFFCantTell(t *testing.T) {
	at := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	store := mandate.NewMemoryStore()
	store.SetClock(func() time.Time { return at })
	count := mandate.Quantity{Kind: mandate.KindCount}
	opens := []mandate.Opening{{Class: mandate.ClassIrreversible}}
	if err := store.Issue(context.Background(), mandate.Mandate{ID: "card-ask", TenantID: "t1", Subject: "claude", OnExceed: mandate.OnExceedOwner,
		Grants:     []mandate.Grant{{Action: "send_note", Opens: opens}, {Action: "refund", Opens: opens}},
		Aggregates: []mandate.Aggregate{{Quantity: count, Limit: 0, Window: mandate.WindowCalendarDay}}}, "owner"); err != nil {
		t.Fatal(err)
	}
	p := &ProposalsHandler{}
	auth := mandate.NewAuthorizer(store, nil, func() time.Time { return at })
	for _, c := range []struct {
		id, action, dom string
		params          map[string]int64
	}{{"p-none", "send_note", "notes", map[string]int64{}}, {"p-amount", "refund", "shop-us", map[string]int64{"amount_cents": 4500}}} {
		req := mandate.Request{Subject: "claude", Action: c.action, Domain: c.dom, Parameters: c.params}
		p.classInto(withClass(context.Background(), callClass{class: "irreversible"}), "t1", &req)
		d, err := auth.Authorize(context.Background(), "t1", c.id, req)
		if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("%s: %+v %v", c.id, d, err)
		}
		raw, _ := json.Marshal(d)
		e, found, err := store.GetException(context.Background(), "t1", c.id)
		if err != nil || !found || e.ID != d.ExceptionID {
			t.Fatalf("%s: the hold: %+v %v %v", c.id, e, found, err)
		}
		held, _ := json.Marshal(e.Breaches)
		if strings.Contains(string(raw)+string(held)+req.OwnerAskWhy, "can't tell") {
			t.Errorf("%s: the agent's English says can't tell: %s %s %q", c.id, raw, held, req.OwnerAskWhy)
		}
		for _, b := range e.Breaches {
			if b.OwnerAsk != "" {
				t.Fatalf("%s: the one Card's own ask carries a code, so this isn't the one-Card case: %+v", c.id, e.Breaches)
			}
		}
	}
	h := NewMandatesHandler(store, unitDomains{yaml: map[string]string{"shop-us": unitDomainYAML("shop-us", "USD", 2)}},
		WithMandatesClock(func() time.Time { return at }))
	mux := http.NewServeMux()
	h.Register(mux)
	rr := do(t, mux, owner(), http.MethodGet, "/v1/me/card-exceptions", nil)
	var list struct {
		Exceptions []struct {
			Action     string `json:"action"`
			ReasonText string `json:"reason_text"`
		}
	}
	if err := json.Unmarshal(rr.Body.Bytes(), &list); err != nil || len(list.Exceptions) != 2 {
		t.Fatalf("list: %v %s", err, rr.Body.String())
	}
	en := wordsIn(langEN)
	for _, x := range list.Exceptions {
		want := en.HeldUnknownMoney
		if x.Action == "refund" {
			want = en.EachCallAsks
		}
		if x.ReasonText != want {
			t.Errorf("%s: %q, want %q", x.Action, x.ReasonText, want)
		}
	}
}
