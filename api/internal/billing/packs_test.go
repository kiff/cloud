package billing_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
)

func catalog(t *testing.T) packs.Catalog {
	t.Helper()
	c, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func packEvent(id, typ, tenantID, pack, payment, status string) billing.Event {
	var e billing.Event
	e.ID, e.Type = id, typ
	o := &e.Data.Object
	o.ID, o.Mode, o.PaymentStatus, o.PaymentIntent, o.Customer = "cs_"+id, "payment", status, payment, "cus_1"
	o.Created = time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC).Unix()
	o.Metadata = map[string]string{billing.MetaTenant: tenantID, billing.MetaPack: pack}
	return e
}

// fakeLines are the price IDs each checkout session sold, by session ID; a
// session it doesn't know can't be read.
type fakeLines map[string][]string

func (f fakeLines) CheckoutLines(_ context.Context, session string) ([]string, error) {
	if ids, ok := f[session]; ok {
		return ids, nil
	}
	return nil, errors.New("no such session")
}

// heard records the alerts a processor sends.
type heard struct {
	mu     sync.Mutex
	events []alert.Event
}

func (h *heard) Notify(ev alert.Event) {
	h.mu.Lock()
	defer h.mu.Unlock()
	h.events = append(h.events, ev)
}

func (h *heard) all() []alert.Event {
	h.mu.Lock()
	defer h.mu.Unlock()
	return append([]alert.Event(nil), h.events...)
}

// A paid pack checkout records its pack once, with its tasks from the pack
// table, and answers the member's request it carries, telling the member
// once; a full refund takes it back.
func TestPackPaymentRecordsThePack(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	ledger := packs.NewMemory()
	bs := billing.NewMemoryStore()
	told := &heard{}
	p := billing.NewProcessor(bs, store, nil).WithPacks(ledger, catalog(t)).WithRequestAlerts(ledger, told).
		WithClock(func() time.Time { return now })

	req, err := ledger.Ask(ctx, packs.Request{TenantID: tt.ID, AskedBy: "member", Pack: "rayo", CreatedAt: now.AddDate(0, 0, -3), ExpiresAt: now.AddDate(0, 0, 9)})
	if err != nil {
		t.Fatal(err)
	}
	// Not paid yet (a delayed payment method): nothing recorded.
	if res, err := p.Process(ctx, packEvent("evt_unpaid", "checkout.session.completed", tt.ID, "rayo", "pi_1", "unpaid")); err != nil || !res.Ignored {
		t.Fatalf("unpaid: %+v %v", res, err)
	}
	paid := packEvent("evt_paid", "checkout.session.async_payment_succeeded", tt.ID, "rayo", "pi_1", "paid")
	paid.Data.Object.Metadata[billing.MetaRequest] = req.ID
	paid.Data.Object.Metadata[billing.MetaAnsweredBy] = "admin"
	if res, err := p.Process(ctx, paid); err != nil || res.Action != "pack" || res.TenantID != tt.ID {
		t.Fatalf("paid: %+v %v", res, err)
	}
	valid, _ := ledger.Valid(ctx, tt.ID, now)
	if len(valid) != 1 || valid[0].Tasks != 70 || valid[0].Source != packs.SourceStripe || !valid[0].BoughtAt.Equal(time.Date(2026, 10, 20, 9, 0, 0, 0, time.UTC)) {
		t.Fatalf("recorded: %+v", valid)
	}
	if r, _ := ledger.Get(ctx, tt.ID, req.ID, now); r.Status != packs.RequestApproved || r.AnsweredBy != "admin" {
		t.Fatalf("request: %+v", r)
	}
	if ev := told.all(); len(ev) != 1 || ev[0].Outcome != alert.PackRequestAnswered || ev[0].EntityID != req.ID || ev[0].TenantID != tt.ID ||
		len(ev[0].Reasons) != 2 || ev[0].Reasons[0] != "rayo" || ev[0].Reasons[1] != packs.RequestApproved {
		t.Fatalf("the member isn't told: %+v", ev)
	}
	if got, _ := bs.TenantForCustomer(ctx, "cus_1"); got != tt.ID {
		t.Fatalf("the customer isn't linked: %q", got)
	}
	// The same payment through another event records nothing more.
	if res, err := p.Process(ctx, packEvent("evt_again", "checkout.session.completed", tt.ID, "rayo", "pi_1", "paid")); err != nil || !res.Duplicate {
		t.Fatalf("again: %+v %v", res, err)
	}
	if valid, _ := ledger.Valid(ctx, tt.ID, now); len(valid) != 1 {
		t.Fatalf("recorded twice: %+v", valid)
	}
	if ev := told.all(); len(ev) != 1 {
		t.Fatalf("told again: %+v", ev)
	}
	// A pack the table doesn't have, or no account: recorded for
	// reconciliation, never guessed.
	for name, e := range map[string]billing.Event{
		"unknown pack": packEvent("evt_unknown", "checkout.session.completed", tt.ID, "giga", "pi_2", "paid"),
		"no account":   packEvent("evt_noacct", "checkout.session.completed", tenant.NewID(), "pico", "pi_3", "paid"),
	} {
		if res, err := p.Process(ctx, e); err != nil || !res.Unmapped {
			t.Fatalf("%s: %+v %v", name, res, err)
		}
	}

	// A partial refund keeps the pack; a full one takes it back.
	refund := func(id string, full bool) billing.Event {
		var e billing.Event
		e.ID, e.Type = id, "charge.refunded"
		e.Data.Object.PaymentIntent, e.Data.Object.Refunded = "pi_1", full
		return e
	}
	if res, err := p.Process(ctx, refund("evt_partial", false)); err != nil || !res.Ignored {
		t.Fatalf("partial: %+v %v", res, err)
	}
	if res, err := p.Process(ctx, refund("evt_full", true)); err != nil || res.Action != "pack refunded" {
		t.Fatalf("full: %+v %v", res, err)
	}
	if valid, _ := ledger.Valid(ctx, tt.ID, now); len(valid) != 0 {
		t.Fatalf("a refunded pack still counts: %+v", valid)
	}
	// rayo has no Stripe price any more: a take-back goes by the payment,
	// never by the table's price.
	if p, _ := catalog(t).Pack("rayo"); p.StripePrice != "" {
		t.Fatalf("rayo is sold again: %+v", p)
	}
}

// A pack of credits bought on kiff.dev (one offering everywhere) is recorded
// in the credit ledger once per payment, with its credits from the pack table,
// and answers the member's request it carries; a full refund or a lost dispute
// takes back what it has left, and one that comes first is kept until the
// payment arrives. A pack of credits kiff.dev doesn't sell (no Stripe price),
// or any with no credit ledger, is recorded for reconciliation, never as tasks.
func TestCreditPackPaidThroughStripe(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 22, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	credits := func(l *packs.Memory) (n int64) {
		cs, _ := l.CreditPacks(ctx, tt.ID)
		for _, c := range cs {
			n += c.CreditsLeft
		}
		return n
	}

	// No credit ledger: nothing granted.
	ledger := packs.NewMemory()
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithPacks(ledger, catalog(t))
	if res, err := p.Process(ctx, packEvent("evt_none", "checkout.session.completed", tt.ID, "credits-500", "pi_none", "paid")); err != nil || !res.Unmapped || credits(ledger) != 0 {
		t.Fatalf("no credit ledger: %+v %v", res, err)
	}

	ledger = packs.NewMemory()
	told := &heard{}
	pinned := billing.PackPrices{"price_c500": "credits-500", "price_c1500": "credits-1500", "price_c5000": "credits-5000"}
	lines := fakeLines{"cs_evt_c": {"price_c1500"}, "cs_evt_c2": {"price_c1500"}, "cs_evt_dp": {"price_c5000"}}
	p = billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithPacks(ledger, catalog(t)).WithCredits(ledger).
		WithPackPrices(pinned, lines).WithRequestAlerts(ledger, told).WithClock(func() time.Time { return now })
	// sold is a paid session for pack, at the table's amount in euros.
	sold := func(id, pack, payment string, amount int64) billing.Event {
		e := packEvent(id, "checkout.session.completed", tt.ID, pack, payment, "paid")
		e.Data.Object.AmountTotal, e.Data.Object.Currency = amount, "eur"
		return e
	}
	// A session not at the pinned price, or not at the table's amount: support's, nothing granted.
	lines["cs_evt_moved"] = []string{"price_moved"}
	lines["cs_evt_two"] = []string{"price_c500", "price_c500"}
	lines["cs_evt_cheap"] = []string{"price_c5000"}
	lines["cs_evt_cur"] = []string{"price_c5000"}
	for name, e := range map[string]billing.Event{
		"a moved lookup key": sold("evt_moved", "credits-5000", "pi_moved", 8499),
		"two lines":          sold("evt_two", "credits-500", "pi_two", 1170),
		"a lower amount":     sold("evt_cheap", "credits-5000", "pi_cheap", 100),
		"another currency": func() billing.Event {
			e := sold("evt_cur", "credits-5000", "pi_cur", 8499)
			e.Data.Object.Currency = "usd"
			return e
		}(),
		"no lines read for it": sold("evt_unknown", "credits-500", "pi_unknown", 1170),
	} {
		res, err := p.Process(ctx, e)
		if name == "no lines read for it" {
			// Stripe couldn't say what it sold: an error, so the event comes again.
			if err == nil || credits(ledger) != 0 {
				t.Fatalf("%s: %+v %v", name, res, err)
			}
			continue
		}
		if err != nil || !res.Unmapped || credits(ledger) != 0 {
			t.Fatalf("%s: %+v %v, %d left", name, res, err, credits(ledger))
		}
	}
	// A pack of credits only the stores sell, and the First month pack: support's.
	for _, pack := range []string{"credits-firstmonth"} {
		if res, err := p.Process(ctx, packEvent("evt_"+pack, "checkout.session.completed", tt.ID, pack, "pi_"+pack, "paid")); err != nil || !res.Unmapped || credits(ledger) != 0 {
			t.Fatalf("%s: %+v %v", pack, res, err)
		}
	}
	// Paid: 1,500 credits from the table, once, answering the member's request.
	req, _ := ledger.Ask(ctx, packs.Request{TenantID: tt.ID, AskedBy: "member", Pack: "credits-1500", CreatedAt: now.AddDate(0, 0, -1), ExpiresAt: now.AddDate(0, 0, 9)})
	paid := sold("evt_c", "credits-1500", "pi_c", 2984)
	paid.Data.Object.Metadata[billing.MetaRequest], paid.Data.Object.Metadata[billing.MetaAnsweredBy] = req.ID, "admin"
	if res, err := p.Process(ctx, paid); err != nil || res.Action != "pack" || res.TenantID != tt.ID || res.Duplicate || credits(ledger) != 1500 {
		t.Fatalf("paid: %+v %v, %d left", res, err, credits(ledger))
	}
	again := paid
	again.ID = "evt_c2"
	if res, err := p.Process(ctx, again); err != nil || !res.Duplicate || credits(ledger) != 1500 {
		t.Fatalf("redelivered: %+v %v, %d left", res, err, credits(ledger))
	}
	if r, _ := ledger.Get(ctx, tt.ID, req.ID, now); r.Status != packs.RequestApproved {
		t.Fatalf("the request: %+v", r)
	}
	if ev := told.all(); len(ev) != 1 {
		t.Fatalf("told: %+v", ev)
	}
	// Not yet paid (a bank transfer): nothing until it is.
	if res, err := p.Process(ctx, packEvent("evt_u", "checkout.session.completed", tt.ID, "credits-500", "pi_u", "unpaid")); err != nil || !res.Ignored || credits(ledger) != 1500 {
		t.Fatalf("unpaid: %+v %v", res, err)
	}
	// Refunded in full: what it has left is taken back.
	var refund billing.Event
	refund.ID, refund.Type = "evt_r", "charge.refunded"
	refund.Data.Object.PaymentIntent, refund.Data.Object.Refunded = "pi_c", true
	if res, err := p.Process(ctx, refund); err != nil || res.Action != "pack refunded" || res.TenantID != tt.ID || credits(ledger) != 0 {
		t.Fatalf("refunded: %+v %v, %d left", res, err, credits(ledger))
	}
	// A lost dispute first, then the payment: recorded taken back.
	var lost billing.Event
	lost.ID, lost.Type = "evt_d", "charge.dispute.closed"
	lost.Data.Object.ID, lost.Data.Object.PaymentIntent, lost.Data.Object.Status = "du_d", "pi_d", "lost"
	if res, err := p.Process(ctx, lost); err != nil || !strings.Contains(res.Action, "kept") {
		t.Fatalf("lost first: %+v %v", res, err)
	}
	if _, err := p.Process(ctx, sold("evt_dp", "credits-5000", "pi_d", 8499)); err != nil || credits(ledger) != 0 {
		t.Fatalf("lost, then paid: %v, %d left", err, credits(ledger))
	}
	// Never as tasks.
	if valid, _ := ledger.Valid(ctx, tt.ID, now); len(valid) != 0 {
		t.Fatalf("recorded as tasks: %+v", valid)
	}
}

// A lost dispute takes a pack back like a full refund; a won one leaves it.
// A refund or a lost dispute that comes before its payment is kept: the
// pack is recorded taken back when the payment arrives, with no tasks and
// answering no request.
func TestPackTakeBacks(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	ledger := packs.NewMemory()
	told := &heard{}
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithPacks(ledger, catalog(t)).WithRequestAlerts(ledger, told).
		WithClock(func() time.Time { return now })
	dispute := func(id, payment, status string) billing.Event {
		var e billing.Event
		e.ID, e.Type = id, "charge.dispute.closed"
		e.Data.Object.ID, e.Data.Object.PaymentIntent, e.Data.Object.Status = "du_"+id, payment, status
		return e
	}
	refund := func(id, payment string) billing.Event {
		var e billing.Event
		e.ID, e.Type = id, "charge.refunded"
		e.Data.Object.PaymentIntent, e.Data.Object.Refunded = payment, true
		return e
	}
	left := func() int {
		valid, _ := ledger.Valid(ctx, tt.ID, now)
		n := 0
		for _, v := range valid {
			n += v.TasksLeft
		}
		return n
	}

	// Opened, won, then lost.
	if _, err := p.Process(ctx, packEvent("evt_a", "checkout.session.completed", tt.ID, "rayo", "pi_a", "paid")); err != nil {
		t.Fatal(err)
	}
	opened := dispute("evt_opened", "pi_a", "needs_response")
	opened.Type = "charge.dispute.created"
	if res, err := p.Process(ctx, opened); err != nil || !res.Ignored || left() != 70 {
		t.Fatalf("opened: %+v %v, %d left", res, err, left())
	}
	if res, err := p.Process(ctx, dispute("evt_won", "pi_a", "won")); err != nil || !res.Ignored || left() != 70 {
		t.Fatalf("won: %+v %v, %d left", res, err, left())
	}
	if res, err := p.Process(ctx, dispute("evt_lost", "pi_a", "lost")); err != nil || res.Action != "pack dispute lost" || res.TenantID != tt.ID || left() != 0 {
		t.Fatalf("lost: %+v %v, %d left", res, err, left())
	}

	// Taken back first, by a refund or a lost dispute, then paid: recorded
	// taken back. The member's request it carried stays open, unanswered.
	req, _ := ledger.Ask(ctx, packs.Request{TenantID: tt.ID, AskedBy: "member", Pack: "rayo", CreatedAt: now.AddDate(0, 0, -1), ExpiresAt: now.AddDate(0, 0, 9)})
	for name, first := range map[string]billing.Event{"refund": refund("evt_r", "pi_r"), "dispute": dispute("evt_d", "pi_d", "lost")} {
		res, err := p.Process(ctx, first)
		if err != nil || res.Ignored || !strings.Contains(res.Action, "kept") {
			t.Fatalf("%s first: %+v %v", name, res, err)
		}
		paid := packEvent("evt_paid_"+name, "checkout.session.completed", tt.ID, "rayo", first.Data.Object.PaymentIntent, "paid")
		paid.Data.Object.Metadata[billing.MetaRequest] = req.ID
		if _, err := p.Process(ctx, paid); err != nil {
			t.Fatalf("%s, then paid: %v", name, err)
		}
		if left() != 0 {
			t.Fatalf("%s came first, yet the pack counts: %d left", name, left())
		}
	}
	if r, _ := ledger.Get(ctx, tt.ID, req.ID, now); r.Status != packs.RequestOpen {
		t.Fatalf("a pack taken back answered the request: %+v", r)
	}
	if ev := told.all(); len(ev) != 0 {
		t.Fatalf("told of a pack taken back: %+v", ev)
	}
	// A pack paid later on another payment counts as usual.
	if _, err := p.Process(ctx, packEvent("evt_b", "checkout.session.completed", tt.ID, "rayo", "pi_b", "paid")); err != nil || left() != 70 {
		t.Fatalf("another payment: %v, %d left", err, left())
	}
}

// A Stripe subscription sets the billing source; one that ends clears it.
// On an account Apple bills, a Stripe subscription that ends ends nothing.
// The retired task overage price is dropped on the subscription's update.
func TestSubscriptionsSetTheBillingSource(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	subs := &droppingSubs{fakeSubs: fakeSubs{subs: map[string]billing.Subscription{}}}
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithSubscriptions(subs).WithClock(func() time.Time { return now }).
		WithTierPrices(billing.TierPrices{soloPrice: tenant.TierSolo})
	start, end := now.AddDate(0, 0, -1), now.AddDate(0, 1, -1)

	active := sub("sub_1", tt.ID, "active", billing.PriceSoloMonthly, 1, time.Time{}, start, end)
	old := billing.SubscriptionItem{ID: "si_task"}
	old.Price.LookupKey = billing.PriceTaskOverage
	active.Items.Data = append(active.Items.Data, old)
	subs.subs["sub_1"] = active
	if _, err := p.Process(ctx, subEvent("evt_1", "customer.subscription.updated", "sub_1")); err != nil {
		t.Fatal(err)
	}
	if got := metaOf(t, store, tt.ID, tenant.MetadataKeyBillingSource); got != "stripe" {
		t.Fatalf("source: %q", got)
	}
	if len(subs.dropped) != 1 || subs.dropped[0] != "sub_1" {
		t.Fatalf("task overage dropped from %v", subs.dropped)
	}

	subs.subs["sub_1"] = sub("sub_1", tt.ID, "canceled", billing.PriceSoloMonthly, 1, time.Time{}, start, end)
	if _, err := p.Process(ctx, subEvent("evt_2", "customer.subscription.deleted", "sub_1")); err != nil {
		t.Fatal(err)
	}
	got, _ := store.Get(ctx, tt.ID)
	if tenant.BillingSourceOf(got) != tenant.BillingNone {
		t.Fatalf("an ended plan keeps its source: %q", tenant.BillingSourceOf(got))
	}

	// The account moved to the app: Apple bills its Solo now.
	for k, v := range map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple"} {
		if err := store.SetMetadata(ctx, tt.ID, k, v); err != nil {
			t.Fatal(err)
		}
	}
	if res, err := p.Process(ctx, subEvent("evt_3", "customer.subscription.deleted", "sub_1")); err != nil || !res.Ignored {
		t.Fatalf("an old Stripe subscription ending: %+v %v", res, err)
	}
	if l := planOf(t, store, tt.ID); l.Canonical != tenant.PlanSolo || metaOf(t, store, tt.ID, tenant.MetadataKeyBillingSource) != "apple" {
		t.Fatalf("Apple's plan was ended by Stripe: %+v", l)
	}
}

type droppingSubs struct {
	fakeSubs
	dropped []string
}

func (d *droppingSubs) DropTaskOverage(_ context.Context, s billing.Subscription) (bool, error) {
	for _, it := range s.Items.Data {
		if it.Price.LookupKey == billing.PriceTaskOverage {
			d.dropped = append(d.dropped, s.ID)
			return true, nil
		}
	}
	return false, nil
}

// stripeAPI is Stripe's REST API as the client calls it, recording each
// request's method, path and form.
type stripeAPI struct {
	mu    sync.Mutex
	calls []stripeCall
	sub   string // the subscription GET answers with
	// failDelete makes every DELETE fail, as when Stripe refuses it.
	failDelete bool
	// missing are lookup keys Stripe has no active price for.
	missing map[string]bool
	// prices are the active price Stripe has on a lookup key, in full; a key
	// with none here answers with its ID alone.
	prices map[string]map[string]any
}

type stripeCall struct {
	method, path string
	form         url.Values
}

func (s *stripeAPI) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	form, _ := url.ParseQuery(string(body))
	if r.Method == http.MethodGet {
		form = r.URL.Query()
	}
	s.mu.Lock()
	s.calls = append(s.calls, stripeCall{r.Method, r.URL.Path, form})
	s.mu.Unlock()
	switch {
	case s.failDelete && r.Method == http.MethodDelete:
		w.WriteHeader(http.StatusBadRequest)
		_, _ = io.WriteString(w, `{"error": {"message": "refused"}}`)
	case r.URL.Path == "/v1/prices" && s.missing[form.Get("lookup_keys[]")]:
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{}})
	case r.URL.Path == "/v1/prices" && s.prices[form.Get("lookup_keys[]")] != nil:
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]any{s.prices[form.Get("lookup_keys[]")]}})
	case r.URL.Path == "/v1/prices":
		_ = json.NewEncoder(w).Encode(map[string]any{"data": []map[string]string{{"id": "price_" + form.Get("lookup_keys[]")}}})
	case r.URL.Path == "/v1/checkout/sessions":
		_ = json.NewEncoder(w).Encode(map[string]string{"url": "https://checkout.stripe.test/s"})
	case strings.HasPrefix(r.URL.Path, "/v1/subscriptions/"):
		_, _ = io.WriteString(w, s.sub)
	default:
		_, _ = io.WriteString(w, "{}")
	}
}

func (s *stripeAPI) find(method, path string) []stripeCall {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []stripeCall
	for _, c := range s.calls {
		if c.method == method && c.path == path {
			out = append(out, c)
		}
	}
	return out
}

// A new subscription carries the plan and the action overage price only;
// a pack's checkout is a one-time payment that carries the account, the
// pack and the request it answers; the retired task overage price is
// dropped from an existing subscription when its seats change.
func TestStripeCheckoutsAndTheRetiredTaskPrice(t *testing.T) {
	ctx := context.Background()
	api := &stripeAPI{sub: `{"id": "sub_1", "items": {"data": [
		{"id": "si_team", "quantity": 2, "price": {"lookup_key": "kiff_team_monthly"}},
		{"id": "si_task", "price": {"lookup_key": "kiff_task_overage"}},
		{"id": "si_action", "price": {"lookup_key": "kiff_action_overage"}}]}}`}
	srv := httptest.NewServer(api)
	defer srv.Close()
	s := billing.NewStripe("sk_test_x", billing.WithAPIBase(srv.URL))

	// Company: its seats, at least one, and both metered prices.
	if _, err := s.CreateCheckout(ctx, billing.Checkout{TenantID: "t1", Plan: "team", SuccessURL: "https://app/ok", CancelURL: "https://app/no"}); err != nil {
		t.Fatal(err)
	}
	sessions := api.find(http.MethodPost, "/v1/checkout/sessions")
	if len(sessions) != 1 {
		t.Fatalf("sessions: %+v", sessions)
	}
	f := sessions[0].form
	if f.Get("line_items[0][price]") != "price_kiff_team_monthly" || f.Get("line_items[0][quantity]") != "1" ||
		f.Get("line_items[1][price]") != "price_kiff_action_overage" || f.Get("line_items[2][price]") != "price_kiff_credit_overage" ||
		f.Get("line_items[3][price]") != "" {
		t.Fatalf("subscription items: %v", f)
	}
	if f.Get("subscription_data[metadata][kiff_apple_credit]") != "" {
		t.Fatalf("a plain checkout marked an apple credit: %v", f)
	}
	// Japan's seller notice is on Stripe's page, above the pay button, for
	// every web sale.
	if f.Get("custom_text[submit][message]") != billing.JapanNotice || !strings.Contains(billing.JapanNotice, "(https://kiff.dev/legal/japan)") ||
		!strings.Contains(billing.JapanNotice, "(https://kiff.dev/terms)") || !strings.Contains(billing.JapanNotice, "(https://kiff.dev/legal/japan/ja)") {
		t.Fatalf("a subscription's checkout without Japan's notice: %q", f.Get("custom_text[submit][message]"))
	}

	// Team on the App Store Solo days already paid for: they end the trial,
	// and the subscription says they're a credit.
	until := time.Date(2026, 11, 8, 9, 0, 0, 0, time.UTC)
	if _, err := s.CreateCheckout(ctx, billing.Checkout{TenantID: "t1", Plan: "team", Seats: 3, TrialEnd: until, AppleCredit: true,
		SuccessURL: "https://app/ok", CancelURL: "https://app/no"}); err != nil {
		t.Fatal(err)
	}
	if f := api.find(http.MethodPost, "/v1/checkout/sessions")[1].form; f.Get("subscription_data[trial_end]") != strconv.FormatInt(until.Unix(), 10) ||
		f.Get("subscription_data[metadata][kiff_apple_credit]") != "1" {
		t.Fatalf("credited team: %v", f)
	}

	if _, err := s.CreatePackCheckout(ctx, billing.PackCheckout{TenantID: "t1", Pack: "rayo", PriceID: "price_kiff_pack_rayo", RequestID: "pr_1", AnsweredBy: "admin",
		SuccessURL: "https://app/ok", CancelURL: "https://app/no"}); err != nil {
		t.Fatal(err)
	}
	f = api.find(http.MethodPost, "/v1/checkout/sessions")[2].form
	for k, want := range map[string]string{
		"mode": "payment", "line_items[0][price]": "price_kiff_pack_rayo", "line_items[0][quantity]": "1",
		"metadata[kiff_tenant]": "t1", "metadata[kiff_pack]": "rayo", "metadata[kiff_request]": "pr_1",
		"payment_intent_data[metadata][kiff_pack]": "rayo", "payment_intent_data[metadata][kiff_tenant]": "t1",
		"customer_creation": "always", "automatic_tax[enabled]": "true",
		"custom_text[submit][message]": billing.JapanNotice,
	} {
		if got := f.Get(k); got != want {
			t.Errorf("%s = %q, want %q", k, got, want)
		}
	}
	if f.Get("subscription_data[metadata][kiff_tenant]") != "" {
		t.Error("a pack's checkout made a subscription")
	}

	if err := s.SetSeats(ctx, "sub_1", 3); err != nil {
		t.Fatal(err)
	}
	if got := api.find(http.MethodDelete, "/v1/subscription_items/si_task"); len(got) != 1 || got[0].form.Get("proration_behavior") != "none" {
		t.Fatalf("task overage not dropped: %+v", api.calls)
	}
	if got := api.find(http.MethodPost, "/v1/subscription_items/si_team"); len(got) != 1 || got[0].form.Get("quantity") != "3" {
		t.Fatalf("seats: %+v", got)
	}
	if got := api.find(http.MethodDelete, "/v1/subscription_items/si_action"); len(got) != 0 {
		t.Fatal("the action overage price was dropped")
	}
	// A Company subscription from before credits gains the credit overage.
	if got := api.find(http.MethodPost, "/v1/subscription_items"); len(got) != 1 || got[0].form.Get("subscription") != "sub_1" ||
		got[0].form.Get("price") != "price_kiff_credit_overage" || got[0].form.Get("proration_behavior") != "none" {
		t.Fatalf("credit overage not added: %+v", got)
	}
	// Solo on the web (one offering everywhere): its one monthly price, and
	// nothing else; a plan KIFF doesn't sell opens nothing.
	if _, err := s.CreateCheckout(ctx, billing.Checkout{TenantID: "t1", Plan: "solo", PriceID: "price_solo_pinned", SuccessURL: "https://app/ok", CancelURL: "https://app/no"}); err != nil {
		t.Fatalf("Solo on the web: %v", err)
	}
	if f := api.find(http.MethodPost, "/v1/checkout/sessions")[len(api.find(http.MethodPost, "/v1/checkout/sessions"))-1].form; f.Get("line_items[0][price]") != "price_solo_pinned" ||
		f.Get("line_items[0][quantity]") != "1" || f.Get("line_items[1][price]") != "" || f.Get("mode") != "subscription" {
		t.Fatalf("Solo's checkout: %v", f)
	}
	// Every checkout, a plan's or a pack's, offers a card and nothing else,
	// whatever the Stripe account has switched on, and never a promotion code.
	for i, c := range api.find(http.MethodPost, "/v1/checkout/sessions") {
		if got := c.form["payment_method_types[0]"]; len(got) != 1 || got[0] != "card" {
			t.Errorf("checkout %d (%s): payment_method_types[0] = %v, want card only", i, c.form.Get("mode"), got)
		}
		for k := range c.form {
			if (strings.HasPrefix(k, "payment_method_types[") && k != "payment_method_types[0]") || k == "allow_promotion_codes" {
				t.Errorf("checkout %d (%s) sets %s", i, c.form.Get("mode"), k)
			}
		}
	}
	// Solo with no pinned price opens nothing.
	if _, err := s.CreateCheckout(ctx, billing.Checkout{TenantID: "t1", Plan: "solo", SuccessURL: "https://app/ok", CancelURL: "https://app/no"}); err == nil {
		t.Fatal("Solo was opened with no pinned price")
	}
	if _, err := s.CreateCheckout(ctx, billing.Checkout{TenantID: "t1", Plan: "solo_free", SuccessURL: "https://app/ok", CancelURL: "https://app/no"}); err == nil {
		t.Fatal("a plan KIFF doesn't sell was opened")
	}
}

// Company is never sold without its credit overage: a catalog without the
// price fails the checkout, and nothing is opened.
func TestCompanyCheckoutNeedsTheCreditOverage(t *testing.T) {
	api := &stripeAPI{missing: map[string]bool{billing.PriceCreditOverage: true}}
	srv := httptest.NewServer(api)
	defer srv.Close()
	s := billing.NewStripe("sk_test_x", billing.WithAPIBase(srv.URL))
	if _, err := s.CreateCheckout(context.Background(), billing.Checkout{TenantID: "t1", Plan: "team", Seats: 2,
		SuccessURL: "https://app/ok", CancelURL: "https://app/no"}); err == nil {
		t.Fatal("a Company checkout opened without the credit overage price")
	}
	if got := api.find(http.MethodPost, "/v1/checkout/sessions"); len(got) != 0 {
		t.Fatalf("a session was opened: %+v", got)
	}
}

// Dropping the retired task overage price never holds a seat change back:
// Stripe refusing it still leaves the seats set, and says so.
func TestSeatsAreSetWhenTheTaskOverageCantBeDropped(t *testing.T) {
	ctx := context.Background()
	api := &stripeAPI{failDelete: true, sub: `{"id": "sub_1", "items": {"data": [
		{"id": "si_team", "quantity": 2, "price": {"lookup_key": "kiff_team_monthly"}},
		{"id": "si_task", "price": {"lookup_key": "kiff_task_overage"}}]}}`}
	srv := httptest.NewServer(api)
	defer srv.Close()
	s := billing.NewStripe("sk_test_x", billing.WithAPIBase(srv.URL))
	err := s.SetSeats(ctx, "sub_1", 4)
	if err == nil || !strings.Contains(err.Error(), "the seats are set") {
		t.Fatalf("err = %v", err)
	}
	if got := api.find(http.MethodPost, "/v1/subscription_items/si_team"); len(got) != 1 || got[0].form.Get("quantity") != "4" {
		t.Fatalf("seats: %+v", api.calls)
	}
}

// The prices kiff.dev sells at are pinned at boot only as KIFF sells them: a
// pack's lookup key's one active price, one-time, at exactly the pack table's
// amount and currency, VAT included; Solo's three monthly, VAT included. Any
// other is left out, so it's never sold or granted on the web.
func TestWebPricesArePinnedOnlyAsKIFFSellsThem(t *testing.T) {
	ctx := context.Background()
	oneTime := func(id string, amount int, currency, tax string) map[string]any {
		return map[string]any{"id": id, "type": "one_time", "unit_amount": amount, "currency": currency, "tax_behavior": tax}
	}
	monthly := func(id, tax, interval string) map[string]any {
		return map[string]any{"id": id, "type": "recurring", "unit_amount": 1249, "currency": "eur", "tax_behavior": tax,
			"recurring": map[string]any{"interval": interval, "interval_count": 1}}
	}
	api := &stripeAPI{missing: map[string]bool{"kiff_credits_gone": true}, prices: map[string]map[string]any{
		"kiff_credits_500":           oneTime("price_500", 1149, "eur", "inclusive"),
		"kiff_credits_1500":          oneTime("price_1500", 999, "eur", "inclusive"),  // moved to a lower price
		"kiff_credits_5000":          oneTime("price_5000", 8499, "eur", "exclusive"), // VAT on top
		"kiff_credits_usd":           oneTime("price_usd", 1149, "usd", "inclusive"),  // another currency
		"kiff_credits_sub":           monthly("price_sub", "inclusive", "month"),      // not one-time
		billing.PriceSoloMonthly:     monthly("price_solo", "inclusive", "month"),
		billing.PriceSoloPlusMonthly: monthly("price_plus", "unspecified", "month"), // VAT not said
		billing.PriceSoloMaxMonthly:  monthly("price_max", "inclusive", "year"),     // yearly
	}}
	srv := httptest.NewServer(api)
	defer srv.Close()
	s := billing.NewStripe("sk_test_x", billing.WithAPIBase(srv.URL))
	pack := func(id, key string, amount int, currency string, once bool) packs.Pack {
		return packs.Pack{ID: id, Credits: 500, StripePrice: key, Amount: amount, Currency: currency, Once: once}
	}
	got, packAmounts, err := s.ResolvePackPrices(ctx, []packs.Pack{
		pack("credits-500", "kiff_credits_500", 1149, "eur", false),
		pack("credits-1500", "kiff_credits_1500", 2999, "eur", false),
		pack("credits-5000", "kiff_credits_5000", 8499, "eur", false),
		pack("credits-usd", "kiff_credits_usd", 1149, "eur", false),
		pack("credits-sub", "kiff_credits_sub", 1249, "eur", false),
		pack("credits-gone", "kiff_credits_gone", 100, "eur", false),
		pack("credits-noamount", "kiff_credits_500", 0, "", false),
		pack("credits-once", "kiff_credits_500", 1149, "eur", true),
		pack("credits-app", "", 1149, "eur", false),
	})
	if err == nil || len(got) != 1 || got["price_500"] != "credits-500" {
		t.Fatalf("packs: %v %v", got, err)
	}
	tiers, tierAmounts, err := s.ResolveTierPrices(ctx)
	if err == nil || len(tiers) != 1 || tiers["price_solo"] != tenant.TierSolo {
		t.Fatalf("solo: %v %v", tiers, err)
	}
	// Each pinned price's amount is read with it, so the price shown is the one charged.
	if len(packAmounts) != 1 || packAmounts["credits-500"] != (billing.Amount{Minor: 1149, Currency: "EUR"}) ||
		len(tierAmounts) != 1 || tierAmounts["solo"] != (billing.Amount{Minor: 1249, Currency: "EUR"}) {
		t.Fatalf("amounts: %v %v", packAmounts, tierAmounts)
	}
	if id, ok := tiers.IDFor("solo"); !ok || id != "price_solo" {
		t.Fatalf("solo's id: %q %v", id, ok)
	}
	for _, plan := range []string{"solo_plus", "solo_max", "team", ""} {
		if _, ok := tiers.IDFor(plan); ok {
			t.Fatalf("%s pinned", plan)
		}
	}
}

// A partial refund of a pack of credits takes back that share of its credits
// : rounded up, by what has been refunded of the
// charge in all, so a redelivered refund takes nothing more, and never more
// than the pack has left. A lost dispute after it takes back only what the
// refund didn't (point 5).
func TestCreditPackPartlyRefundedThenDisputed(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 23, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	ledger := packs.NewMemory()
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithPacks(ledger, catalog(t)).WithCredits(ledger).
		WithPackPrices(billing.PackPrices{"price_c1500": "credits-1500"}, fakeLines{"cs_evt_paid": {"price_c1500"}}).
		WithClock(func() time.Time { return now })
	paid := packEvent("evt_paid", "checkout.session.completed", tt.ID, "credits-1500", "pi_1", "paid")
	paid.Data.Object.AmountTotal, paid.Data.Object.Currency = 2984, "eur"
	if _, err := p.Process(ctx, paid); err != nil {
		t.Fatal(err)
	}
	left := func() (n int64) {
		cs, _ := ledger.CreditPacks(ctx, tt.ID)
		for _, c := range cs {
			n += c.CreditsLeft
		}
		return n
	}
	refund := func(id string, refunded int64, full bool) billing.Event {
		var e billing.Event
		e.ID, e.Type = id, "charge.refunded"
		e.Data.Object.PaymentIntent, e.Data.Object.Amount, e.Data.Object.AmountRefunded, e.Data.Object.Refunded = "pi_1", 2984, refunded, full
		return e
	}
	// A third refunded: ceil(1000 × 1500 / 2984) = 503 credits back.
	if res, err := p.Process(ctx, refund("evt_r1", 1000, false)); err != nil || res.Action != "pack partly refunded" || left() != 997 {
		t.Fatalf("a third: %+v %v, %d left", res, err, left())
	}
	// The same refund again (redelivered): nothing more.
	if res, err := p.Process(ctx, refund("evt_r1b", 1000, false)); err != nil || left() != 997 {
		t.Fatalf("redelivered: %+v %v, %d left", res, err, left())
	}
	// 900 credits spent meanwhile: they stay spent.
	ledger.DrawCredits(tt.ID, 900, now)
	if left() != 97 {
		t.Fatalf("after drawing: %d left", left())
	}
	// Another third refunded (2000 of 2984 in all): its share is 503 more, but
	// only 97 are left, so 97 come back and none goes below nothing.
	if _, err := p.Process(ctx, refund("evt_r2", 2000, false)); err != nil || left() != 0 {
		t.Fatalf("two thirds: %v, %d left", err, left())
	}
	// A lost dispute on what's still unrefunded takes back nothing further.
	var lost billing.Event
	lost.ID, lost.Type = "evt_d", "charge.dispute.closed"
	lost.Data.Object.ID, lost.Data.Object.PaymentIntent, lost.Data.Object.Status = "du_1", "pi_1", "lost"
	if _, err := p.Process(ctx, lost); err != nil || left() != 0 {
		t.Fatalf("dispute after refunds: %v, %d left", err, left())
	}
}

// A partial refund before a dispute, with nothing spent: the dispute takes
// back exactly what the refund left, and the two together take the whole pack.
func TestCreditPackPartlyRefundedThenDisputedUnspent(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 2, 23, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	ledger := packs.NewMemory()
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithPacks(ledger, catalog(t)).WithCredits(ledger).
		WithPackPrices(billing.PackPrices{"price_c500": "credits-500"}, fakeLines{"cs_evt_paid": {"price_c500"}}).
		WithClock(func() time.Time { return now })
	paid := packEvent("evt_paid", "checkout.session.completed", tt.ID, "credits-500", "pi_2", "paid")
	paid.Data.Object.AmountTotal, paid.Data.Object.Currency = 1170, "eur"
	if _, err := p.Process(ctx, paid); err != nil {
		t.Fatal(err)
	}
	cs, _ := ledger.CreditPacks(ctx, tt.ID)
	if len(cs) != 1 || cs[0].CreditsLeft != 500 {
		t.Fatalf("paid: %+v", cs)
	}
	var r billing.Event
	r.ID, r.Type = "evt_r", "charge.refunded"
	r.Data.Object.PaymentIntent, r.Data.Object.Amount, r.Data.Object.AmountRefunded = "pi_2", 1170, 575
	if _, err := p.Process(ctx, r); err != nil {
		t.Fatal(err)
	}
	cs, _ = ledger.CreditPacks(ctx, tt.ID)
	if len(cs) != 1 || cs[0].CreditsLeft != 254 { // ceil(575 × 500 / 1170) = 246 back
		t.Fatalf("half refunded: %+v", cs)
	}
	var lost billing.Event
	lost.ID, lost.Type = "evt_d", "charge.dispute.closed"
	lost.Data.Object.ID, lost.Data.Object.PaymentIntent, lost.Data.Object.Status = "du_2", "pi_2", "lost"
	if res, err := p.Process(ctx, lost); err != nil || res.Action != "pack dispute lost" {
		t.Fatalf("dispute: %+v %v", res, err)
	}
	if cs, _ = ledger.CreditPacks(ctx, tt.ID); len(cs) != 0 {
		t.Fatalf("after the dispute, credits left: %+v", cs)
	}
}

// A partial refund whose event comes before the pack's checkout (Stripe sends
// events in no set order) isn't lost: its share is kept, and the pack is
// recorded with it taken back (A5).
func TestCreditPackPartlyRefundedBeforeItsCheckout(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 4, 16, 0, 0, 0, time.UTC)
	store, tt := newTenantStoreWith(t, "acme")
	ledger := packs.NewMemory()
	p := billing.NewProcessor(billing.NewMemoryStore(), store, nil).WithPacks(ledger, catalog(t)).WithCredits(ledger).
		WithPackPrices(billing.PackPrices{"price_c1500": "credits-1500"}, fakeLines{"cs_evt_paid": {"price_c1500"}}).
		WithClock(func() time.Time { return now })
	refund := func(id string, refunded int64) billing.Event {
		var e billing.Event
		e.ID, e.Type = id, "charge.refunded"
		e.Data.Object.PaymentIntent, e.Data.Object.Amount, e.Data.Object.AmountRefunded = "pi_early", 2984, refunded
		return e
	}
	res, err := p.Process(ctx, refund("evt_r1", 1000))
	if err != nil || res.Ignored || res.Action != "pack partly refunded before its payment; kept" {
		t.Fatalf("refund first: %+v %v", res, err)
	}
	paid := packEvent("evt_paid", "checkout.session.completed", tt.ID, "credits-1500", "pi_early", "paid")
	paid.Data.Object.AmountTotal, paid.Data.Object.Currency = 2984, "eur"
	if res, err = p.Process(ctx, paid); err != nil || res.Action != "pack" {
		t.Fatalf("paid: %+v %v", res, err)
	}
	left := func() (n int64) {
		cs, _ := ledger.CreditPacks(ctx, tt.ID)
		for _, c := range cs {
			n += c.CreditsLeft
		}
		return n
	}
	// ceil(1000 × 1500 / 2984) = 503 taken at the grant.
	if left() != 997 {
		t.Fatalf("recorded with the refund's share taken: %d left", left())
	}
	// The refund redelivered after the pack: nothing more. A later refund
	// (two thirds in all) takes only its own share.
	if _, err := p.Process(ctx, refund("evt_r1b", 1000)); err != nil || left() != 997 {
		t.Fatalf("redelivered: %v, %d left", err, left())
	}
	if res, err := p.Process(ctx, refund("evt_r2", 2000)); err != nil || res.Action != "pack partly refunded" || left() != 494 {
		t.Fatalf("two thirds: %+v %v, %d left", res, err, left())
	}
}
