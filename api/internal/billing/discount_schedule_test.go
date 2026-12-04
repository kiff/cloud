package billing_test

import (
	"context"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/billing"
)

// rateSchedule is a tier change waiting for the period's end: the phase now
// (Solo and a metered price) and the next one (Solo Plus), the first with a
// discount Stripe carried from the subscription.
const rateSchedule = `{"id":"sub_sched_1","status":"active","current_phase":{"start_date":100,"end_date":200},"phases":[` +
	`{"start_date":10,"end_date":100,"items":[{"price":"price_old","quantity":1}]},` +
	`{"start_date":100,"end_date":200,"automatic_tax":{"enabled":true},"items":[{"price":"price_solo","quantity":1},{"price":"price_meter"}],"discounts":[{"coupon":"co_was"}]},` +
	`{"start_date":200,"end_date":300,"automatic_tax":{"enabled":true},"items":[{"price":"price_plus","quantity":1},{"price":"price_meter"}]}]}`

func rate() billing.Discount { return billing.Discount{ID: "dsc_1", CouponID: "co_rate"} }

// With no schedule, a rate is set on the subscription itself, as before.
func TestApplyDiscountWithoutASchedule(t *testing.T) {
	f := &fakeStripe{}
	f.on("GET", "/v1/subscriptions/sub_1", 200, `{"id":"sub_1","schedule":null}`)
	f.on("POST", "/v1/subscriptions/sub_1", 200, `{"id":"sub_1"}`)
	if err := f.serve(t).ApplyDiscount(context.Background(), "sub_1", rate()); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 1 {
		t.Fatalf("writes: %v", f.writes)
	}
	key, form := formOf(t, f.writes[0])
	if !strings.HasPrefix(f.writes[0], "POST /v1/subscriptions/sub_1 ") || key != "kiff-discount-dsc_1-apply" ||
		form.Get("discounts[0][coupon]") != "co_rate" || form.Get("proration_behavior") != "none" || f.versions[0] != "" {
		t.Fatalf("apply: %v %v", f.writes, f.versions)
	}
}

// While a tier change waits, a rate set goes on the schedule's phases from
// the one now on, each sent back as it is, so the next phase keeps it; the
// subscription isn't written.
func TestApplyDiscountWhileATierChangeWaits(t *testing.T) {
	f := &fakeStripe{}
	f.on("GET", "/v1/subscriptions/sub_1", 200, `{"id":"sub_1","schedule":"sub_sched_1"}`)
	f.on("GET", "/v1/subscription_schedules/sub_sched_1", 200, rateSchedule)
	f.on("POST", "/v1/subscription_schedules/sub_sched_1", 200, rateSchedule)
	if err := f.serve(t).ApplyDiscount(context.Background(), "sub_1", rate()); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 1 || !strings.HasPrefix(f.writes[0], "POST /v1/subscription_schedules/sub_sched_1 ") {
		t.Fatalf("writes: %v", f.writes)
	}
	key, form := formOf(t, f.writes[0])
	if key != "kiff-discount-dsc_1-apply-schedule" || f.versions[0] != billing.ScheduleVersion {
		t.Fatalf("key %q, version %q", key, f.versions[0])
	}
	want := map[string]string{
		"proration_behavior":    "none",
		"phases[0][start_date]": "100", "phases[0][end_date]": "200", "phases[1][end_date]": "300",
		"phases[0][items][0][price]": "price_solo", "phases[0][items][0][quantity]": "1", "phases[0][items][1][price]": "price_meter",
		"phases[1][items][0][price]": "price_plus", "phases[1][items][1][price]": "price_meter",
		"phases[0][proration_behavior]": "none", "phases[1][proration_behavior]": "none",
		"phases[0][automatic_tax][enabled]": "true", "phases[1][automatic_tax][enabled]": "true",
		// The rate is each phase's only discount, as on a subscription.
		"phases[0][discounts][0][coupon]": "co_rate", "phases[1][discounts][0][coupon]": "co_rate",
	}
	for k, v := range want {
		if form.Get(k) != v {
			t.Fatalf("%s = %q, want %q (%v)", k, form.Get(k), v, form)
		}
	}
	for k := range form {
		switch {
		case strings.HasPrefix(k, "phases[2]"), strings.Contains(k, "price_old"), strings.Contains(k, "[discounts][1]"),
			k == "phases[1][start_date]", strings.HasSuffix(k, "[items][1][quantity]"):
			t.Fatalf("%s sent: %v", k, form)
		}
	}
}

// While a tier change waits, an ended rate comes off every phase from now
// on, so the next phase doesn't put it back.
func TestRemoveDiscountWhileATierChangeWaits(t *testing.T) {
	f := &fakeStripe{}
	f.on("GET", "/v1/subscriptions/sub_1", 200, `{"id":"sub_1","schedule":"sub_sched_1"}`)
	f.on("GET", "/v1/subscription_schedules/sub_sched_1", 200, rateSchedule)
	f.on("POST", "/v1/subscription_schedules/sub_sched_1", 200, rateSchedule)
	if err := f.serve(t).RemoveDiscount(context.Background(), "sub_1", rate()); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 1 || !strings.HasPrefix(f.writes[0], "POST /v1/subscription_schedules/sub_sched_1 ") {
		t.Fatalf("writes: %v", f.writes)
	}
	key, form := formOf(t, f.writes[0])
	if key != "kiff-discount-dsc_1-remove-schedule" || f.versions[0] != billing.ScheduleVersion {
		t.Fatalf("key %q, version %q", key, f.versions[0])
	}
	for _, k := range []string{"phases[0][discounts]", "phases[1][discounts]"} {
		if v, ok := form[k]; !ok || len(v) != 1 || v[0] != "" {
			t.Fatalf("%s not cleared: %v", k, form)
		}
	}
	for k := range form {
		if strings.Contains(k, "[coupon]") {
			t.Fatalf("a coupon kept: %v", form)
		}
	}
}

// A schedule that no longer governs the subscription is left alone: the
// subscription is written.
func TestRemoveDiscountAfterTheScheduleEnded(t *testing.T) {
	f := &fakeStripe{}
	f.on("GET", "/v1/subscriptions/sub_1", 200, `{"id":"sub_1","schedule":"sub_sched_1"}`)
	f.on("GET", "/v1/subscription_schedules/sub_sched_1", 200, `{"id":"sub_sched_1","status":"released","phases":[]}`)
	f.on("POST", "/v1/subscriptions/sub_1", 200, `{"id":"sub_1"}`)
	if err := f.serve(t).RemoveDiscount(context.Background(), "sub_1", rate()); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 1 || !strings.HasPrefix(f.writes[0], "POST /v1/subscriptions/sub_1 ") {
		t.Fatalf("writes: %v", f.writes)
	}
	if _, form := formOf(t, f.writes[0]); form.Get("discounts") != "" || !form.Has("discounts") {
		t.Fatalf("remove: %v", form)
	}
}

// A subscription that can't be read is an error, and nothing is written.
func TestApplyDiscountWhenTheSubscriptionCantBeRead(t *testing.T) {
	f := &fakeStripe{}
	if err := f.serve(t).ApplyDiscount(context.Background(), "sub_1", rate()); err == nil || len(f.writes) != 0 {
		t.Fatalf("%v %v", err, f.writes)
	}
}
