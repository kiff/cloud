//go:build stripetest

// The tier change's checks against Stripe's test mode: what no fake can
// settle, because it's Stripe's own behaviour. A downgrade at period end
// keeps an account's rate (a), a rate ended or set while the downgrade waits
// stays ended or set (b), and the new tier's invoice carries VAT (c).
//
// They run only with the stripetest build tag, one of two ways:
//
//   - through the Stripe CLI, signed in to a test-mode account by whoever
//     holds it: each request is sent as `stripe get|post|delete`, never with
//     --live, so the key stays in the CLI's own store and this process never
//     has one:
//
//     STRIPE_TEST_VIA=cli go test -tags stripetest -run TestStripeTestMode -v ./internal/billing/
//
//   - with a test-mode key in STRIPE_TEST_KEY; a live key is refused before
//     anything is sent.
//
// Either way, an answer that says livemode: true stops the run.
//
// STRIPE_TEST_VERSION (a version such as 2025-03-31.basil) sends every
// request at that Stripe API version, so a run can match the version live
// KIFF is on; a request that names its own version keeps it. Unset, the CLI
// sends its own version and a key the account's default.
//
// Each check makes its own test clock, customer, products and prices, tagged
// with the run's id, and removes them at the end (deleting the clock removes
// its customers and their subscriptions). What a check prints is its step
// and Stripe's error code and message (refusal), never an id, an amount or a
// key: the log may be
// public.
package billing

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"os/exec"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

const metaTestRun = "kiff_stripetest"

// testMode is a client on the test-mode key, or the test stops before
// sending anything.
func testMode(t *testing.T) *Stripe {
	t.Helper()
	version := strings.TrimSpace(os.Getenv("STRIPE_TEST_VERSION"))
	if version != "" && !stripeVersion.MatchString(version) {
		t.Fatal("STRIPE_TEST_VERSION isn't a Stripe API version: nothing was sent")
	}
	if os.Getenv("STRIPE_TEST_VIA") == "cli" {
		if _, err := exec.LookPath("stripe"); err != nil {
			t.Fatal("STRIPE_TEST_VIA=cli, but there's no stripe CLI on PATH")
		}
		// The client's key is a placeholder: the CLI sends its own.
		return NewStripe("sk_test_held_by_the_cli", WithHTTPClient(&http.Client{Timeout: 3 * time.Minute, Transport: testModeOnly{next: cli{}, version: version}}))
	}
	key := strings.TrimSpace(os.Getenv("STRIPE_TEST_KEY"))
	if key == "" {
		t.Skip("neither STRIPE_TEST_VIA=cli nor STRIPE_TEST_KEY")
	}
	if !strings.HasPrefix(key, "sk_test_") && !strings.HasPrefix(key, "rk_test_") {
		t.Fatal("STRIPE_TEST_KEY isn't a test-mode key: nothing was sent")
	}
	return NewStripe(key, WithHTTPClient(&http.Client{Timeout: 60 * time.Second, Transport: testModeOnly{next: http.DefaultTransport, version: version}}))
}

// liveSeen is set by the first answer that says livemode: true; every
// request after it is refused before it's sent.
var liveSeen atomic.Bool

// testModeOnly refuses to send once an answer said livemode: true, and
// turns such an answer into an error.
// With a version, a request that names none is sent at it.
type testModeOnly struct {
	next    http.RoundTripper
	version string
}

// stripeVersion is a Stripe API version's shape: a date, then its release.
var stripeVersion = regexp.MustCompile(`^\d{4}-\d{2}-\d{2}(\.[a-z]+)?$`)

func (m testModeOnly) RoundTrip(req *http.Request) (*http.Response, error) {
	if liveSeen.Load() {
		return nil, errors.New("an earlier answer was live mode: nothing more is sent")
	}
	if m.version != "" && req.Header.Get("Stripe-Version") == "" {
		req = req.Clone(req.Context())
		req.Header.Set("Stripe-Version", m.version)
	}
	resp, err := m.next.RoundTrip(req)
	if err != nil {
		return nil, err
	}
	body, err := io.ReadAll(resp.Body)
	_ = resp.Body.Close()
	if err != nil {
		return nil, err
	}
	if bytes.Contains(body, []byte(`"livemode": true`)) || bytes.Contains(body, []byte(`"livemode":true`)) {
		liveSeen.Store(true)
		return nil, errors.New("Stripe answered in live mode: the run stops")
	}
	resp.Body = io.NopCloser(bytes.NewReader(body))
	return resp, nil
}

// cli sends a request through the Stripe CLI as it's signed in: the same
// method, path, form, idempotency key and API version, never --live. Its answer comes
// back as Stripe's: 200 with the object, or the error with a status from
// its type.
type cli struct{}

func (cli) RoundTrip(req *http.Request) (*http.Response, error) {
	var form url.Values
	switch req.Method {
	case http.MethodGet, http.MethodDelete:
		form = req.URL.Query()
	case http.MethodPost:
		b, err := io.ReadAll(req.Body)
		if err != nil {
			return nil, err
		}
		if form, err = url.ParseQuery(string(b)); err != nil {
			return nil, err
		}
	default:
		return nil, errors.New("the CLI route sends GET, POST and DELETE only")
	}
	args := []string{strings.ToLower(req.Method), req.URL.Path}
	if req.Method == http.MethodDelete {
		args = append(args, "--confirm")
	}
	if k := req.Header.Get("Idempotency-Key"); k != "" {
		args = append(args, "--idempotency", k)
	}
	if v := req.Header.Get("Stripe-Version"); v != "" {
		args = append(args, "--stripe-version", v)
	}
	keys := make([]string, 0, len(form))
	for k := range form {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	for _, k := range keys {
		for _, v := range form[k] {
			args = append(args, "-d", k+"="+v)
		}
	}
	cmd := exec.CommandContext(req.Context(), "stripe", args...)
	var out, stderr bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &stderr
	runErr := cmd.Run()
	// The CLI prints Stripe's JSON answer, an error's included.
	var probe struct {
		Error *struct {
			Type string `json:"type"`
			Code string `json:"code"`
		} `json:"error"`
	}
	if json.Unmarshal(out.Bytes(), &probe) != nil {
		if runErr != nil {
			return nil, errors.New("the stripe CLI failed without an answer: is it signed in to the test account?")
		}
		return nil, errors.New("the stripe CLI answered with something other than JSON")
	}
	status := http.StatusOK
	if probe.Error != nil {
		switch {
		case probe.Error.Code == "resource_missing":
			status = http.StatusNotFound
		case probe.Error.Type == "idempotency_error":
			status = http.StatusConflict
		default:
			status = http.StatusBadRequest
		}
	}
	return &http.Response{
		StatusCode: status,
		Header:     http.Header{"Content-Type": {"application/json"}},
		Body:       io.NopCloser(bytes.NewReader(out.Bytes())),
		Request:    req,
	}, nil
}

// must stops the check at step on err, naming Stripe's status, code and
// message, with no Stripe id, request path or email address (refusal).
func must(t *testing.T, step string, err error) {
	t.Helper()
	if err == nil {
		return
	}
	t.Fatal(refusal(step, err))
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
