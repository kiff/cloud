package purchase

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

// captureEvent is an issuing_transaction.created capture as the issuer writes it: a negative amount in the card's
// currency, and what the shop charged in its own, with its name.
func captureEvent(id, txn, card, account string, amount int64, auth, currency string, merchantAmount int64, merchantCurrency, shop string) string {
	a := "null"
	if auth != "" {
		a = fmt.Sprintf("%q", auth)
	}
	return fmt.Sprintf(`{"id":%q,"type":"issuing_transaction.created","livemode":false,"account":%q,"data":{"object":{"id":%q,"type":"capture","amount":%d,"card":%q,"authorization":%s,"currency":%q,"merchant_amount":%d,"merchant_currency":%q,"merchant_data":{"name":%q}}}}`,
		id, account, txn, amount, card, a, currency, merchantAmount, merchantCurrency, shop)
}

func exceptionsWebhook(t *testing.T, s *Store, now *time.Time) func(string) int {
	t.Helper()
	h := &Webhook{Store: s, Secret: "whsec_test", EventsSecret: "whsec_test", Now: func() time.Time { return *now }}
	return func(body string) int {
		req := httptest.NewRequest(http.MethodPost, "/v1/issuing/authorizations", strings.NewReader(body))
		req.Header.Set("Stripe-Signature", sign("whsec_test", *now, body))
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
}

// A capture on a card no case issued, on the business's own account, is kept for the owner as capture_no_case, with
// the shop, the amount in the card's currency and the shop's own when it charged in another; the account's buying by
// card pauses, every Card. Once only, however often the issuer sends it. A refund on such a card, and a capture from
// an account KIFF doesn't know, are kept as before and pause nothing.
func TestACaptureOnACardNoCaseIssuedPausesTheAccountAndIsKeptForTheOwner(t *testing.T) {
	s, now := testStore(t)
	ctx := t.Context()
	call := exceptionsWebhook(t, s, now)
	if code := call(transactionEvent("evt_r", "ipi_r", "refund", "ic_ghost", "acct_acme", 300, "")); code != http.StatusOK {
		t.Fatalf("refund: %d", code)
	}
	if code := call(captureEvent("evt_u", "ipi_u", "ic_ghost", "acct_unknown", -100, "", "eur", -100, "eur", "SOMEWHERE")); code != http.StatusOK {
		t.Fatalf("unknown account: %d", code)
	}
	if x, _ := s.OpenExceptions(ctx, "t_acme"); len(x) != 0 {
		t.Fatalf("a refund or another account's capture kept: %+v", x)
	}
	if p, _ := s.PausedCard(ctx, "t_acme", "card_9f2c"); p.Reason != "" {
		t.Fatalf("paused by a refund or another account: %+v", p)
	}
	for range 2 {
		if code := call(captureEvent("evt_g", "ipi_g", "ic_ghost", "acct_acme", -4620, "", "eur", -4990, "usd", "GADGETS  INC\n")); code != http.StatusOK {
			t.Fatalf("capture: %d", code)
		}
	}
	x, err := s.OpenExceptions(ctx, "t_acme")
	if err != nil || len(x) != 1 {
		t.Fatalf("kept once: %+v %v", x, err)
	}
	want := CardException{ID: "evt_g", Code: CaptureNoCase, Card: AllCards, Merchant: "GADGETS INC", Amount: 4620, Currency: "eur",
		MerchantAmount: 4990, MerchantCurrency: "usd", At: now.UTC()}
	if x[0] != want {
		t.Fatalf("the exception:\n got %+v\nwant %+v", x[0], want)
	}
	// Every Card of the account: one never used is paused too.
	if p, _ := s.PausedCard(ctx, "t_acme", "card_never_used"); p.Reason != CaptureNoCase {
		t.Fatalf("the account's pause: %+v", p)
	}
	next := newCase(t, "pc_next")
	digest := open(t, s, next)
	within := Decision{By: ByCardLimits, Card: next.Card, Limits: Limits{PerPurchase: 10000, PerDay: 100000, PerHourCount: 5, Categories: []string{"5943"}}}
	if err := s.Decide(ctx, next.Tenant, next.CaseID, 1, digest, within); !errors.Is(err, ErrOutsideLimits) {
		t.Fatalf("within limits while the account is paused: %v", err)
	}
	if err := s.Resume(ctx, "t_acme", AllCards); err != nil {
		t.Fatal(err)
	}
	if x, _ := s.OpenExceptions(ctx, "t_acme"); len(x) != 0 {
		t.Fatalf("open once resumed: %+v", x)
	}
	if err := s.Decide(ctx, next.Tenant, next.CaseID, 1, digest, within); err != nil {
		t.Fatalf("within limits once resumed: %v", err)
	}
}

// A capture on a case KIFF has as not bought is kept as capture_after_end, with the case and the taf it was for, and
// pauses that case's Card. A capture on a done case, within what was authorized, is its purchase's: no exception.
// The shop's own amount is given only when it charged in another currency.
func TestACaptureOnAPurchaseThatDidntGoThroughPausesItsCard(t *testing.T) {
	s, now := testStore(t)
	ctx := t.Context()
	call := exceptionsWebhook(t, s, now)

	// Bought: authorized, finished as ordered, captured as authorized.
	done := executing(t, s, "pc_done", "ic_done")
	if a := s.Authorize(ctx, auth("iauth_d", "ic_done", 8570)); !a.Approved {
		t.Fatalf("authorize: %+v", a)
	}
	if err := s.Finish(ctx, done.Tenant, done.CaseID, 1, "exe_pc_done", OutcomeOrdered, ""); err != nil {
		t.Fatal(err)
	}
	call(captureEvent("evt_d", "ipi_d", "ic_done", "acct_acme", -8570, "iauth_d", "eur", -8570, "eur", "PAPETERIE LUMIERE LYON"))
	if x, _ := s.OpenExceptions(ctx, done.Tenant); len(x) != 0 {
		t.Fatalf("a done case's capture kept: %+v", x)
	}

	// Not bought: nothing authorized, finished as not ordered, and then the shop captures anyway.
	nb := executing(t, s, "pc_nb", "ic_nb")
	if err := s.Finish(ctx, nb.Tenant, nb.CaseID, 1, "exe_pc_nb", OutcomeNotOrdered, ""); err != nil {
		t.Fatal(err)
	}
	if r, err := s.Get(ctx, nb.Tenant, nb.CaseID, 1); err != nil || r.State != StateNotBought {
		t.Fatalf("not bought: %+v %v", r.State, err)
	}
	*now = now.Add(48 * time.Hour)
	for range 2 {
		if code := call(captureEvent("evt_nb", "ipi_nb", "ic_nb", "acct_acme", -1200, "", "eur", -1200, "eur", "PAPETERIE LUMIERE LYON")); code != http.StatusOK {
			t.Fatalf("capture: %d", code)
		}
	}
	x, err := s.OpenExceptions(ctx, nb.Tenant)
	if err != nil || len(x) != 1 {
		t.Fatalf("kept once: %+v %v", x, err)
	}
	want := CardException{ID: "evt_nb", Code: CaptureAfterEnd, Card: nb.Card.ID, Case: nb.CaseID, Agent: nb.Agent,
		Merchant: "PAPETERIE LUMIERE LYON", Amount: 1200, Currency: "eur", At: now.UTC()}
	if x[0] != want {
		t.Fatalf("the exception:\n got %+v\nwant %+v", x[0], want)
	}
	// It's also a force capture (no authorization covers it): that reason paused the Card first, and stays.
	if p, _ := s.PausedCard(ctx, nb.Tenant, nb.Card.ID); p.Reason != MoneyForceCapture || p.CaseID != nb.CaseID {
		t.Fatalf("the Card's pause: %+v", p)
	}
	if err := s.Resume(ctx, nb.Tenant, nb.Card.ID); err != nil {
		t.Fatal(err)
	}
	if x, _ := s.OpenExceptions(ctx, nb.Tenant); len(x) != 0 {
		t.Fatalf("open once its Card resumed: %+v", x)
	}
}

func TestOnlyANotBoughtStateMakesACaptureAnException(t *testing.T) {
	for state, want := range map[string]bool{
		StateNotBought: true, StateExpired: true, StateRefused: true, StateSuperseded: true,
		StateDone: false, StateUnknown: false, StateExecuting: false, StateApproved: false, StateHeld: false,
	} {
		if got := notBought(state); got != want {
			t.Errorf("%s: %v, want %v", state, got, want)
		}
	}
}
