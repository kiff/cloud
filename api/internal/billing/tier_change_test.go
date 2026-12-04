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

func tierChange() billing.TierChange {
	c := billing.TierChange{SubscriptionID: "sub_1", Customer: "cus_1", PriceID: "price_max", Key: "kiff-tier-abc"}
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
		"billing_cycle_anchor": "now", "proration_behavior": "always_invoice", "payment_behavior": "pending_if_incomplete"}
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
		"phases[1][iterations]": "1",
	}
	if key != "kiff-tier-abc-phases" {
		t.Fatalf("phases key %q", key)
	}
	for k, v := range want {
		if form.Get(k) != v {
			t.Fatalf("%s = %q, want %q", k, form.Get(k), v)
		}
	}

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
}

func itoa(n int64) string { return strconv.FormatInt(n, 10) }
