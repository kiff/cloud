//go:build stripetest

// The tier change's checks against Stripe's test mode: what no fake can
// settle, because it's Stripe's own behaviour. A downgrade at period end
// keeps an account's rate (a), a rate ended or set while the downgrade waits
// stays ended or set (b), and the new tier's invoice carries VAT (c).
//
// They run only with the stripetest build tag and a test-mode key in
// STRIPE_TEST_KEY; a live key is refused before anything is sent:
//
//	STRIPE_TEST_KEY=rk_test_… go test -tags stripetest -run TestStripeTestMode -v ./internal/billing/
//
// Each check makes its own test clock, customer, products and prices, tagged
// with the run's id, and removes them at the end (deleting the clock removes
// its customers and their subscriptions). What a check prints is its step
// and Stripe's error code, never an id, an amount or a key: the log may be
// public.
package billing

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"
	"time"
)

const metaTestRun = "kiff_stripetest"

// testMode is a client on the test-mode key, or the test stops before
// sending anything.
func testMode(t *testing.T) *Stripe {
	t.Helper()
	key := strings.TrimSpace(os.Getenv("STRIPE_TEST_KEY"))
	if key == "" {
		t.Skip("no STRIPE_TEST_KEY")
	}
	if !strings.HasPrefix(key, "sk_test_") && !strings.HasPrefix(key, "rk_test_") {
		t.Fatal("STRIPE_TEST_KEY isn't a test-mode key: nothing was sent")
	}
	return NewStripe(key, WithHTTPClient(&http.Client{Timeout: 60 * time.Second}))
}

// must stops the check at step on err, naming Stripe's code and status only.
func must(t *testing.T, step string, err error) {
	t.Helper()
	if err == nil {
		return
	}
	var se *StripeError
	if errors.As(err, &se) {
		t.Fatalf("%s: Stripe refused it (status %d, code %q)", step, se.Status, se.Code)
	}
	t.Fatalf("%s: %v", step, redacted(err))
}

// redacted is err's text without Stripe ids, so a transport error can't
// print one.
func redacted(err error) string {
	var out []string
	for _, w := range strings.Fields(err.Error()) {
		if i := strings.Index(w, "_"); i > 1 && i < 6 && len(w) > i+8 {
			w = w[:i] + "_…"
		}
		out = append(out, w)
	}
	return strings.Join(out, " ")
}

// world is one check's own Stripe objects.
type world struct {
	s      *Stripe
	run    string
	clock  string
	now    time.Time
	hi, lo string // the prices: the tier the account has, and the lower one
	prod   string
	sub    Subscription
}

func newWorld(t *testing.T, name string) *world {
	t.Helper()
	ctx := context.Background()
	w := &world{s: testMode(t), run: name + "-" + strconv.FormatInt(time.Now().UnixNano(), 36)}
	w.now = time.Now().UTC().Truncate(time.Second)

	var clock struct {
		ID string `json:"id"`
	}
	must(t, "make the test clock", w.s.call(ctx, http.MethodPost, "/v1/test_helpers/test_clocks", url.Values{
		"frozen_time": {strconv.FormatInt(w.now.Unix(), 10)},
		"name":        {"kiff " + w.run},
	}, &clock))
	w.clock = clock.ID
	t.Cleanup(func() {
		_ = w.s.call(context.Background(), http.MethodDelete, "/v1/test_helpers/test_clocks/"+url.PathEscape(w.clock), nil, nil)
	})

	var prod struct {
		ID string `json:"id"`
	}
	must(t, "make the product", w.s.call(ctx, http.MethodPost, "/v1/products", url.Values{
		"name":                          {"KIFF test-mode check"},
		"metadata[" + metaTestRun + "]": {w.run},
	}, &prod))
	w.prod = prod.ID
	t.Cleanup(func() {
		_ = w.s.call(context.Background(), http.MethodPost, "/v1/products/"+url.PathEscape(w.prod), url.Values{"active": {"false"}}, nil)
	})
	price := func(cents int) string {
		var p struct {
			ID string `json:"id"`
		}
		must(t, "make a price", w.s.call(ctx, http.MethodPost, "/v1/prices", url.Values{
			"product":                       {w.prod},
			"currency":                      {"eur"},
			"unit_amount":                   {strconv.Itoa(cents)},
			"recurring[interval]":           {"month"},
			"tax_behavior":                  {"exclusive"},
			"metadata[" + metaTestRun + "]": {w.run},
		}, &p))
		return p.ID
	}
	w.hi, w.lo = price(4000), price(2000)

	var cust struct {
		ID string `json:"id"`
	}
	must(t, "make the customer", w.s.call(ctx, http.MethodPost, "/v1/customers", url.Values{
		"test_clock":     {w.clock},
		"payment_method": {"pm_card_visa"},
		"invoice_settings[default_payment_method]": {"pm_card_visa"},
		"address[country]":                         {"FR"},
		"address[postal_code]":                     {"75001"},
		"address[city]":                            {"Paris"},
		"address[line1]":                           {"1 rue de Rivoli"},
		"metadata[" + metaTestRun + "]":            {w.run},
	}, &cust))

	var sub struct {
		ID string `json:"id"`
	}
	must(t, "subscribe", w.s.call(ctx, http.MethodPost, "/v1/subscriptions", url.Values{
		"customer":                      {cust.ID},
		"items[0][price]":               {w.hi},
		"automatic_tax[enabled]":        {"true"},
		"metadata[" + MetaTenant + "]":  {"stripetest-" + w.run},
		"metadata[" + metaTestRun + "]": {w.run},
	}, &sub))
	w.read(t, sub.ID)
	return w
}

// read is the subscription as Stripe has it now.
func (w *world) read(t *testing.T, id string) {
	t.Helper()
	sub, err := w.s.Subscription(context.Background(), id)
	must(t, "read the subscription", err)
	w.sub = sub
}

// rate makes a 20% rate's coupon on the world's product.
func (w *world) rate(t *testing.T) Discount {
	t.Helper()
	d := Discount{ID: NewDiscountID(), TenantID: "stripetest-" + w.run, Rate: 20, Covers: CoversPlan,
		StartsAt: w.now, EndsAt: w.now.AddDate(0, 6, 0)}
	id, err := w.s.CreateDiscountCoupon(context.Background(), DiscountCoupon{Discount: d, Products: []string{w.prod}, Name: "20% off"})
	must(t, "make the rate's coupon", err)
	d.CouponID = id
	t.Cleanup(func() { _ = w.s.DeleteDiscountCoupon(context.Background(), id) })
	return d
}

// downgrade schedules the move to the lower price at period end, as the
// tier change does.
func (w *world) downgrade(t *testing.T) {
	t.Helper()
	item := w.sub.Items.Data[0]
	_, err := w.s.ChangeTierAtPeriodEnd(context.Background(), TierChange{
		SubscriptionID: w.sub.ID, Customer: w.sub.Customer, Item: item, PriceID: w.lo,
		Key: TierChangeKey("stripetest-"+w.run, "downgrade"), Discounts: w.sub.Discounts,
	}, "")
	must(t, "schedule the downgrade", err)
}

// pastPeriodEnd advances the clock past the period's end and waits for
// Stripe to run what falls due.
func (w *world) pastPeriodEnd(t *testing.T) {
	t.Helper()
	_, to, ok := w.sub.Period()
	if !ok {
		t.Fatal("the subscription has no period")
	}
	ctx := context.Background()
	must(t, "advance the clock", w.s.call(ctx, http.MethodPost, "/v1/test_helpers/test_clocks/"+url.PathEscape(w.clock)+"/advance",
		url.Values{"frozen_time": {strconv.FormatInt(to.Add(2*time.Hour).Unix(), 10)}}, nil))
	for i := 0; i < 90; i++ {
		var c struct {
			Status string `json:"status"`
		}
		must(t, "read the clock", w.s.call(ctx, http.MethodGet, "/v1/test_helpers/test_clocks/"+url.PathEscape(w.clock), nil, &c))
		switch c.Status {
		case "ready":
			w.read(t, w.sub.ID)
			return
		case "internal_failure":
			t.Fatal("the test clock failed to advance")
		}
		time.Sleep(2 * time.Second)
	}
	t.Fatal("the test clock didn't finish advancing in 3 minutes")
}

// after is what the subscription carries once the period turned: its price,
// the coupons on it, and the invoice the new period opened with.
type after struct {
	price   string
	coupons []string
	invoice struct {
		Discounted bool
		TaxOn      bool
		TaxStatus  string
		Tax        int64
	}
}

func (w *world) after(t *testing.T) after {
	t.Helper()
	ctx := context.Background()
	var a after
	if len(w.sub.Items.Data) != 1 {
		t.Fatalf("the subscription has %d items, not 1", len(w.sub.Items.Data))
	}
	a.price = w.sub.Items.Data[0].Price.ID
	var sub struct {
		Discounts []struct {
			Coupon struct {
				ID string `json:"id"`
			} `json:"coupon"`
			Source struct {
				Coupon string `json:"coupon"`
			} `json:"source"`
		} `json:"discounts"`
	}
	must(t, "read the discounts", w.s.call(ctx, http.MethodGet, "/v1/subscriptions/"+url.PathEscape(w.sub.ID),
		url.Values{"expand[]": {"discounts"}}, &sub))
	for _, d := range sub.Discounts {
		// The coupon is on the discount itself in older API versions and in
		// its source in newer ones.
		c := d.Coupon.ID
		if c == "" {
			c = d.Source.Coupon
		}
		a.coupons = append(a.coupons, c)
	}
	var list struct {
		Data []struct {
			Created              int64 `json:"created"`
			TotalDiscountAmounts []struct {
				Amount int64 `json:"amount"`
			} `json:"total_discount_amounts"`
			AutomaticTax struct {
				Enabled bool   `json:"enabled"`
				Status  string `json:"status"`
			} `json:"automatic_tax"`
			Tax        int64 `json:"tax"`
			TotalTaxes []struct {
				Amount int64 `json:"amount"`
			} `json:"total_taxes"`
			TotalTaxAmounts []struct {
				Amount int64 `json:"amount"`
			} `json:"total_tax_amounts"`
		} `json:"data"`
	}
	must(t, "read the invoices", w.s.call(ctx, http.MethodGet, "/v1/invoices",
		url.Values{"subscription": {w.sub.ID}, "limit": {"1"}}, &list))
	if len(list.Data) == 0 {
		t.Fatal("no invoice after the period turned")
	}
	inv := list.Data[0]
	for _, d := range inv.TotalDiscountAmounts {
		a.invoice.Discounted = a.invoice.Discounted || d.Amount > 0
	}
	a.invoice.TaxOn, a.invoice.TaxStatus, a.invoice.Tax = inv.AutomaticTax.Enabled, inv.AutomaticTax.Status, inv.Tax
	for _, x := range inv.TotalTaxes {
		a.invoice.Tax += x.Amount
	}
	for _, x := range inv.TotalTaxAmounts {
		a.invoice.Tax += x.Amount
	}
	return a
}

func (a after) has(coupon string) bool {
	for _, c := range a.coupons {
		if c == coupon {
			return true
		}
	}
	return false
}

// checkTax is (c): the new tier's invoice has VAT on and worked out. An
// account where Stripe Tax isn't set up says so rather than failing blind.
func checkTax(t *testing.T, a after) {
	t.Helper()
	if !a.invoice.TaxOn {
		t.Error("(c) the new tier's invoice has automatic tax off")
		return
	}
	switch a.invoice.TaxStatus {
	case "complete":
		if a.invoice.Tax <= 0 {
			t.Error("(c) the new tier's invoice has no VAT on a French customer")
		}
	case "requires_location_inputs":
		t.Error("(c) Stripe asks for the customer's location: is Stripe Tax set up in this test account (origin address, FR registration)?")
	default:
		t.Errorf("(c) the new tier's invoice's tax status is %q", a.invoice.TaxStatus)
	}
}

func TestStripeTestMode(t *testing.T) {
	// (a) A rate on the account carries into the lower tier.
	t.Run("a_rate_carries_into_the_lower_tier", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, "a")
		d := w.rate(t)
		must(t, "set the rate", w.s.ApplyDiscount(context.Background(), w.sub.ID, d))
		w.read(t, w.sub.ID)
		if len(w.sub.Discounts) != 1 {
			t.Fatalf("the subscription has %d discounts after the rate was set, not 1", len(w.sub.Discounts))
		}
		w.downgrade(t)
		w.pastPeriodEnd(t)
		a := w.after(t)
		if a.price != w.lo {
			t.Error("(a) the subscription isn't on the lower tier after the period")
		}
		if !a.has(d.CouponID) {
			t.Error("(a) the rate's coupon is gone after the downgrade")
		}
		if !a.invoice.Discounted {
			t.Error("(a) the lower tier's invoice isn't discounted")
		}
		checkTax(t, a)
	})

	// (b) A rate ended while the downgrade waits stays ended.
	t.Run("b_ended_rate_stays_ended", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, "b-end")
		d := w.rate(t)
		must(t, "set the rate", w.s.ApplyDiscount(context.Background(), w.sub.ID, d))
		w.read(t, w.sub.ID)
		w.downgrade(t)
		must(t, "end the rate", w.s.RemoveDiscount(context.Background(), w.sub.ID, d))
		w.pastPeriodEnd(t)
		a := w.after(t)
		if a.price != w.lo {
			t.Error("(b) the subscription isn't on the lower tier after the period")
		}
		if a.has(d.CouponID) || a.invoice.Discounted {
			t.Error("(b) the schedule put an ended rate back")
		}
	})

	// (b) A rate set while the downgrade waits is kept.
	t.Run("b_new_rate_is_kept", func(t *testing.T) {
		t.Parallel()
		w := newWorld(t, "b-new")
		w.downgrade(t)
		d := w.rate(t)
		must(t, "set the rate", w.s.ApplyDiscount(context.Background(), w.sub.ID, d))
		w.pastPeriodEnd(t)
		a := w.after(t)
		if a.price != w.lo {
			t.Error("(b) the subscription isn't on the lower tier after the period")
		}
		if !a.has(d.CouponID) || !a.invoice.Discounted {
			t.Error("(b) the schedule dropped a rate set while it waited")
		}
	})
}
