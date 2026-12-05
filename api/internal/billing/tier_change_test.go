package billing_test

import (
	"context"
	"net/url"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/billing"
)

// sheetAt is the time a confirm sheet priced its upgrade at.
var sheetAt = time.Date(2026, 12, 4, 19, 30, 0, 0, time.UTC)

func tierChange() billing.TierChange {
	c := billing.TierChange{SubscriptionID: "sub_1", Customer: "cus_1", PriceID: "price_max", Key: "kiff-tier-abc", At: sheetAt}
	c.Item.ID, c.Item.Price.ID = "si_1", "price_solo"
	return c
}

// formOf is a recorded write's form, and its key.
func formOf(t *testing.T, write string) (key string, form url.Values) {
	t.Helper()
	parts := strings.SplitN(write, " ", 4)
	if len(parts) != 4 || !strings.HasPrefix(parts[2], "key=") {
		t.Fatalf("write %q", write)
	}
	form, err := url.ParseQuery(parts[3])
	if err != nil {
		t.Fatal(err)
	}
	return strings.TrimPrefix(parts[2], "key="), form
}

// An upgrade: the Solo item to the new price, a new period today, the
// difference invoiced now, and nothing changed until it's paid; keyed.
func TestChangeTierNow(t *testing.T) {
	f := &fakeStripe{}
	f.on("POST", "/v1/subscriptions/sub_1", 200, `{"id":"sub_1","pending_update":null,"latest_invoice":{"status":"paid","hosted_invoice_url":"https://invoice.stripe.com/i/x"}}`)
	s := f.serve(t)
	res, err := s.ChangeTierNow(context.Background(), tierChange())
	if err != nil || res.Pending || res.InvoiceURL != "" {
		t.Fatalf("%+v %v", res, err)
	}
	key, form := formOf(t, f.writes[0])
	want := map[string]string{"items[0][id]": "si_1", "items[0][price]": "price_max", "items[0][quantity]": "1",
		"billing_cycle_anchor": "now", "proration_behavior": "always_invoice", "payment_behavior": "pending_if_incomplete",
		// Priced at the sheet's time, so what's invoiced is what it showed.
		"proration_date": itoa(sheetAt.Unix())}
	for k, v := range want {
		if form.Get(k) != v {
			t.Fatalf("%s = %q, want %q (%v)", k, form.Get(k), v, form)
		}
	}
	if key != "kiff-tier-abc-now" {
		t.Fatalf("key %q", key)
	}
	// With pending_if_incomplete, Stripe takes no metadata: none is sent.
	for k := range form {
		if strings.HasPrefix(k, "metadata") {
			t.Fatalf("metadata sent: %v", form)
		}
	}

	// Unpaid (the bank must confirm): pending, with Stripe's page to pay on.
	f = &fakeStripe{}
	f.on("POST", "/v1/subscriptions/sub_1", 200, `{"id":"sub_1","pending_update":{"expires_at":1},"latest_invoice":{"status":"open","hosted_invoice_url":"https://invoice.stripe.com/i/x"}}`)
	res, err = f.serve(t).ChangeTierNow(context.Background(), tierChange())
	if err != nil || !res.Pending || res.InvoiceURL != "https://invoice.stripe.com/i/x" {
		t.Fatalf("pending: %+v %v", res, err)
	}
	// Declined: Stripe's 402 comes back as an error, and nothing changed.
	f = &fakeStripe{}
	f.on("POST", "/v1/subscriptions/sub_1", 402, `{"error":{"code":"card_declined","message":"Your card was declined."}}`)
	if _, err := f.serve(t).ChangeTierNow(context.Background(), tierChange()); err == nil {
		t.Fatal("declined: no error")
	}
	// Nothing is asked without a key.
	f = &fakeStripe{}
	c := tierChange()
	c.Key = ""
	if _, err := f.serve(t).ChangeTierNow(context.Background(), c); err == nil || len(f.writes) != 0 {
		t.Fatalf("no key: %v %v", err, f.writes)
	}
	// Nor without the sheet's time: Stripe would price it at its own.
	f = &fakeStripe{}
	c = tierChange()
	c.At = time.Time{}
	if _, err := f.serve(t).ChangeTierNow(context.Background(), c); err == nil || len(f.writes) != 0 {
		t.Fatalf("no time: %v %v", err, f.writes)
	}
}

// A downgrade: a schedule from the subscription, then its phases: this tier
// to the period's end, then the new one, then released. Each write keyed.
func TestChangeTierAtPeriodEnd(t *testing.T) {
	end := time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Unix()
	sched := `{"id":"sub_sched_1","status":"active","phases":[{"start_date":1764547200,"end_date":` + itoa(end) + `,"items":[{"price":"price_solo","quantity":1},{"price":"price_meter","quantity":0}]}]}`
	f := &fakeStripe{}
	f.on("POST", "/v1/subscription_schedules", 200, sched)
	f.on("POST", "/v1/subscription_schedules/sub_sched_1", 200, sched)
	c := tierChange()
	c.PriceID = "price_plus"
	res, err := f.serve(t).ChangeTierAtPeriodEnd(context.Background(), c, "")
	if err != nil || res.From.Unix() != end {
		t.Fatalf("%+v %v", res, err)
	}
	if len(f.writes) != 2 {
		t.Fatalf("writes: %v", f.writes)
	}
	key, form := formOf(t, f.writes[0])
	if key != "kiff-tier-abc-schedule" || form.Get("from_subscription") != "sub_1" || len(form) != 1 {
		t.Fatalf("create: %s %v", key, form)
	}
	key, form = formOf(t, f.writes[1])
	want := map[string]string{
		"end_behavior": "release", "metadata[kiff_tier_change]": "kiff-tier-abc",
		"phases[0][start_date]": "1764547200", "phases[0][end_date]": itoa(end), "phases[0][proration_behavior]": "none",
		"phases[0][items][0][price]": "price_solo", "phases[0][items][1][price]": "price_meter",
		"phases[1][items][0][price]": "price_plus", "phases[1][items][1][price]": "price_meter",
		"phases[1][duration][interval]": "month", "phases[1][duration][interval_count]": "1",
		"phases[0][automatic_tax][enabled]": "true", "phases[1][automatic_tax][enabled]": "true",
	}
	if key != "kiff-tier-abc-phases" {
		t.Fatalf("phases key %q", key)
	}
	for k, v := range want {
		if form.Get(k) != v {
			t.Fatalf("%s = %q, want %q", k, form.Get(k), v)
		}
	}

	// The phases are set at the version that knows a phase's duration, and
	// iterations, which that version refuses, is never sent. Only that call
	// names its own version; the others carry the pinned one.
	if strings.Join(f.versions, ",") != billing.APIVersion+","+billing.ScheduleVersion {
		t.Fatalf("versions %q", f.versions)
	}
	for k := range form {
		if strings.Contains(k, "[iterations]") {
			t.Fatalf("iterations sent: %v", form)
		}
	}

	// A metered price has no quantity, and none is set for it.
	if form.Get("phases[0][items][0][quantity]") != "1" || form.Get("phases[1][items][0][quantity]") != "1" {
		t.Fatalf("the licensed item lost its quantity: %v", form)
	}
	if form.Has("phases[0][items][1][quantity]") || form.Has("phases[1][items][1][quantity]") {
		t.Fatalf("a quantity on the metered item: %v", form)
	}

	// No discount on the subscription: none on either phase.
	for k := range form {
		if strings.Contains(k, "[discounts]") {
			t.Fatalf("a discount from nowhere: %v", form)
		}
	}

	// An account's rate is kept: the phase's own discount, by its id so it
	// keeps its end, and one only the subscription lists, on both phases.
	disc := `{"id":"sub_sched_1","status":"active","phases":[{"start_date":1764547200,"end_date":` + itoa(end) + `,"items":[{"price":"price_solo","quantity":1}],"discounts":[{"discount":"di_rate"},{"coupon":"co_old"},{}]}]}`
	f = &fakeStripe{}
	f.on("POST", "/v1/subscription_schedules", 200, disc)
	f.on("POST", "/v1/subscription_schedules/sub_sched_1", 200, disc)
	c.Discounts = []string{"di_rate", "di_more"}
	if _, err := f.serve(t).ChangeTierAtPeriodEnd(context.Background(), c, ""); err != nil {
		t.Fatal(err)
	}
	_, form = formOf(t, f.writes[1])
	for p := 0; p < 2; p++ {
		pre := "phases[" + strconv.Itoa(p) + "][discounts]"
		got := []string{form.Get(pre + "[0][discount]"), form.Get(pre + "[1][coupon]"), form.Get(pre + "[2][discount]"), form.Get(pre + "[3][discount]")}
		if strings.Join(got, ",") != "di_rate,co_old,," {
			t.Fatalf("phase %d discounts %v: %v", p, got, form)
		}
	}

	// The phase lists none: the subscription's are carried, by id.
	f = &fakeStripe{}
	f.on("POST", "/v1/subscription_schedules", 200, sched)
	f.on("POST", "/v1/subscription_schedules/sub_sched_1", 200, sched)
	if _, err := f.serve(t).ChangeTierAtPeriodEnd(context.Background(), c, ""); err != nil {
		t.Fatal(err)
	}
	_, form = formOf(t, f.writes[1])
	for p := 0; p < 2; p++ {
		pre := "phases[" + strconv.Itoa(p) + "][discounts]"
		if got := form.Get(pre+"[0][discount]") + "," + form.Get(pre+"[1][discount]"); got != "di_rate,di_more" {
			t.Fatalf("phase %d discounts %q: %v", p, got, form)
		}
	}
	c.Discounts = nil

	// A bare schedule an earlier try left: read, not made again.
	f = &fakeStripe{}
	f.on("GET", "/v1/subscription_schedules/sub_sched_1", 200, sched)
	f.on("POST", "/v1/subscription_schedules/sub_sched_1", 200, sched)
	if _, err := f.serve(t).ChangeTierAtPeriodEnd(context.Background(), c, "sub_sched_1"); err != nil || len(f.writes) != 1 || !strings.HasPrefix(f.writes[0], "POST /v1/subscription_schedules/sub_sched_1 ") {
		t.Fatalf("bare: %v %v", err, f.writes)
	}
	// A schedule that doesn't hold the subscription's Solo price is left as it is.
	f = &fakeStripe{}
	f.on("POST", "/v1/subscription_schedules", 200, `{"id":"sub_sched_1","status":"active","phases":[{"start_date":1,"end_date":2,"items":[{"price":"price_other","quantity":1}]}]}`)
	if _, err := f.serve(t).ChangeTierAtPeriodEnd(context.Background(), c, ""); err == nil || len(f.writes) != 1 {
		t.Fatalf("no solo price: %v %v", err, f.writes)
	}
}

// Keep releases only a schedule KIFF made.
func TestKeepTier(t *testing.T) {
	f := &fakeStripe{}
	f.on("POST", "/v1/subscription_schedules/sub_sched_1/release", 200, `{"id":"sub_sched_1","status":"released"}`)
	s := f.serve(t)
	ours := billing.Schedule{ID: "sub_sched_1", Metadata: map[string]string{billing.MetaTierChange: "kiff-tier-abc"}}
	if err := s.KeepTier(context.Background(), ours, "kiff-tier-def"); err != nil || len(f.writes) != 1 || !strings.Contains(f.writes[0], "key=kiff-tier-def-keep") {
		t.Fatalf("ours: %v %v", err, f.writes)
	}
	if err := s.KeepTier(context.Background(), billing.Schedule{ID: "sub_sched_2"}, "k"); err == nil || len(f.writes) != 1 {
		t.Fatalf("theirs: %v %v", err, f.writes)
	}
}

// The preview asks what the upgrade would invoice; it writes nothing.
func TestPreviewTierNow(t *testing.T) {
	f := &fakeStripe{}
	f.on("POST", "/v1/invoices/create_preview", 200, `{"amount_due":3645,"currency":"eur"}`)
	p, err := f.serve(t).PreviewTierNow(context.Background(), tierChange())
	if err != nil || p.AmountDue != 3645 || p.Currency != "eur" {
		t.Fatalf("%+v %v", p, err)
	}
	key, form := formOf(t, f.writes[0])
	if key != "" || form.Get("subscription_details[billing_cycle_anchor]") != "now" || form.Get("subscription_details[proration_behavior]") != "always_invoice" ||
		form.Get("subscription_details[items][0][price]") != "price_max" || form.Get("subscription") != "sub_1" {
		t.Fatalf("preview: %s %v", key, form)
	}
	if form.Get("subscription_details[proration_date]") != itoa(sheetAt.Unix()) {
		t.Fatalf("preview priced at %q", form.Get("subscription_details[proration_date]"))
	}
	// Without a time: Stripe's now.
	f = &fakeStripe{}
	f.on("POST", "/v1/invoices/create_preview", 200, `{"amount_due":3645,"currency":"eur"}`)
	c := tierChange()
	c.At = time.Time{}
	if _, err := f.serve(t).PreviewTierNow(context.Background(), c); err != nil {
		t.Fatal(err)
	}
	if _, form := formOf(t, f.writes[0]); form.Has("subscription_details[proration_date]") {
		t.Fatalf("a time from nowhere: %v", form)
	}
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }

// The period: the subscription's own (older API versions), else the plan
// item's, else any item's (newer versions keep it on the items, and an item
// need not carry a plan's lookup key).
func TestSubscriptionPeriod(t *testing.T) {
	var old, planItem, anyItem, none billing.Subscription
	old.CurrentPeriodStart, old.CurrentPeriodEnd = 100, 200
	item := billing.SubscriptionItem{CurrentPeriodStart: 300, CurrentPeriodEnd: 400}
	item.Price.LookupKey = billing.PriceSoloMonthly
	planItem.Items.Data = []billing.SubscriptionItem{{}, item}
	anyItem.Items.Data = []billing.SubscriptionItem{{}, {CurrentPeriodStart: 500, CurrentPeriodEnd: 600}}
	none.Items.Data = []billing.SubscriptionItem{{CurrentPeriodStart: 1}}
	for name, c := range map[string]struct {
		sub      billing.Subscription
		from, to int64
		ok       bool
	}{
		"subscription": {old, 100, 200, true},
		"plan item":    {planItem, 300, 400, true},
		"any item":     {anyItem, 500, 600, true},
		"none":         {none, 0, 0, false},
	} {
		from, to, ok := c.sub.Period()
		if ok != c.ok || (ok && (from.Unix() != c.from || to.Unix() != c.to)) {
			t.Errorf("%s: %v %v %v", name, from, to, ok)
		}
	}
}
