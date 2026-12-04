package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

// fakeTiers is Stripe for a tier change: one subscription, maybe a schedule,
// and every call it got.
type fakeTiers struct {
	sub      billing.Subscription
	schedule billing.Schedule
	declined bool
	pending  bool
	calls    []string
	changes  []billing.TierChange
	bare     []string
}

func (f *fakeTiers) Subscription(_ context.Context, id string) (billing.Subscription, error) {
	f.calls = append(f.calls, "read "+id)
	return f.sub, nil
}

func (f *fakeTiers) SubscriptionSchedule(_ context.Context, id string) (billing.Schedule, error) {
	f.calls = append(f.calls, "schedule "+id)
	return f.schedule, nil
}

func (f *fakeTiers) ChangeTierNow(_ context.Context, c billing.TierChange) (billing.TierChanged, error) {
	f.calls = append(f.calls, "now")
	f.changes = append(f.changes, c)
	if f.declined {
		return billing.TierChanged{}, &billing.StripeError{Status: http.StatusPaymentRequired, Code: "card_declined"}
	}
	return billing.TierChanged{Pending: f.pending}, nil
}

func (f *fakeTiers) ChangeTierAtPeriodEnd(_ context.Context, c billing.TierChange, scheduleID string) (billing.TierChanged, error) {
	f.calls = append(f.calls, "period_end")
	f.changes = append(f.changes, c)
	f.bare = append(f.bare, scheduleID)
	return billing.TierChanged{From: time.Unix(f.sub.CurrentPeriodEnd, 0).UTC()}, nil
}

func (f *fakeTiers) KeepTier(_ context.Context, sc billing.Schedule, key string) error {
	f.calls = append(f.calls, "keep "+sc.ID)
	return nil
}

func (f *fakeTiers) PreviewTierNow(_ context.Context, c billing.TierChange) (billing.TierPreview, error) {
	f.calls = append(f.calls, "preview")
	f.changes = append(f.changes, c)
	return billing.TierPreview{AmountDue: 1500, Currency: "EUR"}, nil
}

// stripes reports whether Stripe was asked anything.
func (f *fakeTiers) stripes() bool { return len(f.calls) > 0 }

// subscriptionAt is an active Solo subscription on the pinned price of tier.
func subscriptionAt(price string) billing.Subscription {
	sub := billing.Subscription{ID: "sub_1", Customer: "cus_1", Status: "active",
		CurrentPeriodStart: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC).Unix(), CurrentPeriodEnd: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC).Unix()}
	keys := map[string]string{"price_solo": billing.PriceSoloMonthly, "price_plus": billing.PriceSoloPlusMonthly, "price_max": billing.PriceSoloMaxMonthly}
	it := billing.SubscriptionItem{ID: "si_1", Quantity: 1}
	it.Price.ID, it.Price.LookupKey = price, keys[price]
	sub.Items.Data = []billing.SubscriptionItem{it}
	return sub
}

// onStripeAt is an account Stripe bills at Solo.
var onStripeAt = map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe",
	billing.MetaBillingStatus: billing.StatusActive, billing.MetaStripeSubscriptionID: "sub_1"}

type tierWorld struct {
	// id is the account's; "" makes one.
	id      string
	meta    map[string]any
	role    membership.Role
	agent   string
	on      bool
	tiersOn bool
	stripe  *fakeTiers
}

func (w tierWorld) do(t *testing.T, method, body string, header map[string]string) (int, map[string]any) {
	t.Helper()
	ctx := context.Background()
	tenants := tenant.NewMemoryStore()
	id := w.id
	if id == "" {
		id = tenant.NewID()
	}
	if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "acme", Status: tenant.StatusActive, Metadata: w.meta}); err != nil {
		t.Fatal(err)
	}
	mux := http.NewServeMux()
	items, sold := asSeeded(seededCatalog(t))
	NewBillingTierHandler(tenants, w.stripe, pinnedSolo, nil).
		WithSwitches(func(context.Context) bool { return w.on }, func(context.Context) bool { return w.tiersOn }, items, sold).Register(mux)
	role := w.role
	if role == "" {
		role = membership.RoleAdmin
	}
	who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: role, Roles: membership.IdentityRoles(role), AgentID: w.agent}
	path := "/v1/me/billing/tier"
	if method == http.MethodGet {
		path += "?" + body
		body = ""
	}
	rec := serve(mux, who, method, path, body, header)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

var keyed = map[string]string{"Idempotency-Key": "tap-0001-abcd"}

// Before Stripe is asked anything: the switch, who asks, the key, the plan,
// and who bills the account. Each refusal leaves Stripe untouched.
func TestBillingTierRefusesBeforeStripe(t *testing.T) {
	for name, c := range map[string]struct {
		w      tierWorld
		body   string
		header map[string]string
		code   int
		err    string
	}{
		// tier_changes_web off: 404, and nothing asked of Stripe.
		"switch off":         {tierWorld{meta: onStripeAt, tiersOn: true}, `{"plan":"solo_max"}`, keyed, http.StatusNotFound, ""},
		"a member":           {tierWorld{meta: onStripeAt, role: membership.RoleEditor, on: true, tiersOn: true}, `{"plan":"solo_max"}`, keyed, http.StatusForbidden, ""},
		"a viewer":           {tierWorld{meta: onStripeAt, role: membership.RoleViewer, on: true, tiersOn: true}, `{"plan":"solo_max"}`, keyed, http.StatusForbidden, ""},
		"an agent's session": {tierWorld{meta: onStripeAt, agent: "agt_1", on: true, tiersOn: true}, `{"plan":"solo_max"}`, keyed, http.StatusForbidden, ""},
		"no key":             {tierWorld{meta: onStripeAt, on: true, tiersOn: true}, `{"plan":"solo_max"}`, nil, http.StatusBadRequest, "idempotency_key_required"},
		"a short key":        {tierWorld{meta: onStripeAt, on: true, tiersOn: true}, `{"plan":"solo_max"}`, map[string]string{"Idempotency-Key": "x"}, http.StatusBadRequest, "idempotency_key_required"},
		// No price from the client: a plan outside Solo's three is refused,
		// and a price in the body is never read.
		"a price id":        {tierWorld{meta: onStripeAt, on: true, tiersOn: true}, `{"plan":"price_evil"}`, keyed, http.StatusBadRequest, "unknown_plan"},
		"team":              {tierWorld{meta: onStripeAt, on: true, tiersOn: true}, `{"plan":"team"}`, keyed, http.StatusBadRequest, "unknown_plan"},
		"apple bills":       {tierWorld{meta: map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple"}, on: true, tiersOn: true}, `{"plan":"solo_max"}`, keyed, http.StatusConflict, "billed_elsewhere"},
		"google bills":      {tierWorld{meta: map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google"}, on: true, tiersOn: true}, `{"plan":"solo_max"}`, keyed, http.StatusConflict, "billed_elsewhere"},
		"no plan":           {tierWorld{meta: nil, on: true, tiersOn: true}, `{"plan":"solo_max"}`, keyed, http.StatusConflict, "no_web_plan"},
		"company":           {tierWorld{meta: map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeyBillingSource: "stripe", billing.MetaBillingStatus: billing.StatusActive, billing.MetaStripeSubscriptionID: "sub_1"}, on: true, tiersOn: true}, `{"plan":"solo_max"}`, keyed, http.StatusConflict, "not_solo"},
		"past due":          {tierWorld{meta: map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe", billing.MetaBillingStatus: billing.StatusPastDue, billing.MetaStripeSubscriptionID: "sub_1"}, on: true, tiersOn: true}, `{"plan":"solo_max"}`, keyed, http.StatusConflict, "past_due"},
		"preview, off":      {tierWorld{meta: onStripeAt, tiersOn: true}, "", nil, http.StatusNotFound, ""},
		"preview, a member": {tierWorld{meta: onStripeAt, role: membership.RoleEditor, on: true, tiersOn: true}, "", nil, http.StatusForbidden, ""},
	} {
		c.w.stripe = &fakeTiers{sub: subscriptionAt("price_solo")}
		method := http.MethodPost
		if strings.HasPrefix(name, "preview") {
			method, c.body = http.MethodGet, "plan=solo_max"
		}
		code, out := c.w.do(t, method, c.body, c.header)
		if code != c.code || (c.err != "" && out["error"] != c.err) {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		if c.w.stripe.stripes() {
			t.Fatalf("%s: Stripe was asked %v", name, c.w.stripe.calls)
		}
	}
}

// An upgrade is now, on the pinned price of the tier asked for, keyed per
// account and request; the answer never says the account's tier.
func TestBillingTierUpgradeIsNowOnThePinnedPrice(t *testing.T) {
	f := &fakeTiers{sub: subscriptionAt("price_solo")}
	w := tierWorld{meta: onStripeAt, on: true, tiersOn: true, stripe: f}
	code, out := w.do(t, http.MethodPost, `{"plan":"solo_max","price":"price_evil","amount":1}`, keyed)
	if code != http.StatusOK || out["change"] != "now" || out["pending"] != false {
		t.Fatalf("upgrade: %d %v", code, out)
	}
	if _, says := out["tier"]; says {
		t.Fatalf("the answer says a tier: %v", out)
	}
	if len(f.changes) != 1 || f.changes[0].PriceID != "price_max" || f.changes[0].Item.ID != "si_1" || f.changes[0].SubscriptionID != "sub_1" {
		t.Fatalf("change: %+v", f.changes)
	}
	k := f.changes[0].Key
	if !strings.HasPrefix(k, "kiff-tier-") || strings.Contains(k, "tap-0001") {
		t.Fatalf("key %q: Stripe gets one made from the account and the request's", k)
	}
	// The same request again: the same key, so Stripe does it once.
	f2 := &fakeTiers{sub: subscriptionAt("price_solo")}
	w.stripe = f2
	w.do(t, http.MethodPost, `{"plan":"solo_max"}`, keyed)
	if len(f2.changes) != 1 || f2.changes[0].Key == "" {
		t.Fatalf("retry: %+v", f2.changes)
	}
	// A declined card: Stripe changed nothing, and the answer says so.
	f3 := &fakeTiers{sub: subscriptionAt("price_solo"), declined: true}
	w.stripe = f3
	if code, out := w.do(t, http.MethodPost, `{"plan":"solo_plus"}`, keyed); code != http.StatusPaymentRequired || out["error"] != "payment_declined" {
		t.Fatalf("declined: %d %v", code, out)
	}
	// One that needs the bank's confirmation: pending, Stripe holds it.
	f4 := &fakeTiers{sub: subscriptionAt("price_plus"), pending: true}
	w.stripe = f4
	if code, out := w.do(t, http.MethodPost, `{"plan":"solo_max"}`, keyed); code != http.StatusOK || out["pending"] != true {
		t.Fatalf("pending: %d %v", code, out)
	}
	// Plus and Max are sold only while solo_tiers is on.
	w.tiersOn, w.stripe = false, &fakeTiers{sub: subscriptionAt("price_solo")}
	if code, out := w.do(t, http.MethodPost, `{"plan":"solo_max"}`, keyed); code != http.StatusConflict || out["error"] != "tiers_not_sold" {
		t.Fatalf("tiers off: %d %v", code, out)
	}
}

// Two keys from two accounts never meet at Stripe.
func TestTierChangeKeyIsPerAccount(t *testing.T) {
	if billing.TierChangeKey("t_a", "k-00000001") == billing.TierChangeKey("t_b", "k-00000001") {
		t.Fatal("two accounts share a key")
	}
	if billing.TierChangeKey("t_a", "k-00000001") != billing.TierChangeKey("t_a", "k-00000001") {
		t.Fatal("a retry gets another key")
	}
}

// A downgrade is at period end, on a schedule; asking for the tier the plan
// has while it waits keeps it; any other change while one waits is refused.
func TestBillingTierDowngradeKeepAndOneAtATime(t *testing.T) {
	f := &fakeTiers{sub: subscriptionAt("price_max")}
	w := tierWorld{meta: onStripeAt, on: true, tiersOn: true, stripe: f}
	code, out := w.do(t, http.MethodPost, `{"plan":"solo"}`, keyed)
	if code != http.StatusOK || out["change"] != "period_end" || out["from"] != "2027-01-01T00:00:00Z" {
		t.Fatalf("downgrade: %d %v", code, out)
	}
	if len(f.changes) != 1 || f.changes[0].PriceID != "price_solo" || f.bare[0] != "" {
		t.Fatalf("downgrade change: %+v %v", f.changes, f.bare)
	}
	ours := billing.Schedule{ID: "sub_sched_1", Status: "active", Metadata: map[string]string{billing.MetaTierChange: "kiff-tier-other"},
		Phases: []billing.SchedulePhase{{StartDate: f.sub.CurrentPeriodStart, EndDate: f.sub.CurrentPeriodEnd}, {}}}
	waiting := subscriptionAt("price_max")
	waiting.Schedule = ours.ID

	// Keep Solo Max: the schedule is released, nothing else.
	f = &fakeTiers{sub: waiting, schedule: ours}
	w.stripe = f
	if code, out := w.do(t, http.MethodPost, `{"plan":"solo_max"}`, keyed); code != http.StatusOK || out["change"] != "kept" {
		t.Fatalf("keep: %d %v", code, out)
	}
	if strings.Join(f.calls, ",") != "read sub_1,schedule sub_sched_1,keep sub_sched_1" {
		t.Fatalf("keep calls: %v", f.calls)
	}
	// Another change while it waits: refused, nothing written.
	for _, plan := range []string{"solo_plus", "solo"} {
		f = &fakeTiers{sub: waiting, schedule: ours}
		w.stripe = f
		if code, out := w.do(t, http.MethodPost, `{"plan":"`+plan+`"}`, keyed); code != http.StatusConflict || out["error"] != "change_pending" || len(f.changes) != 0 {
			t.Fatalf("%s while one waits: %d %v %v", plan, code, out, f.calls)
		}
	}
	// The same request again finds the change it made: the same answer,
	// nothing written.
	w.id = tenant.NewID()
	mine := ours
	mine.Metadata = map[string]string{billing.MetaTierChange: billing.TierChangeKey(w.id, "tap-0001-abcd")}
	f = &fakeTiers{sub: waiting, schedule: mine}
	w.stripe = f
	if code, out := w.do(t, http.MethodPost, `{"plan":"solo"}`, keyed); code != http.StatusOK || out["change"] != "period_end" || out["from"] != "2027-01-01T00:00:00Z" || len(f.changes) != 0 {
		t.Fatalf("the same request again: %d %v %v", code, out, f.calls)
	}
	w.id = ""

	// An unpaid upgrade waits too: nothing else, not even a downgrade.
	unpaid := subscriptionAt("price_plus")
	unpaid.PendingUpdate = &struct {
		ExpiresAt int64 `json:"expires_at"`
	}{ExpiresAt: 1}
	for _, plan := range []string{"solo_max", "solo", "solo_plus"} {
		f = &fakeTiers{sub: unpaid}
		w.stripe = f
		if code, out := w.do(t, http.MethodPost, `{"plan":"`+plan+`"}`, keyed); code != http.StatusConflict || out["error"] != "change_pending" || len(f.changes) != 0 {
			t.Fatalf("%s while an upgrade waits: %d %v", plan, code, out)
		}
	}
	// A schedule KIFF didn't make is never released or reused.
	theirs := billing.Schedule{ID: "sub_sched_2", Status: "active", Metadata: map[string]string{"x": "y"}, Phases: []billing.SchedulePhase{{}, {}}}
	foreign := subscriptionAt("price_max")
	foreign.Schedule = theirs.ID
	f = &fakeTiers{sub: foreign, schedule: theirs}
	w.stripe = f
	if code, out := w.do(t, http.MethodPost, `{"plan":"solo_max"}`, keyed); code != http.StatusConflict || out["error"] != "change_pending" {
		t.Fatalf("theirs: %d %v %v", code, out, f.calls)
	}
	// A bare schedule an earlier try left is finished by the downgrade.
	bare := billing.Schedule{ID: "sub_sched_3", Status: "active", Phases: []billing.SchedulePhase{{}}}
	left := subscriptionAt("price_max")
	left.Schedule = bare.ID
	f = &fakeTiers{sub: left, schedule: bare}
	w.stripe = f
	if code, _ := w.do(t, http.MethodPost, `{"plan":"solo"}`, keyed); code != http.StatusOK || len(f.bare) != 1 || f.bare[0] != "sub_sched_3" {
		t.Fatalf("bare: %d %v", code, f.bare)
	}
	// The tier the plan has, nothing waiting: nothing to do.
	f = &fakeTiers{sub: subscriptionAt("price_plus")}
	w.stripe = f
	if code, out := w.do(t, http.MethodPost, `{"plan":"solo_plus"}`, keyed); code != http.StatusOK || out["change"] != "none" || len(f.changes) != 0 {
		t.Fatalf("same tier: %d %v", code, out)
	}
}

// A subscription Stripe doesn't bill at Solo on a pinned price is never
// changed here.
func TestBillingTierOnlyOnAPinnedSolo(t *testing.T) {
	odd := subscriptionAt("price_solo")
	odd.Items.Data[0].Price.ID = "price_unpinned"
	for name, sub := range map[string]billing.Subscription{"unpinned": odd, "canceled": func() billing.Subscription {
		s := subscriptionAt("price_solo")
		s.Status = "canceled"
		return s
	}()} {
		f := &fakeTiers{sub: sub}
		w := tierWorld{meta: onStripeAt, on: true, tiersOn: true, stripe: f}
		if code, out := w.do(t, http.MethodPost, `{"plan":"solo_max"}`, keyed); code != http.StatusConflict || out["error"] != "no_web_plan" || len(f.changes) != 0 {
			t.Fatalf("%s: %d %v", name, code, out)
		}
	}
}

// The confirm sheet: what an upgrade invoices now, or when a downgrade takes
// effect, and the new tier's credits. Nothing is written.
func TestBillingTierPreview(t *testing.T) {
	f := &fakeTiers{sub: subscriptionAt("price_solo")}
	w := tierWorld{meta: onStripeAt, on: true, tiersOn: true, stripe: f}
	code, out := w.do(t, http.MethodGet, "plan=solo_plus", nil)
	charge, _ := out["charge"].(map[string]any)
	if code != http.StatusOK || out["change"] != "now" || charge["amount"] != float64(1500) || charge["currency"] != "eur" ||
		charge["text"] != "€15" || out["credits"] != float64(meter.SoloIncluded(tenant.TierPlus)) {
		t.Fatalf("preview up: %d %v", code, out)
	}
	if len(f.changes) != 1 || f.changes[0].PriceID != "price_plus" || f.changes[0].Key != "" {
		t.Fatalf("preview asked: %+v", f.changes)
	}
	f = &fakeTiers{sub: subscriptionAt("price_max")}
	w.stripe = f
	code, out = w.do(t, http.MethodGet, "plan=solo", nil)
	if code != http.StatusOK || out["change"] != "period_end" || out["from"] != "2027-01-01T00:00:00Z" || out["charge"] != nil {
		t.Fatalf("preview down: %d %v", code, out)
	}
	if strings.Join(f.calls, ",") != "read sub_1" {
		t.Fatalf("preview down asked: %v", f.calls)
	}
}
