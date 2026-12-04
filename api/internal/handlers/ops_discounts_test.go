package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/operatoraudit"
	"github.com/kiff/cloud/api/internal/receipt"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/usage"
)

// fakeRateStripe records what a rate asks of Stripe, and refuses a step when told to.
type fakeRateStripe struct {
	mu     sync.Mutex
	prices map[string]billing.CoveredPrice
	calls  []string
	fail   map[string]error
}

func (f *fakeRateStripe) did(s string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.calls = append(f.calls, s)
}

func (f *fakeRateStripe) failed(step string) error { return f.fail[step] }

func (f *fakeRateStripe) CoveredPrices(_ context.Context, ids, keys []string) ([]billing.CoveredPrice, error) {
	if err := f.failed("prices"); err != nil {
		return nil, err
	}
	var out []billing.CoveredPrice
	for _, id := range append(append([]string{}, ids...), keys...) {
		p, ok := f.prices[id]
		if !ok {
			return nil, errors.New("no such price " + id)
		}
		out = append(out, p)
	}
	return out, nil
}

func (f *fakeRateStripe) CreateDiscountCoupon(_ context.Context, c billing.DiscountCoupon) (string, error) {
	f.did("coupon " + c.Discount.ID + " " + strings.Join(c.Products, ",") + " " + c.Name)
	if err := f.failed("coupon"); err != nil {
		return "", err
	}
	return "co_" + c.Discount.ID, nil
}

func (f *fakeRateStripe) DeleteDiscountCoupon(_ context.Context, id string) error {
	f.did("delete " + id)
	return f.failed("delete")
}

func (f *fakeRateStripe) ApplyDiscount(_ context.Context, sub string, d billing.Discount) error {
	f.did("apply " + sub + " " + d.CouponID)
	return f.failed("apply")
}

func (f *fakeRateStripe) RemoveDiscount(_ context.Context, sub string, d billing.Discount) error {
	f.did("remove " + sub + " " + d.CouponID)
	return f.failed("remove")
}

type rateRig struct {
	mux    *http.ServeMux
	key    *opsKey
	rates  *billing.MemoryDiscounts
	stripe *fakeRateStripe
	audit  *operatoraudit.MemoryStore
	id     string
	on     bool
}

// newRateRig is /ops with rates on, a money operator's passkey, and one account Stripe bills for Solo on sub_1.
func newRateRig(t *testing.T, audit operatoraudit.Store, meta map[string]string) *rateRig {
	t.Helper()
	ctx := context.Background()
	tenants := tenant.NewMemoryStore()
	id := tenant.NewID()
	if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "acme", DisplayName: "Acme", Status: tenant.StatusActive}); err != nil {
		t.Fatal(err)
	}
	for k, v := range map[string]string{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe", billing.MetaStripeSubscriptionID: "sub_1"} {
		if over, ok := meta[k]; ok {
			v = over
		}
		_ = tenants.SetMetadata(ctx, id, k, v)
	}
	r := &rateRig{key: newOpsKey(t), rates: billing.NewMemoryDiscounts(), id: id, on: true, stripe: &fakeRateStripe{fail: map[string]error{}, prices: map[string]billing.CoveredPrice{
		"price_solo":             {ID: "price_solo", Product: "prod_solo", UnitAmount: 1245, Currency: "eur"},
		"price_plus":             {ID: "price_plus", Product: "prod_solo", UnitAmount: 4890, Currency: "eur"},
		billing.PriceTeamMonthly: {ID: "price_team", Product: "prod_team", UnitAmount: 1050, Currency: "eur"},
		"price_c1000":            {ID: "price_c1000", Product: "prod_c1000", UnitAmount: 2180, Currency: "eur"},
	}}}
	if a, ok := audit.(*operatoraudit.MemoryStore); ok {
		r.audit = a
	}
	h := NewOpsHandler([]string{opsSubject, "ops-2"}, tenants, usage.NewMemoryStore(), receipt.NewMemoryStore(), nil, nil, nil,
		WithOpsControlPlane(audit, &recordingResetter{}), r.key.option(),
		WithOpsDiscounts(r.rates, r.stripe, billing.TierPrices{"price_solo": tenant.TierSolo, "price_plus": tenant.TierPlus},
			billing.PackPrices{"price_c1000": "credits-1000"}, func(context.Context) bool { return r.on }))
	r.mux = http.NewServeMux()
	h.Register(r.mux)
	return r
}

func (r *rateRig) set(t *testing.T, body string) (int, map[string]any) {
	t.Helper()
	rec := r.key.post(t, r.mux, "/v1/ops/tenants/"+r.id+"/discount", body)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func endsOn(months int) string { return time.Now().UTC().AddDate(0, months, 0).Format(time.DateOnly) }

// Invariant: a rate is set only as the owner said yes to: 5% to 50% in steps of 5, at most 12 months, no covered price ending in
// 98 or 99, one at a time, on an account kiff.dev bills; with its audit entry first, and Stripe's coupon on the products it covers
// Category: money
// Attack: an operator sets 33%, 45% (a pack at €11.99), a rate for two years, a second rate on top, or one on an account a store
// bills; or the rate is charged without its audit entry
// Refused: 400 for the rules, 409 for a second rate or a store's account; nothing kept and nothing asked of Stripe
func TestOps_SetsARateAsTheOwnerSaidYes(t *testing.T) {
	t.Parallel()
	r := newRateRig(t, operatoraudit.NewMemoryStore(), nil)
	for name, body := range map[string]string{
		"33%":               `{"rate":33,"covers":"both","ends_on":"` + endsOn(3) + `","why":"nonprofit","reason":"x"}`,
		"55%":               `{"rate":55,"covers":"both","ends_on":"` + endsOn(3) + `","why":"nonprofit","reason":"x"}`,
		"45%, a pack at 99": `{"rate":45,"covers":"packs","ends_on":"` + endsOn(3) + `","why":"nonprofit","reason":"x"}`,
		"5%, a seat at 98":  `{"rate":5,"covers":"plan","ends_on":"` + endsOn(3) + `","why":"nonprofit","reason":"x"}`,
		"13 months":         `{"rate":20,"covers":"both","ends_on":"` + endsOn(13) + `","why":"nonprofit","reason":"x"}`,
		"ended already":     `{"rate":20,"covers":"both","ends_on":"2020-01-01","why":"nonprofit","reason":"x"}`,
		"no reason":         `{"rate":20,"covers":"both","ends_on":"` + endsOn(3) + `","why":"nonprofit"}`,
		"another why":       `{"rate":20,"covers":"both","ends_on":"` + endsOn(3) + `","why":"friend","reason":"x"}`,
		"covers nothing":    `{"rate":20,"covers":"seats","ends_on":"` + endsOn(3) + `","why":"nonprofit","reason":"x"}`,
		"a promotion code":  `{"rate":20,"covers":"both","ends_on":"` + endsOn(3) + `","why":"nonprofit","reason":"x","code":"SAVE20"}`,
	} {
		if code, out := r.set(t, body); code != http.StatusBadRequest {
			t.Fatalf("%s: %d %v", name, code, out)
		}
	}
	if len(r.stripe.calls) != 0 {
		t.Fatalf("Stripe asked: %v", r.stripe.calls)
	}
	if _, open, _ := r.rates.Open(context.Background(), r.id); open {
		t.Fatal("a refused rate was kept")
	}

	// 20% on both, to the end of a day: kept, audited, a coupon on the plan's and the packs' products, on the subscription.
	code, out := r.set(t, `{"rate":20,"covers":"both","ends_on":"`+endsOn(3)+`","why":"nonprofit","reason":"a school"}`)
	if code != http.StatusOK {
		t.Fatalf("20%%: %d %v", code, out)
	}
	d, open, _ := r.rates.Open(context.Background(), r.id)
	ends, _ := time.Parse(time.DateOnly, endsOn(3))
	if !open || d.Rate != 20 || d.Covers != billing.CoversBoth || !d.EndsAt.Equal(ends.AddDate(0, 0, 1)) || d.CouponID != "co_"+d.ID || d.SetBy != opsSubject {
		t.Fatalf("kept: %+v", d)
	}
	want := []string{"coupon " + d.ID + " prod_c1000,prod_solo,prod_team 20% off, until " + ends.Format("2 Jan 2006"), "apply sub_1 co_" + d.ID}
	if strings.Join(r.stripe.calls, "|") != strings.Join(want, "|") {
		t.Fatalf("Stripe:\n got %v\nwant %v", r.stripe.calls, want)
	}
	entries, _ := r.audit.List(context.Background(), r.id, 10)
	if len(entries) != 1 || entries[0].Action != operatoraudit.ActionDiscountSet || entries[0].Reason != "a school" || entries[0].Metadata["discount"] != d.ID {
		t.Fatalf("audit: %+v", entries)
	}
	// A second, while it's open: refused.
	if code, _ := r.set(t, `{"rate":10,"covers":"packs","ends_on":"`+endsOn(2)+`","why":"partner","reason":"x"}`); code != http.StatusConflict {
		t.Fatalf("a second rate: %d", code)
	}
	// Read back.
	rec := doOpsGetAs(r, "/v1/ops/tenants/"+r.id+"/discount")
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), `"rate":20`) {
		t.Fatalf("read: %d %s", rec.Code, rec.Body.String())
	}

	// An account a store bills, or an internal one: refused before Stripe.
	for _, meta := range []map[string]string{{tenant.MetadataKeyBillingSource: "google"}, {tenant.MetadataKeyBillingSource: "apple"}, {tenant.MetadataKeyPlan: "internal"}} {
		s := newRateRig(t, operatoraudit.NewMemoryStore(), meta)
		if code, out := s.set(t, `{"rate":20,"covers":"packs","ends_on":"`+endsOn(3)+`","why":"nonprofit","reason":"x"}`); code != http.StatusConflict || len(s.stripe.calls) != 0 {
			t.Fatalf("%v: %d %v %v", meta, code, out, s.stripe.calls)
		}
	}
	// Packs only, on an account with no subscription: a coupon on the packs' products, nothing on a subscription.
	p := newRateRig(t, operatoraudit.NewMemoryStore(), map[string]string{billing.MetaStripeSubscriptionID: ""})
	if code, _ := p.set(t, `{"rate":10,"covers":"packs","ends_on":"`+endsOn(1)+`","why":"education","reason":"x"}`); code != http.StatusOK ||
		len(p.stripe.calls) != 1 || !strings.Contains(p.stripe.calls[0], " prod_c1000 10% off") {
		t.Fatalf("packs only: %d %v", code, p.stripe.calls)
	}
}

func doOpsGetAs(r *rateRig, path string) *httptestRecorder { return doOpsAs(r.mux, path, opsSubject) }

// Invariant: no rate is charged without its audit entry, and a rate Stripe refuses part of is undone, with the undoing audited
// Category: money
// Attack: the audit log failing, or Stripe refusing the subscription after the coupon was made, leaves a rate charging with no
// record, or a coupon a checkout could carry
// Refused: a failed audit keeps nothing and asks Stripe nothing; a refused step deletes the coupon and the row, audits the undoing
func TestOps_ARateIsAuditedFirstAndUndoneWhenStripeRefuses(t *testing.T) {
	t.Parallel()
	body := `{"rate":20,"covers":"both","ends_on":"` + endsOn(3) + `","why":"nonprofit","reason":"x"}`
	a := newRateRig(t, failingAudit{}, nil)
	if code, _ := a.set(t, body); code != http.StatusInternalServerError || len(a.stripe.calls) != 0 {
		t.Fatalf("a failing audit: %d %v", code, a.stripe.calls)
	}
	if _, open, _ := a.rates.Open(context.Background(), a.id); open {
		t.Fatal("a rate kept without its audit entry")
	}

	s := newRateRig(t, operatoraudit.NewMemoryStore(), nil)
	s.stripe.fail["apply"] = errors.New("card_declined")
	if code, _ := s.set(t, body); code != http.StatusBadGateway {
		t.Fatalf("Stripe refused: %d", code)
	}
	if len(s.stripe.calls) != 3 || !strings.HasPrefix(s.stripe.calls[2], "delete co_disc_") {
		t.Fatalf("undone in Stripe: %v", s.stripe.calls)
	}
	if _, open, _ := s.rates.Open(context.Background(), s.id); open {
		t.Fatal("a refused rate was kept")
	}
	entries, _ := s.audit.List(context.Background(), s.id, 10)
	if len(entries) != 2 || entries[0].Action != operatoraudit.ActionDiscountUndone && entries[1].Action != operatoraudit.ActionDiscountUndone {
		t.Fatalf("audit: %+v", entries)
	}
	// A subscription on a Stripe schedule made outside KIFF: undone the same
	// way, and the operator is told why.
	s.stripe.fail = map[string]error{"apply": errors.Join(errors.New("stripe"), billing.ErrScheduleNotKIFFs)}
	s.stripe.calls = nil
	if code, msg := s.set(t, strings.Replace(body, `"reason":"x"`, `"reason":"outside"`, 1)); code != http.StatusConflict || !strings.Contains(fmt.Sprint(msg["error"]), "outside KIFF") {
		t.Fatalf("a schedule made outside KIFF: %d %s", code, msg)
	}
	if _, open, _ := s.rates.Open(context.Background(), s.id); open || len(s.stripe.calls) != 3 || !strings.HasPrefix(s.stripe.calls[2], "delete co_disc_") {
		t.Fatalf("not undone: open %v, %v", open, s.stripe.calls)
	}
	// Ended, a new rate may be set.
	s.stripe.fail = map[string]error{}
	if code, _ := s.set(t, strings.Replace(body, `"reason":"x"`, `"reason":"again"`, 1)); code != http.StatusOK {
		t.Fatalf("after the undoing: %d", code)
	}
}

// Invariant: ending a rate is a money write, audited first, and stops Stripe charging it: off the subscription, its coupon deleted
// Category: money
// Attack: a rate ended in /ops keeps discounting the next invoice, or a checkout still carries its coupon; or another rate is
// named; or Stripe refuses and the rate reads as ended
// Refused: only the open rate by its id ends; Stripe's refusal leaves it open (502) to try again
func TestOps_EndsARate(t *testing.T) {
	t.Parallel()
	r := newRateRig(t, operatoraudit.NewMemoryStore(), nil)
	if code, _ := r.set(t, `{"rate":20,"covers":"both","ends_on":"`+endsOn(3)+`","why":"nonprofit","reason":"x"}`); code != http.StatusOK {
		t.Fatal(code)
	}
	d, _, _ := r.rates.Open(context.Background(), r.id)
	end := "/v1/ops/tenants/" + r.id + "/discount/end"
	if rec := r.key.post(t, r.mux, end, `{"discount":"disc_other","reason":"x"}`); rec.Code != http.StatusNotFound {
		t.Fatalf("another rate: %d", rec.Code)
	}
	r.stripe.calls = nil
	r.stripe.fail["remove"] = errors.New("stripe down")
	if rec := r.key.post(t, r.mux, end, `{"discount":"`+d.ID+`","reason":"x"}`); rec.Code != http.StatusBadGateway {
		t.Fatalf("Stripe refused: %d", rec.Code)
	}
	if _, open, _ := r.rates.Open(context.Background(), r.id); !open {
		t.Fatal("ended though Stripe refused")
	}
	r.stripe.fail["remove"] = billing.ErrScheduleNotKIFFs
	if rec := r.key.post(t, r.mux, end, `{"discount":"`+d.ID+`","reason":"outside"}`); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "outside KIFF") {
		t.Fatalf("a schedule made outside KIFF: %d %s", rec.Code, rec.Body.String())
	}
	if _, open, _ := r.rates.Open(context.Background(), r.id); !open {
		t.Fatal("ended though the schedule wasn't KIFF's")
	}
	r.stripe.fail = map[string]error{}
	r.stripe.calls = nil
	if rec := r.key.post(t, r.mux, end, `{"discount":"`+d.ID+`","reason":"the school closed"}`); rec.Code != http.StatusOK {
		t.Fatalf("ended: %d %s", rec.Code, rec.Body.String())
	}
	if strings.Join(r.stripe.calls, "|") != "remove sub_1 co_"+d.ID+"|delete co_"+d.ID {
		t.Fatalf("Stripe: %v", r.stripe.calls)
	}
	if got, _ := r.rates.Get(context.Background(), d.ID); got.EndedAt == nil {
		t.Fatalf("not ended: %+v", got)
	}
	entries, _ := r.audit.List(context.Background(), r.id, 10)
	n := 0
	for _, e := range entries {
		if e.Action == operatoraudit.ActionDiscountEnd {
			n++
		}
	}
	// Each try is audited before Stripe is asked: the two refused and the one
	// that ended it.
	if n != 3 {
		t.Fatalf("end entries: %d (%+v)", n, entries)
	}
}

// Invariant: rates are a money operator's, with a passkey, and only while ops_discounts is on
// Category: security
// Attack: a console operator who isn't a money operator, or a session with no passkey, sets a rate; or rates are set while the
// switch is off
// Refused: 404 off or to a non-money operator, 403 with no approval; nothing kept
func TestOps_RatesAreTheMoneyOperatorsBehindTheSwitch(t *testing.T) {
	t.Parallel()
	r := newRateRig(t, operatoraudit.NewMemoryStore(), nil)
	body := `{"rate":20,"covers":"both","ends_on":"` + endsOn(3) + `","why":"nonprofit","reason":"x"}`
	path := "/v1/ops/tenants/" + r.id + "/discount"
	if rec := doOpsPost(r.mux, path, "ops-2", body); rec.Code != http.StatusNotFound {
		t.Fatalf("not a money operator: %d", rec.Code)
	}
	rec := newRecorder()
	r.mux.ServeHTTP(rec, r.key.request(path, body, ""))
	if rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "passkey_required") {
		t.Fatalf("no passkey: %d %s", rec.Code, rec.Body.String())
	}
	r.on = false
	if code, _ := r.set(t, body); code != http.StatusNotFound {
		t.Fatalf("switch off: %d", code)
	}
	if rec := doOpsGetAs(r, path); rec.Code != http.StatusNotFound {
		t.Fatalf("switch off, read: %d", rec.Code)
	}
	if _, open, _ := r.rates.Open(context.Background(), r.id); open || len(r.stripe.calls) != 0 {
		t.Fatal("a rate was set")
	}
}
