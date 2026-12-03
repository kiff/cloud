package handlers

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/offering"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/switches"
	"github.com/kiff/cloud/api/internal/tenant"
)

type fakeCheckout struct {
	got  billing.Checkout
	pack billing.PackCheckout
}

func (f *fakeCheckout) CreatePackCheckout(_ context.Context, c billing.PackCheckout) (string, error) {
	f.pack = c
	return "https://checkout.stripe.com/c/pay/cs_pack", nil
}

func (f *fakeCheckout) CreateCheckout(_ context.Context, c billing.Checkout) (string, error) {
	f.got = c
	return "https://checkout.stripe.com/c/pay/cs_test", nil
}

// pinnedSolo are Solo's three prices as the deployment pins them at boot.
var pinnedSolo = billing.TierPrices{"price_solo": tenant.TierSolo, "price_plus": tenant.TierPlus, "price_max": tenant.TierMax}

// asSeeded is what's on sale before any operator changes it, for the items
// in c: offering.Catalog read with switches from an empty table.
func asSeeded(c packs.Catalog) ([]offering.Item, func(context.Context, string) bool) {
	r := &switches.Reader{Store: &switches.MemoryStore{}}
	return offering.Catalog(c), r.On
}

// seededCatalog is the pack table built in.
func seededCatalog(t *testing.T) packs.Catalog {
	t.Helper()
	c, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	return c
}

type fakeMembers []membership.Member

func (f fakeMembers) List(context.Context, string) ([]membership.Member, error) { return f, nil }

// The v1 checkout: the trial starts, or goes on, at
// checkout with a card; Team's seats are its people; a subscribed,
// internal or company account doesn't check out again.
func TestBillingCheckout(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	run := func(meta map[string]any, role membership.Role, body string, members fakeMembers) (int, *fakeCheckout) {
		t.Helper()
		tenants := tenant.NewMemoryStore()
		id := tenant.NewID()
		if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "acme", Status: tenant.StatusActive, Metadata: meta}); err != nil {
			t.Fatal(err)
		}
		f := &fakeCheckout{}
		mux := http.NewServeMux()
		NewBillingCheckoutHandler(tenants, f, members, "https://app.kiff.dev", nil).WithOffering(asSeeded(seededCatalog(t))).WithClock(func() time.Time { return now }).WithPrices(pinnedSolo, nil).Register(mux)
		who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: role, Roles: membership.IdentityRoles(role)}
		return serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", body, nil).Code, f
	}
	company := `{"plan": "team"}`

	// Solo is sold on the web as in the app stores (one offering
	// everywhere), with no switch: billed from its first day.
	if code, f := run(nil, membership.RoleAdmin, `{"plan": "solo"}`, nil); code != http.StatusOK || f.got.Plan != "solo" || !f.got.TrialEnd.IsZero() {
		t.Fatalf("solo on the web: %d %+v", code, f.got)
	}
	// An account a store bills, or one Stripe already bills, isn't sold
	// Solo here: nothing opened.
	for name, meta := range map[string]map[string]any{
		"apple":  {tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple"},
		"google": {tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google"},
		"stripe": {tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe", billing.MetaBillingStatus: billing.StatusActive},
	} {
		if code, f := run(meta, membership.RoleAdmin, `{"plan": "solo"}`, nil); code != http.StatusConflict || f.got.Plan != "" {
			t.Fatalf("solo on an account %s bills: %d %+v", name, code, f.got)
		}
	}
	// A member without billing opens nothing.
	if code, f := run(nil, membership.RoleViewer, `{"plan": "solo"}`, nil); code == http.StatusOK || f.got.Plan != "" {
		t.Fatalf("solo by a viewer: %d %+v", code, f.got)
	}
	// No free trial: a plan is billed from its first day, whatever a trial
	// once said.
	code, f := run(nil, membership.RoleAdmin, company, nil)
	if code != http.StatusOK || !f.got.TrialEnd.IsZero() || f.got.Plan != "team" || f.got.SuccessURL != "https://app.kiff.dev/dashboard/settings?billing=done" || f.got.CancelURL != "https://app.kiff.dev/dashboard/settings" {
		t.Fatalf("no plan: %d %+v", code, f.got)
	}
	// Company comes back to Settings even when /upgrade's flag is sent.
	if code, f := run(nil, membership.RoleAdmin, `{"plan": "team", "from": "upgrade"}`, nil); code != http.StatusOK ||
		f.got.SuccessURL != "https://app.kiff.dev/dashboard/settings?billing=done" || f.got.CancelURL != "https://app.kiff.dev/dashboard/settings" {
		t.Fatalf("company with the upgrade flag: %d %+v", code, f.got)
	}
	end := now.AddDate(0, 0, 3)
	if code, f := run(map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: end.Format(time.RFC3339)}, membership.RoleAdmin, company, nil); code != http.StatusOK || !f.got.TrialEnd.IsZero() {
		t.Fatalf("a trial running: %d %+v", code, f.got)
	}
	if code, f := run(map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: now.AddDate(0, 0, -1).Format(time.RFC3339)}, membership.RoleAdmin, company, nil); code != http.StatusOK || !f.got.TrialEnd.IsZero() {
		t.Fatalf("ended: %d %+v", code, f.got)
	}
	// Team: its admins and editors, at least 1; approvers are free.
	people := fakeMembers{{Role: membership.RoleAdmin}, {Role: membership.RoleEditor}, {Role: membership.RoleEditor}, {Role: membership.RoleApprover}}
	if code, f := run(nil, membership.RoleAdmin, `{"plan": "team"}`, people); code != http.StatusOK || f.got.Seats != 3 || f.got.Plan != "team" {
		t.Fatalf("team: %d %+v", code, f.got)
	}
	if code, f := run(nil, membership.RoleAdmin, `{"plan": "team"}`, nil); code != http.StatusOK || f.got.Seats != 1 {
		t.Fatalf("team of one: %d %+v", code, f.got)
	}
	for name, c := range map[string]struct {
		meta map[string]any
		role membership.Role
		body string
		want int
	}{
		"already subscribed": {map[string]any{tenant.MetadataKeyPlan: "team", billing.MetaBillingStatus: "active"}, membership.RoleAdmin, company, http.StatusConflict},
		"internal":           {map[string]any{tenant.MetadataKeyPlan: "internal"}, membership.RoleAdmin, company, http.StatusConflict},
		"a viewer":           {nil, membership.RoleViewer, company, http.StatusForbidden},
		"no such plan":       {nil, membership.RoleAdmin, `{"plan": "gold"}`, http.StatusBadRequest},
		"yearly":             {nil, membership.RoleAdmin, `{"plan": "team", "yearly": true}`, http.StatusBadRequest},
		// Google Play's Solo is managed in Google Play: no
		// Stripe plan beside it.
		"billed by google": {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google"}, membership.RoleAdmin, company, http.StatusConflict},
	} {
		if code, _ := run(c.meta, c.role, c.body, nil); code != c.want {
			t.Errorf("%s: %d, want %d", name, code, c.want)
		}
	}

	// Solo → Team on an account Apple bills (the shared-tafs design, option a): Team
	// starts now, and the Solo days Apple was paid for are Team days,
	// unbilled until they end, whatever billing status Apple set.
	paidUntil := now.AddDate(0, 0, 12)
	appleSolo := map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple",
		billing.MetaBillingStatus: "active", appstore.MetaExpiresAt: paidUntil.Format(time.RFC3339)}
	if code, f := run(appleSolo, membership.RoleAdmin, `{"plan": "team"}`, people); code != http.StatusOK || !f.got.TrialEnd.Equal(paidUntil) || !f.got.AppleCredit || f.got.Seats != 3 {
		t.Fatalf("apple solo to team: %d %+v", code, f.got)
	}
	// Solo days that end within the hour: nothing left to credit.
	appleSolo[appstore.MetaExpiresAt] = now.Add(30 * time.Minute).Format(time.RFC3339)
	if code, f := run(appleSolo, membership.RoleAdmin, `{"plan": "team"}`, nil); code != http.StatusOK || !f.got.TrialEnd.IsZero() || f.got.AppleCredit {
		t.Fatalf("apple solo ending: %d %+v", code, f.got)
	}
	// A store free trial (none is offered on Solo today) isn't a paid Solo: Team isn't
	// sold beside it, since the trial would become paid Solo and the person would pay twice.
	appleTrial := map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyBillingSource: "apple",
		tenant.MetadataKeyTrialEndsAt: end.Format(time.RFC3339), appstore.MetaExpiresAt: end.Format(time.RFC3339)}
	if code, f := run(appleTrial, membership.RoleAdmin, `{"plan": "team"}`, nil); code != http.StatusConflict || f.got.Plan != "" {
		t.Fatalf("apple trial to team: %d %+v", code, f.got)
	}
}

// A pack is a one-time checkout for the billing admin, whoever bills the
// plan; it carries the account, the pack's price and the open request it
// answers.
func TestBillingCheckoutPacks(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC)
	// The checkout still sells a pack with a Stripe price; production's
	// table has none now, so the test brings its own. vonk has none: it is
	// no longer sold.
	catalog, err := packs.ParseCatalog([]byte(`{"packs": [
		{"id": "pico", "name": "Pico", "tasks": 12, "stripe_price": "kiff_pack_pico", "apple_product": "bot.tafs.pack.pico"},
		{"id": "vonk", "name": "Vonk", "tasks": 30, "apple_product": "bot.tafs.pack.vonk"},
		{"id": "rayo", "name": "Rayo", "tasks": 70, "stripe_price": "kiff_pack_rayo", "apple_product": "bot.tafs.pack.rayo"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	requests := packs.NewMemory()
	tenants := tenant.NewMemoryStore()
	ids := map[string]string{}
	for name, meta := range map[string]map[string]any{
		"apple":    {tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple"},
		"stripe":   {tenant.MetadataKeyPlan: "team", tenant.MetadataKeyBillingSource: "stripe", billing.MetaStripeCustomerID: "cus_1"},
		"internal": {tenant.MetadataKeyPlan: "internal"},
	} {
		ids[name] = tenant.NewID()
		if err := tenants.Create(ctx, tenant.Tenant{ID: ids[name], Slug: name, Status: tenant.StatusActive, Metadata: meta}); err != nil {
			t.Fatal(err)
		}
	}
	open, _ := requests.Ask(ctx, packs.Request{TenantID: ids["stripe"], AskedBy: "bob", Pack: "rayo", CreatedAt: now, ExpiresAt: now.AddDate(0, 0, 5)})
	declined, _ := requests.Ask(ctx, packs.Request{TenantID: ids["stripe"], AskedBy: "carol", Pack: "pico", CreatedAt: now, ExpiresAt: now.AddDate(0, 0, 5)})
	if _, err := requests.Decline(ctx, ids["stripe"], declined.ID, "alice", "", now); err != nil {
		t.Fatal(err)
	}
	f := &fakeCheckout{}
	mux := http.NewServeMux()
	// Every cell on, so the test's own packs of tasks are on sale.
	NewBillingCheckoutHandler(tenants, f, nil, "https://app.kiff.dev", nil).WithPacks(catalog, requests).WithClock(func() time.Time { return now }).
		WithOffering(offering.Catalog(catalog), func(context.Context, string) bool { return true }).
		WithPrices(nil, billing.PackPrices{"price_pico": "pico", "price_rayo": "rayo"}).Register(mux)
	post := func(account string, role membership.Role, body string) int {
		who := auth.Identity{Subject: "alice", Tenant: ids[account], MemberRole: role, Roles: membership.IdentityRoles(role)}
		return serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", body, nil).Code
	}
	// Apple bills the plan; a pack is still sold here.
	if code := post("apple", membership.RoleAdmin, `{"pack": "pico"}`); code != http.StatusOK || f.pack.Pack != "pico" || f.pack.PriceID != "price_pico" || f.pack.TenantID != ids["apple"] {
		t.Fatalf("apple-billed: %d %+v", code, f.pack)
	}
	if code := post("stripe", membership.RoleAdmin, `{"pack": "rayo", "request_id": "`+open.ID+`"}`); code != http.StatusOK ||
		f.pack.RequestID != open.ID || f.pack.AnsweredBy != "alice" || f.pack.CustomerID != "cus_1" {
		t.Fatalf("answering a request: %d %+v", code, f.pack)
	}
	// Where Stripe sends the browser back: /upgrade only when /upgrade's flag
	// says /upgrade started the checkout; Settings, as before, for anything
	// else, a request's answer included. No address is ever taken from the
	// body.
	settings := [2]string{"https://app.kiff.dev/dashboard/settings?pack=done", "https://app.kiff.dev/dashboard/settings"}
	if got := [2]string{f.pack.SuccessURL, f.pack.CancelURL}; got != settings {
		t.Errorf("answering a request: returns to %q, want %q", got, settings)
	}
	evil := `"success_url": "https://evil.example", "cancel_url": "https://evil.example", "next": "https://evil.example", "return": "https://evil.example"`
	for body, want := range map[string][2]string{
		`{"pack": "pico", "from": "upgrade", ` + evil + `}`: {"https://app.kiff.dev/upgrade?paid=pack", "https://app.kiff.dev/upgrade"},
		`{"pack": "pico", ` + evil + `}`:                    settings,
		`{"pack": "pico", "from": ""}`:                      settings,
		`{"pack": "pico", "from": "UPGRADE"}`:               settings,
		`{"pack": "pico", "from": "upgrade "}`:              settings,
		`{"pack": "pico", "from": "dashboard"}`:             settings,
		`{"pack": "pico", "from": "https://evil.example"}`:  settings,
	} {
		f.pack = billing.PackCheckout{}
		if code := post("apple", membership.RoleAdmin, body); code != http.StatusOK || [2]string{f.pack.SuccessURL, f.pack.CancelURL} != want {
			t.Errorf("%s: %d %q %q, want %q", body, code, f.pack.SuccessURL, f.pack.CancelURL, want)
		}
	}
	for name, c := range map[string]struct {
		account string
		role    membership.Role
		body    string
		want    int
	}{
		"a member":            {"stripe", membership.RoleEditor, `{"pack": "rayo"}`, http.StatusForbidden},
		"no such pack":        {"stripe", membership.RoleAdmin, `{"pack": "giga"}`, http.StatusBadRequest},
		"a pack not sold":     {"stripe", membership.RoleAdmin, `{"pack": "vonk"}`, http.StatusConflict},
		"no limit":            {"internal", membership.RoleAdmin, `{"pack": "rayo"}`, http.StatusConflict},
		"an answered request": {"stripe", membership.RoleAdmin, `{"pack": "pico", "request_id": "` + declined.ID + `"}`, http.StatusConflict},
		"another's request":   {"apple", membership.RoleAdmin, `{"pack": "rayo", "request_id": "` + open.ID + `"}`, http.StatusNotFound},
	} {
		if code := post(c.account, c.role, c.body); code != c.want {
			t.Errorf("%s: %d, want %d", name, code, c.want)
		}
	}
	// A pack no longer sold, asked for before it stopped: the admin's
	// approval opens nothing at Stripe.
	old, _ := requests.Ask(ctx, packs.Request{TenantID: ids["stripe"], AskedBy: "dave", Pack: "vonk", CreatedAt: now, ExpiresAt: now.AddDate(0, 0, 5)})
	f.pack = billing.PackCheckout{}
	if code := post("stripe", membership.RoleAdmin, `{"pack": "vonk", "request_id": "`+old.ID+`"}`); code != http.StatusConflict || f.pack.Pack != "" {
		t.Fatalf("approving a request for a pack not sold: %d %+v", code, f.pack)
	}
}

// The packs of credits the stores sell are sold on the web too (one offering
// everywhere): to an account on Solo, whoever bills its plan, at the catalog's
// own Stripe price. A pack KIFF doesn't sell on the web (no Stripe price, or
// sold once per account) opens nothing, and nor does one on an account with no
// Solo to add credits to.
func TestBillingCheckoutSellsCreditPacks(t *testing.T) {
	ctx := context.Background()
	catalog, err := packs.ParseCatalog([]byte(`{"packs": [
		{"id": "credits-500", "name": "500 credits", "credits": 500, "stripe_price": "kiff_credits_500", "apple_product": "bot.tafs.credits.500"},
		{"id": "credits-app", "name": "App only", "credits": 900, "apple_product": "bot.tafs.credits.app"},
		{"id": "credits-once", "name": "Once", "credits": 7000, "once": true, "google_product": "bot.tafs.credits.once"}]}`))
	if err != nil {
		t.Fatal(err)
	}
	tenants := tenant.NewMemoryStore()
	pins := billing.PackPrices{"price_c500": "credits-500"}
	open := func(meta map[string]any, pack string) (int, string, billing.PackCheckout) {
		id := tenant.NewID()
		if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "s-" + id, Status: tenant.StatusActive, Metadata: meta}); err != nil {
			t.Fatal(err)
		}
		f := &fakeCheckout{}
		mux := http.NewServeMux()
		NewBillingCheckoutHandler(tenants, f, nil, "https://app.kiff.dev", nil).WithPacks(catalog, packs.NewMemory()).WithOffering(asSeeded(catalog)).
			WithPrices(nil, pins).Register(mux)
		who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}
		rec := serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", `{"pack": "`+pack+`"}`, nil)
		return rec.Code, rec.Body.String(), f.pack
	}
	for name, meta := range map[string]map[string]any{
		"Solo the App Store bills":      {tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple"},
		"Solo Google Play bills":        {tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google"},
		"Solo Stripe bills":             {tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe", billing.MetaBillingStatus: billing.StatusActive},
		"Solo Plus the App Store bills": {tenant.MetadataKeyPlan: "solo", tenant.MetadataKeySoloTier: "plus", tenant.MetadataKeyBillingSource: "apple"},
	} {
		code, body, got := open(meta, "credits-500")
		if code != http.StatusOK || got.Pack != "credits-500" || got.PriceID != "price_c500" || got.SuccessURL != "https://app.kiff.dev/dashboard/settings?pack=done" {
			t.Fatalf("%s: %d %s %+v", name, code, body, got)
		}
	}
	for name, c := range map[string]struct {
		meta map[string]any
		pack string
		want string
	}{
		"a pack the web doesn't sell":  {map[string]any{tenant.MetadataKeyPlan: "solo"}, "credits-app", "pack_not_sold"},
		"a pack sold once per account": {map[string]any{tenant.MetadataKeyPlan: "solo"}, "credits-once", "pack_not_sold"},
		"an account with no plan":      {nil, "credits-500", "packs_need_solo"},
		"an account on Company":        {map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeyBillingSource: "stripe"}, "credits-500", "packs_need_solo"},
	} {
		code, body, got := open(c.meta, c.pack)
		if code != http.StatusConflict || !strings.Contains(body, `"`+c.want+`"`) || got.Pack != "" {
			t.Fatalf("%s: %d %s %+v", name, code, body, got)
		}
	}
	// Its price not pinned at boot (moved, or not at the table's amount): not
	// sold, nothing opened, so nobody pays for what wouldn't be granted.
	pins = billing.PackPrices{}
	if code, body, got := open(map[string]any{tenant.MetadataKeyPlan: "solo"}, "credits-500"); code != http.StatusConflict || !strings.Contains(body, `"pack_not_sold"`) || got.Pack != "" {
		t.Fatalf("an unpinned pack: %d %s %+v", code, body, got)
	}
}

// Solo at a tier whose price wasn't pinned at boot isn't sold: no checkout
// opens, as its payment would be refused.
func TestBillingCheckoutSellsOnlyPinnedPlans(t *testing.T) {
	ctx := context.Background()
	tenants := tenant.NewMemoryStore()
	id := tenant.NewID()
	if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "p", Status: tenant.StatusActive}); err != nil {
		t.Fatal(err)
	}
	for name, pins := range map[string]billing.TierPrices{"none": nil, "only the tiers": {"price_plus": tenant.TierPlus, "price_max": tenant.TierMax}} {
		f := &fakeCheckout{}
		mux := http.NewServeMux()
		NewBillingCheckoutHandler(tenants, f, nil, "https://app.kiff.dev", nil).WithOffering(asSeeded(seededCatalog(t))).WithTiers(func(context.Context) bool { return true }).WithPrices(pins, nil).Register(mux)
		who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}
		rec := serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", `{"plan": "solo"}`, nil)
		if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"plan_not_sold"`) || f.got.Plan != "" {
			t.Fatalf("%s: %d %s %+v", name, rec.Code, rec.Body.String(), f.got)
		}
	}
	// Pinned: opened on the pinned ID.
	f := &fakeCheckout{}
	mux := http.NewServeMux()
	NewBillingCheckoutHandler(tenants, f, nil, "https://app.kiff.dev", nil).WithOffering(asSeeded(seededCatalog(t))).WithPrices(pinnedSolo, nil).Register(mux)
	who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}
	if rec := serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", `{"plan": "solo"}`, nil); rec.Code != http.StatusOK || f.got.PriceID != "price_solo" {
		t.Fatalf("pinned: %d %+v", rec.Code, f.got)
	}
}

// Solo Plus and Solo Max on the web: the plan names one of KIFF's own prices,
// only while the solo_tiers switch is on, only for whoever manages billing,
// never on an account an app store bills or a plan Stripe already bills, and
// nothing from the request but the plan reaches Stripe.
func TestBillingCheckoutSoloTiers(t *testing.T) {
	ctx := context.Background()
	run := func(meta map[string]any, role membership.Role, body string, on bool) (int, string, *fakeCheckout) {
		t.Helper()
		tenants := tenant.NewMemoryStore()
		id := tenant.NewID()
		if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "acme", Status: tenant.StatusActive, Metadata: meta}); err != nil {
			t.Fatal(err)
		}
		f := &fakeCheckout{}
		mux := http.NewServeMux()
		NewBillingCheckoutHandler(tenants, f, nil, "https://app.kiff.dev", nil).WithOffering(asSeeded(seededCatalog(t))).
			WithTiers(func(context.Context) bool { return on }).WithPrices(pinnedSolo, nil).Register(mux)
		who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: role, Roles: membership.IdentityRoles(role)}
		rec := serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", body, nil)
		return rec.Code, rec.Body.String(), f
	}
	// On, for an account with no plan: the tier's checkout, its plan as sent, nothing else from the request.
	for _, plan := range []string{"solo_plus", "solo_max"} {
		code, _, f := run(nil, membership.RoleAdmin, `{"plan": "`+plan+`", "price": "price_evil", "amount": 1, "seats": 9}`, true)
		if code != http.StatusOK || f.got.Plan != plan || f.got.Seats != 0 || !f.got.TrialEnd.IsZero() || f.got.AppleCredit ||
			f.got.SuccessURL != "https://app.kiff.dev/dashboard/settings?billing=done" {
			t.Fatalf("%s: %d %+v", plan, code, f.got)
		}
	}
	// Where Stripe sends the browser back: /upgrade only when /upgrade's flag
	// says /upgrade started the checkout; Settings, as before, for anything
	// else. No address is ever taken from the body.
	evil := `"success_url": "https://evil.example", "cancel_url": "https://evil.example", "next": "https://evil.example", "return": "https://evil.example"`
	for body, want := range map[string][2]string{
		`{"plan": "solo_plus", "from": "upgrade", ` + evil + `}`: {"https://app.kiff.dev/upgrade?paid=plan", "https://app.kiff.dev/upgrade"},
		`{"plan": "solo_plus", ` + evil + `}`:                    {"https://app.kiff.dev/dashboard/settings?billing=done", "https://app.kiff.dev/dashboard/settings"},
		`{"plan": "solo_plus", "from": ""}`:                      {"https://app.kiff.dev/dashboard/settings?billing=done", "https://app.kiff.dev/dashboard/settings"},
		`{"plan": "solo_plus", "from": "Upgrade"}`:               {"https://app.kiff.dev/dashboard/settings?billing=done", "https://app.kiff.dev/dashboard/settings"},
		`{"plan": "solo_plus", "from": "settings"}`:              {"https://app.kiff.dev/dashboard/settings?billing=done", "https://app.kiff.dev/dashboard/settings"},
		`{"plan": "solo_plus", "from": "/upgrade?paid=plan"}`:    {"https://app.kiff.dev/dashboard/settings?billing=done", "https://app.kiff.dev/dashboard/settings"},
		`{"plan": "solo_plus", "from": "https://evil.example"}`:  {"https://app.kiff.dev/dashboard/settings?billing=done", "https://app.kiff.dev/dashboard/settings"},
	} {
		code, _, f := run(nil, membership.RoleAdmin, body, true)
		if code != http.StatusOK || f.got.SuccessURL != want[0] || f.got.CancelURL != want[1] {
			t.Errorf("%s: %d %q %q, want %q %q", body, code, f.got.SuccessURL, f.got.CancelURL, want[0], want[1])
		}
	}
	// Off: not sold, nothing opened.
	if code, body, f := run(nil, membership.RoleAdmin, `{"plan": "solo_plus"}`, false); code != http.StatusConflict || !strings.Contains(body, "tiers_not_sold") || f.got.Plan != "" {
		t.Fatalf("switch off: %d %s %+v", code, body, f.got)
	}
	// A plan outside the closed set is refused.
	if code, _, f := run(nil, membership.RoleAdmin, `{"plan": "solo_ultra"}`, true); code != http.StatusBadRequest || f.got.Plan != "" {
		t.Fatalf("unknown plan: %d %+v", code, f.got)
	}
	// Only whoever manages billing.
	if code, _, f := run(nil, membership.RoleEditor, `{"plan": "solo_plus"}`, true); code != http.StatusForbidden || f.got.Plan != "" {
		t.Fatalf("an editor: %d %+v", code, f.got)
	}
	// One plan at a time: an app store's Solo is changed in that store, a Stripe plan in the portal.
	for name, c := range map[string]struct {
		meta map[string]any
		want string
	}{
		"apple":    {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: string(tenant.BillingApple)}, "billed_by_apple"},
		"google":   {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: string(tenant.BillingGoogle)}, "billed_by_google"},
		"stripe":   {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: string(tenant.BillingStripe), billing.MetaBillingStatus: billing.StatusActive}, "already_subscribed"},
		"team":     {map[string]any{tenant.MetadataKeyPlan: "team", billing.MetaBillingStatus: billing.StatusPastDue}, "already_subscribed"},
		"internal": {map[string]any{tenant.MetadataKeyPlan: "internal"}, "arranged with KIFF"},
	} {
		if code, body, f := run(c.meta, membership.RoleAdmin, `{"plan": "solo_max"}`, true); code != http.StatusConflict || !strings.Contains(body, c.want) || f.got.Plan != "" {
			t.Fatalf("%s: %d %s %+v", name, code, body, f.got)
		}
	}
	// The portal doesn't switch tiers: the message says to cancel there, then choose here.
	if _, body, _ := run(map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: string(tenant.BillingStripe), billing.MetaBillingStatus: billing.StatusActive},
		membership.RoleAdmin, `{"plan": "solo_max"}`, true); !strings.Contains(body, "Cancel your current plan in the billing portal") || strings.Contains(body, "Change the plan") {
		t.Fatalf("already subscribed says: %s", body)
	}
	// KIFF's words in the reader's language: a German reader is told in German.
	{
		tenants := tenant.NewMemoryStore()
		id := tenant.NewID()
		if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "acme", Status: tenant.StatusActive}); err != nil {
			t.Fatal(err)
		}
		mux := http.NewServeMux()
		NewBillingCheckoutHandler(tenants, &fakeCheckout{}, nil, "https://app.kiff.dev", nil).WithOffering(asSeeded(seededCatalog(t))).WithTiers(func(context.Context) bool { return false }).Register(mux)
		who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}
		rec := serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", `{"plan": "solo_plus"}`, map[string]string{"Accept-Language": "de-DE,de;q=0.9"})
		if !strings.Contains(rec.Body.String(), "noch nicht im Verkauf") {
			t.Fatalf("not in German: %s", rec.Body.String())
		}
	}
	// Monthly only.
	if code, _, f := run(nil, membership.RoleAdmin, `{"plan": "solo_plus", "yearly": true}`, true); code != http.StatusBadRequest || f.got.Plan != "" {
		t.Fatalf("yearly: %d %+v", code, f.got)
	}
}

// Invariant: a web checkout opens only for what's on sale on the web now: a cell an operator switched off (sold.<item>.web)
// refuses its checkout before anything opens at Stripe, and so does every cell while the switches can't be read, or with no
// offering wired in at all.
// Category: money
// Attack: a desktop app or a script posting {"plan": "solo_max"} or {"pack": "credits-5000"} straight to the checkout after
// the operator took it off sale, or while the switches table is down
func TestBillingCheckoutSellsOnlyWhatsOnSale(t *testing.T) {
	ctx := context.Background()
	catalog := seededCatalog(t)
	off := &switches.MemoryStore{}
	for _, item := range []string{offering.Solo, offering.SoloMax, offering.Company, "credits-5000"} {
		if err := off.Set(ctx, switches.Switch{Name: offering.SwitchName(item, offering.Web), Reason: "test", ChangedBy: "test", ChangedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	readers := map[string]func(context.Context, string) bool{
		"switched off": (&switches.Reader{Store: off}).On,
		"unreadable":   (&switches.Reader{Store: switches.Failing{Err: context.DeadlineExceeded}}).On,
		"not wired":    nil,
	}
	solo := map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple"}
	for name, on := range readers {
		for _, c := range []struct {
			meta map[string]any
			body string
			want string
		}{
			{nil, `{"plan": "solo"}`, "plan_not_sold"},
			{nil, `{"plan": "solo_max"}`, "plan_not_sold"},
			{nil, `{"plan": "team"}`, "plan_not_sold"},
			{solo, `{"pack": "credits-5000"}`, "pack_not_sold"},
		} {
			tenants := tenant.NewMemoryStore()
			id := tenant.NewID()
			if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "acme", Status: tenant.StatusActive, Metadata: c.meta}); err != nil {
				t.Fatal(err)
			}
			f := &fakeCheckout{}
			mux := http.NewServeMux()
			NewBillingCheckoutHandler(tenants, f, nil, "https://app.kiff.dev", nil).WithPacks(catalog, packs.NewMemory()).
				WithOffering(offering.Catalog(catalog), on).WithTiers(func(context.Context) bool { return true }).
				WithPrices(pinnedSolo, billing.PackPrices{"price_c5000": "credits-5000", "price_c500": "credits-500"}).Register(mux)
			who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}
			rec := serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", c.body, nil)
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), `"`+c.want+`"`) || f.got.Plan != "" || f.pack.Pack != "" {
				t.Fatalf("%s, %s: %d %s", name, c.body, rec.Code, rec.Body.String())
			}
			if c.want == "plan_not_sold" && !strings.Contains(rec.Body.String(), "This plan isn't sold here right now.") {
				t.Fatalf("%s, %s: says %s", name, c.body, rec.Body.String())
			}
		}
	}
	// The cells left on still sell, from the same table.
	tenants := tenant.NewMemoryStore()
	id := tenant.NewID()
	if err := tenants.Create(ctx, tenant.Tenant{ID: id, Slug: "acme", Status: tenant.StatusActive, Metadata: solo}); err != nil {
		t.Fatal(err)
	}
	f := &fakeCheckout{}
	mux := http.NewServeMux()
	NewBillingCheckoutHandler(tenants, f, nil, "https://app.kiff.dev", nil).WithPacks(catalog, packs.NewMemory()).
		WithOffering(offering.Catalog(catalog), readers["switched off"]).WithPrices(pinnedSolo, billing.PackPrices{"price_c500": "credits-500"}).Register(mux)
	who := auth.Identity{Subject: "alice", Tenant: id, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}
	if rec := serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", `{"pack": "credits-500"}`, nil); rec.Code != http.StatusOK || f.pack.Pack != "credits-500" {
		t.Fatalf("a pack left on sale: %d %s", rec.Code, rec.Body.String())
	}
	// A pack on an account with no plan says why, in KIFF's words.
	none := tenant.NewID()
	if err := tenants.Create(ctx, tenant.Tenant{ID: none, Slug: "none", Status: tenant.StatusActive}); err != nil {
		t.Fatal(err)
	}
	who.Tenant = none
	if rec := serve(mux, who, http.MethodPost, "/v1/me/billing/checkout", `{"pack": "credits-500"}`, nil); rec.Code != http.StatusConflict ||
		!strings.Contains(rec.Body.String(), "Packs of credits go with a Solo plan. Choose one first.") {
		t.Fatalf("packs need Solo: %d %s", rec.Code, rec.Body.String())
	}
}
