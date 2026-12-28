package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"github.com/kiff/cloud/api/internal/auth"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/words"
)

type oneCase struct {
	row      purchase.Row
	checkout json.RawMessage
	approval string
	err      error
}

func (o oneCase) OwnerApproval(context.Context, string, string, int) (string, error) {
	return o.approval, o.err
}

func (o oneCase) Latest(context.Context, string, string) (purchase.Row, error) { return o.row, o.err }
func (o oneCase) Pay(context.Context, string, string, int) (purchase.Row, json.RawMessage, error) {
	return o.row, o.checkout, o.err
}

func contractRow(t *testing.T, state string, until time.Time) purchase.Row {
	t.Helper()
	raw, err := os.ReadFile("../purchase/testdata/purchase.json")
	if err != nil {
		t.Fatal(err)
	}
	var d struct {
		Case struct {
			Value  json.RawMessage `json:"value"`
			Digest string          `json:"digest"`
		} `json:"case"`
	}
	if err := json.Unmarshal(raw, &d); err != nil {
		t.Fatal(err)
	}
	var c purchase.Case
	if err := json.Unmarshal(d.Case.Value, &c); err != nil {
		t.Fatal(err)
	}
	return purchase.Row{Case: c, Digest: d.Case.Digest, State: state, LeaseHolder: "exe_1", ValidUntil: until}
}

// issue_card's permit is signed only for the case KIFF approved and is
// executing, with its exact arguments; anything else, or no purchase store,
// is refused before anything is bound.
func TestIssueCardsPermitIsOnlyForTheExecutingCase(t *testing.T) {
	ctx := context.Background()
	until := time.Now().Add(10 * time.Minute)
	row := contractRow(t, purchase.StateExecuting, until)
	args, err := purchase.CardArgs(row, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	h := &ProposalsHandler{purchases: oneCase{row: row}}
	if why := h.purchaseCardRefusal(ctx, "t_acme", args); why != "" {
		t.Fatalf("the executing case: %s", why)
	}
	for name, hh := range map[string]*ProposalsHandler{
		"no purchase store":       {},
		"no such case":            {purchases: oneCase{err: errors.New("none")}},
		"approved, not executing": {purchases: oneCase{row: contractRow(t, purchase.StateApproved, until)}},
		"ended":                   {purchases: oneCase{row: contractRow(t, purchase.StateExecuting, time.Now().Add(-time.Second))}},
	} {
		if why := hh.purchaseCardRefusal(ctx, "t_acme", args); why == "" {
			t.Errorf("%s: allowed", name)
		}
	}
	if why := h.purchaseCardRefusal(ctx, "t_acme", json.RawMessage(`{"case":{}}`)); why == "" {
		t.Error("no case id: allowed")
	}
}

// A case's pay that carries a purchase is signed only when that purchase is
// exactly the one KIFF builds for the executing case: built by anyone with
// another case, card, amount or shop, or matching a live case without its
// lease, or before the lease (the first pay), it's refused, not trimmed.
func TestACasesPayIsSignedOnlyWithItsOwnPurchase(t *testing.T) {
	ctx := context.Background()
	until := time.Now().Add(10 * time.Minute)
	row := contractRow(t, purchase.StateExecuting, until)
	row.IssuedCard = "ic_case"
	checkout := json.RawMessage(`{"lines":[],"total":"84.20","currency":"EUR"}`)
	p, err := purchase.PayArg(row, checkout, time.Now())
	if err != nil {
		t.Fatal(err)
	}
	good, _ := json.Marshal(p)
	h := &ProposalsHandler{purchases: oneCase{row: row, checkout: checkout}}
	if why := h.purchasePayRefusal(ctx, "t_acme", good); why != "" {
		t.Fatalf("the case's own: %s", why)
	}
	edited := func(edit func(*purchase.PayPurchase)) json.RawMessage {
		q := p
		edit(&q)
		b, _ := json.Marshal(q)
		return b
	}
	for name, arg := range map[string]json.RawMessage{
		"another case's card": edited(func(q *purchase.PayPurchase) { q.CardID = "ic_other" }),
		"another amount":      edited(func(q *purchase.PayPurchase) { q.Lease.Amount++ }),
		"another shop":        edited(func(q *purchase.PayPurchase) { q.Lease.Host = "evil.example" }),
		"not the lease's holder, fields otherwise the case's": edited(func(q *purchase.PayPurchase) { q.Lease.Holder = "taf_call" }),
		"null":     json.RawMessage(`null`),
		"no lease": json.RawMessage(`{"card_id":"ic_case"}`),
	} {
		if why := h.purchasePayRefusal(ctx, "t_acme", arg); why == "" {
			t.Errorf("%s: signed", name)
		}
	}
	// Before the lease (the first pay): approved, not executing.
	approved := row
	approved.State, approved.LeaseHolder = purchase.StateApproved, ""
	if why := (&ProposalsHandler{purchases: oneCase{row: approved, checkout: checkout}}).purchasePayRefusal(ctx, "t_acme", good); why == "" {
		t.Error("before the lease: signed")
	}
	if why := (&ProposalsHandler{}).purchasePayRefusal(ctx, "t_acme", good); why == "" {
		t.Error("no purchase store: signed")
	}
	// A pay carrying purchase is never opened as a new case's pay.
	if _, ok := purchaseArgOf(json.RawMessage(`{"url":"https://shop.example/pay","ref":"e1","purchase":null}`)); !ok {
		t.Error("a purchase key with null isn't seen")
	}
}

// A case's pay names the owner's approval of its case in its permit: planque
// runs a pay only under one. A case Card limits decided names none.
func TestACasesPayCarriesItsCasesOwnerApproval(t *testing.T) {
	ctx := context.Background()
	raw := json.RawMessage(`{"lease":{"case":"pc_1","version":1}}`)
	h := &ProposalsHandler{purchases: oneCase{approval: "exc_owner"}}
	got := h.casePayApproval(ctx, "t_acme", raw)
	if got != "exc_owner" {
		t.Fatalf("the owner's approval: %q", got)
	}
	slot := withCoveringSlot(withPurchaseApproval(ctx, got))
	recordCovering(slot, []string{"card-1"}, true, "")
	if c := coveringOf(slot); c.approval != "exc_owner" {
		t.Errorf("the permit's approval: %+v", c)
	}
	// A hold the call itself redeemed stays the one named.
	recordCovering(slot, []string{"card-1"}, true, "exc_own")
	if c := coveringOf(slot); c.approval != "exc_own" {
		t.Errorf("its own approval: %+v", c)
	}
	if got := (&ProposalsHandler{purchases: oneCase{}}).casePayApproval(ctx, "t_acme", raw); got != "" {
		t.Errorf("Card limits decided: %q", got)
	}
	plain := withCoveringSlot(ctx)
	recordCovering(plain, nil, true, "")
	if c := coveringOf(plain); c.approval != "" {
		t.Errorf("any other call: %+v", c)
	}
}

// A purchase's card is money, but its case was the one decision: K4 doesn't
// ask the owner a second time for it. Any other money call still asks.
func TestAPurchasesCardIsNotAskedTwice(t *testing.T) {
	h := &ProposalsHandler{}
	money := withClass(context.Background(), callClass{class: "money"})
	var plain mandate.Request
	h.classInto(money, "t1", &plain)
	if plain.OwnerAsk == "" {
		t.Fatal("a money call isn't asked")
	}
	var card mandate.Request
	h.classInto(withPurchaseDecided(money), "t1", &card)
	if card.OwnerAsk != "" || card.Class != "money" {
		t.Fatalf("the purchase's card: %+v", card)
	}
}

type fakeHolds struct {
	row      purchase.Row
	decided  *purchase.Decision
	refused  bool
	decideTo error
}

func (f *fakeHolds) Descriptor(context.Context, string, purchase.MerchantKey) (string, error) {
	return "", nil
}

func (f *fakeHolds) ByException(context.Context, string, string) (purchase.Row, error) {
	return f.row, nil
}
func (f *fakeHolds) Decide(_ context.Context, _, _ string, _ int, _ string, d purchase.Decision) error {
	f.decided = &d
	return f.decideTo
}
func (f *fakeHolds) Refuse(context.Context, string, string, int, string) error {
	f.refused = true
	return nil
}

// The owner's answer to a purchase hold decides its case: approve-once
// decides it under the Card's own limits (the Card is the ceiling in every
// mode, the owner's fingerprint a check under it), reject refuses it, and a
// purchase over the Card, or a room another purchase took, approves nothing.
func TestTheOwnersAnswerDecidesThePurchase(t *testing.T) {
	ctx := context.Background()
	row := contractRow(t, purchase.StateHeld, time.Time{})
	store := mandate.NewMemoryStore()
	card := spendMandateForPurchase(row.Case.Card.ID)
	if err := store.Issue(ctx, card, "owner"); err != nil {
		t.Fatal(err)
	}
	answer := func(f *fakeHolds, a string) int {
		h := &MandatesHandler{store: store, purchaseHolds: f, now: time.Now}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodPost, "/", nil)
		if h.decidePurchase(rec, req, card.TenantID, "exc_1", a) {
			return rec.Code
		}
		return 0
	}
	f := &fakeHolds{row: row}
	if code := answer(f, "approve-once"); code != 0 || f.decided == nil || f.decided.By != purchase.ByOwner || f.decided.Limits.PerDay != 20000 ||
		len(f.decided.Limits.Categories) != 1 {
		t.Fatalf("approve: %d %+v", code, f.decided)
	}
	// Their yes is held against what the Cards that ended before this one bought too, and against no other's.
	for id, change := range map[string]func(*mandate.Mandate){"card_ended": func(*mandate.Mandate) {}, "card_of_another": func(m *mandate.Mandate) { m.Subject = "agent://another" }} {
		old := spendMandateForPurchase(id)
		change(&old)
		if err := store.Issue(ctx, old, "owner"); err != nil {
			t.Fatal(err)
		}
		if err := store.Revoke(ctx, old.TenantID, old.ID, time.Now()); err != nil {
			t.Fatal(err)
		}
	}
	f = &fakeHolds{row: row}
	if code := answer(f, "approve-once"); code != 0 || f.decided == nil || !slices.Equal(f.decided.Limits.Before, []string{"card_ended"}) {
		t.Fatalf("approve, after a Card that ended: %d %+v", code, f.decided)
	}
	f = &fakeHolds{row: row}
	if code := answer(f, "reject"); code != 0 || !f.refused || f.decided != nil {
		t.Fatalf("reject: %d", code)
	}
	f = &fakeHolds{row: row, decideTo: fmt.Errorf("%w: over the Card's per-purchase limit", purchase.ErrOverCard)}
	{
		h := &MandatesHandler{store: store, purchaseHolds: f, now: time.Now}
		rec := httptest.NewRecorder()
		if !h.decidePurchase(rec, httptest.NewRequest(http.MethodPost, "/", nil), card.TenantID, "exc_1", "approve-once") || rec.Code != http.StatusConflict ||
			!strings.Contains(rec.Body.String(), `"purchase_over_card"`) || !strings.Contains(rec.Body.String(), "over the Card's per-purchase limit. Nothing was approved: widen the Card to allow it.") {
			t.Fatalf("over the Card: %d %s", rec.Code, rec.Body.String())
		}
	}
	f = &fakeHolds{row: row, decideTo: purchase.ErrRoomTaken}
	if code := answer(f, "approve-once"); code != http.StatusConflict {
		t.Fatalf("room taken: %d", code)
	}
	other := row
	other.Case.Card.ID = "card_gone"
	if code := answer(&fakeHolds{row: other}, "approve-once"); code != http.StatusConflict {
		t.Fatalf("no Card in force: %d", code)
	}
}

// A case doesn't carry the grant that opened it, so on a Card with two buying
// grants in its currency the owner's approval is checked against the narrowest
// of each limit, never the wider grant's: a taf that buys at two shops, €5 a
// purchase at one and €50 at the other, never gets the €50 rule on the €5
// shop's purchase. A limit one grant sets and the other lacks is kept.
func TestTheOwnersAnswerOnTwoBuyingGrantsTakesTheNarrowestLimits(t *testing.T) {
	ctx := context.Background()
	row := contractRow(t, purchase.StateHeld, time.Time{})
	store := mandate.NewMemoryStore()
	card := spendMandateForPurchase(row.Case.Card.ID)
	card.Grants[0].Purchase = &mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: "EUR", PerPurchase: 5000, PerDay: 20000, PerDayCount: 5,
		Categories: []string{"stationary_office_supplies_printing_and_writing_paper", "book_stores"}}
	card.Grants = append(card.Grants, mandate.Grant{Action: "issue_card_2", Opens: []mandate.Opening{{Class: "money"}},
		Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: "EUR", PerPurchase: 500, PerHour: 2, PerDayCount: 3,
			Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}}},
		mandate.Grant{Action: "issue_card_usd", Opens: []mandate.Opening{{Class: "money"}},
			Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: "USD", PerPurchase: 1, Categories: []string{"book_stores"}}})
	if err := store.Issue(ctx, card, "owner"); err != nil {
		t.Fatal(err)
	}
	f := &fakeHolds{row: row}
	h := &MandatesHandler{store: store, purchaseHolds: f, now: time.Now}
	if h.decidePurchase(httptest.NewRecorder(), httptest.NewRequest(http.MethodPost, "/", nil), card.TenantID, "exc_1", "approve-once") || f.decided == nil {
		t.Fatal("not decided")
	}
	l := f.decided.Limits
	if l.PerPurchase != 500 || l.PerDay != 20000 || l.PerHourCount != 2 || l.PerDayCount != 3 ||
		len(l.Categories) != 1 || l.Categories[0] != "stationary_office_supplies_printing_and_writing_paper" {
		t.Fatalf("the owner's approval checked against %+v", l)
	}
}

// Invariant: a purchase that waits says why it does, one reason and the right one, to the taf and to its person alike
// Category: truth of what's said
// Attack: "its Card asks you each time, or it's outside the Card's limits" is told of a purchase past its figure, and the taf tells its
// person that their Card asks each time
// Refused: each reads its own reason, by the Card's rule, in the reader's language; any other hold's line stays as it is
func TestAPurchaseThatWaitsSaysWhichOfTheTwoItIs(t *testing.T) {
	for mode, want := range map[string]struct{ taf, english, spanish string }{
		mandate.PurchaseAskEachTime:  {purchaseEachWhy, words.Of(words.EN).HoldReasonAsksEachTime, words.Of(words.ES).HoldReasonAsksEachTime},
		mandate.PurchaseWithinLimits: {purchaseOutsideWhy, words.Of(words.EN).HoldReasonOutsideLimits, words.Of(words.ES).HoldReasonOutsideLimits},
	} {
		row := contractRow(t, purchase.StateHeld, time.Time{})
		row.Case.Mode = mode
		if got := ownerAskWhyFrom(withPurchaseOpened(context.Background(), &openedCase{row: row})); got != want.taf || strings.Contains(got, ", or ") {
			t.Errorf("%s: the taf reads %q, want %q", mode, got, want.taf)
		}
		h := &MandatesHandler{now: time.Now, store: mandate.NewMemoryStore(), purchaseHolds: &fakeHolds{row: row}}
		for lang, line := range map[string]string{langEN: want.english, langES: want.spanish} {
			e := mandate.Exception{ID: "exc_1", Breaches: []mandate.Breach{{OwnerAsk: words.OwnerAskPurchase, Reason: "kept"}, {OwnerAsk: words.OwnerAskEachCall, Reason: "another"}}}
			bs := h.withPurchase(context.Background(), "t_acme", lang, exceptionView(e, time.Now()), e)["breaches"].([]map[string]any)
			if line == "" || bs[0]["reason"] != line || bs[1]["reason"] != "another" {
				t.Errorf("%s in %s: %q and %q, want %q", mode, lang, bs[0]["reason"], bs[1]["reason"], line)
			}
		}
	}
	// Inside its figure, and the same as another of its run: the third reason, and never of a Card that asks each time.
	row := contractRow(t, purchase.StateHeld, time.Time{})
	row.Case.Mode, row.AsksAgain = mandate.PurchaseWithinLimits, true
	if got, want := purchase.WhyItAsks(row, words.Of(words.ES)), words.Of(words.ES).HoldReasonAgain; got != want || want == "" {
		t.Errorf("the same again: %q, want %q", got, want)
	}
	if got := purchase.ApprovalOf(row).Words.Reason; got != words.Of(words.EN).HoldReasonAgain {
		t.Errorf("on the order: %q", got)
	}
	row.Case.Mode = mandate.PurchaseAskEachTime
	if got := purchase.WhyItAsks(row, words.Of(words.EN)); got != words.Of(words.EN).HoldReasonAsksEachTime {
		t.Errorf("a Card that asks each time: %q", got)
	}
	// A hold with no case beside it keeps the line it had.
	if got := ownerAskWhyFrom(withOwnerAsk(context.Background(), words.OwnerAskPurchase)); got != words.Of(words.EN).OwnerAsks[words.OwnerAskPurchase] {
		t.Errorf("with no case: %q", got)
	}
}

func spendMandateForPurchase(id string) mandate.Mandate {
	return mandate.Mandate{ID: id, TenantID: "t_acme", Subject: "agent://agt_supplies", Domain: "gateway", Environment: "prod",
		Grants: []mandate.Grant{{Action: "issue_card", Opens: []mandate.Opening{{Class: "money"}},
			Purchase: &mandate.PurchaseRule{Mode: mandate.PurchaseAskEachTime, Currency: "EUR", PerDay: 20000,
				Categories: []string{"stationary_office_supplies_printing_and_writing_paper"}}}},
		ValidFrom: time.Now().Add(-time.Hour), ValidUntil: time.Now().Add(time.Hour)}
}

// A purchase is approved only on the phone, its signature over the case's
// purchase line: the dashboard's session and an API key (holds.answer or
// not) are refused before anything is reserved, a phone's signature without
// the line is refused, the right one approves; refusing stays open.
// Category: authority
// Attack: an account API key holding holds.answer approves a purchase with no fingerprint and no case signed
func TestAPurchaseIsApprovedOnlyByThePhonesSignatureOverItsCase(t *testing.T) {
	store := mandate.NewMemoryStore()
	store.SetClock(func() time.Time { return time.Date(2026, 9, 12, 8, 0, 0, 0, time.UTC) })
	row := contractRow(t, purchase.StateHeld, time.Time{})
	holds := &fakeHolds{row: row}
	h := NewMandatesHandler(store, nil, WithMandatesClock(func() time.Time { return time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC) }), WithMandatesPurchaseHolds(holds))
	mux := http.NewServeMux()
	h.Register(mux)
	card := mandate.Mandate{ID: "card-x", TenantID: "t1", Subject: "agent://a", OnExceed: mandate.OnExceedOwner,
		Grants: []mandate.Grant{{Action: "REFUND_INVOICE", PerAction: []mandate.PerActionLimit{{
			Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 100}}}}}
	buying := spendMandateForPurchase(row.Case.Card.ID)
	buying.TenantID = "t1"
	buying.ValidFrom, buying.ValidUntil = time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC), time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)
	for _, m := range []mandate.Mandate{card, buying} {
		if err := store.Issue(context.Background(), m, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	e := heldForDevice(t, store, "p-buy")
	key, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	der, _ := x509.MarshalPKIXPublicKey(&key.PublicKey)
	phone := owner()
	phone.Method, phone.DeviceKey, phone.DeviceSessionID = auth.MethodDeveloper, der, "sess-phone"
	signedAt := time.Date(2026, 9, 12, 11, 59, 30, 0, time.UTC).Format(time.RFC3339)
	sign := func(a auth.Answer) map[string]any {
		digest := sha256.Sum256(a.Message())
		sig, _ := ecdsa.SignASN1(rand.Reader, key, digest[:])
		return map[string]any{"signed_at": a.SignedAt, "value": base64.StdEncoding.EncodeToString(sig)}
	}
	post := func(id auth.Identity, verb string, body any) (int, string) {
		rr := do(t, mux, id, http.MethodPost, "/v1/me/card-exceptions/"+e.ID+"/"+verb, body)
		return rr.Code, rr.Body.String()
	}
	apiKey := owner()
	apiKey.Method, apiKey.APIKey = auth.MethodAPIKey, true
	for name, id := range map[string]auth.Identity{"the dashboard's session": owner(), "an API key": apiKey} {
		if code, body := post(id, "approve-once", map[string]any{}); code != http.StatusForbidden || !strings.Contains(body, "device_required") {
			t.Errorf("%s: %d %s", name, code, body)
		}
	}
	if holds.decided != nil {
		t.Fatalf("a refused approval decided the case: %+v", holds.decided)
	}
	plain := auth.Answer{TenantID: "t1", ExceptionID: e.ID, Answer: "approve-once", AccountingVersion: e.AccountingVersion, SignedAt: signedAt}
	if code, body := post(phone, "approve-once", map[string]any{"signature": sign(plain)}); code != http.StatusForbidden || !strings.Contains(body, "signature_invalid") {
		t.Errorf("a signature without the purchase line: %d %s", code, body)
	}
	if holds.decided != nil {
		t.Fatal("a signature without the purchase line decided the case")
	}
	withLine := plain
	withLine.Purchase = purchase.AnswerLine(row.Case.CaseID, row.Case.Version, row.Digest)
	if code, body := post(phone, "approve-once", map[string]any{"signature": sign(withLine)}); code != http.StatusOK {
		t.Fatalf("the phone's signature over the case: %d %s", code, body)
	}
	if holds.decided == nil || holds.decided.Approver != "alice" || holds.decided.Method != "device_biometric" {
		t.Fatalf("decided %+v", holds.decided)
	}
	// Refusing stays open to anyone who may answer: the dashboard's session refuses it.
	refusing := &fakeHolds{row: row}
	h2 := NewMandatesHandler(store, nil, WithMandatesClock(func() time.Time { return time.Date(2026, 9, 12, 12, 0, 0, 0, time.UTC) }), WithMandatesPurchaseHolds(refusing))
	mux2 := http.NewServeMux()
	h2.Register(mux2)
	e2 := heldForDevice(t, store, "p-buy-2")
	if rr := do(t, mux2, owner(), http.MethodPost, "/v1/me/card-exceptions/"+e2.ID+"/reject", map[string]any{}); rr.Code != http.StatusOK || !refusing.refused {
		t.Fatalf("the dashboard refusing: %d %s", rr.Code, rr.Body.String())
	}
}
