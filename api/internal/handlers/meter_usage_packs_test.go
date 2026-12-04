package handlers

import (
	"context"
	"encoding/json"
	"log/slog"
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
	"github.com/kiff/cloud/api/internal/tenant"
)

// packsRig is the usage read with packs, requests and the app's tokens.
func packsRig(t *testing.T, meta map[string]any) (*usageRig, *packs.Memory) {
	t.Helper()
	r := newUsageRig(t, meta)
	catalog, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	r.catalog = catalog
	ledger := packs.NewMemory()
	r.mux = http.NewServeMux()
	NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithPacks(ledger, catalog).WithRequests(ledger).
		WithApple(appstore.NewMemoryAccounts()).
		WithClock(func() time.Time { return r.now }).Register(r.mux)
	return r, ledger
}

func (r *usageRig) getAs(who auth.Identity, path string) map[string]any {
	r.t.Helper()
	rr := serve(r.mux, who, http.MethodGet, path, "", nil)
	if rr.Code != http.StatusOK {
		r.t.Fatalf("GET %s: %d %s", path, rr.Code, rr.Body.String())
	}
	var out map[string]any
	if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil {
		r.t.Fatal(err)
	}
	return out
}

// Tasks are counted no more, and packs of tasks neither held nor sold:
// the read keeps their fields, in the shape apps from before decode, with
// nothing in them. The store sells only packs of credits, and Solo; the
// account's token stays the billing admin's.
func TestUsageReadIsInert(t *testing.T) {
	r, ledger := packsRig(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple"})
	ctx := context.Background()
	r.meter.tasks = 30
	r.meter.byAgent = map[string]int{"taf-refunds": 30}
	r.meter.free = map[string]int{"read": 80}
	if _, _, err := ledger.Record(ctx, packs.Grant{TenantID: r.id, Pack: "rayo", Tasks: 70, Source: packs.SourceApple, SourceTxn: "2000", At: r.now.AddDate(0, 0, -40)}); err != nil {
		t.Fatal(err)
	}
	out := r.get("/v1/me/usage")
	tasks := out["tasks"].(map[string]any)
	if num(tasks["counted"]) != 0 || num(tasks["included"]) != 0 || num(tasks["packs"]) != 0 || num(tasks["used"]) != 0 || tasks["left"] != nil ||
		num(tasks["ceiling"]) != 0 || tasks["ceiling_reached"] != false || len(tasks["by_agent"].([]any)) != 0 || len(tasks["free"].(map[string]any)) != 0 {
		t.Fatalf("tasks: %v", tasks)
	}
	if list := out["pack_list"].([]any); len(list) != 0 || out["can_add_tasks"] != false || out["can_add_packs"] != false || out["trial"] != nil {
		t.Fatalf("packs of tasks: %v %v %v %v", list, out["can_add_tasks"], out["can_add_packs"], out["trial"])
	}
	store := out["store"].(map[string]any)
	if store["app_account_token"] == "" || store["app_account_token"] == nil || len(store["packs"].([]any)) != len(r.catalog.CreditPacks())-len(r.catalog.OncePacks())-startsOff(r.catalog) || store["solo_product"] == "" {
		t.Fatalf("store: %v", store)
	}
	if again := r.get("/v1/me/usage")["store"].(map[string]any)["app_account_token"]; again != store["app_account_token"] {
		t.Fatalf("the token changed: %v %v", again, store["app_account_token"])
	}
	viewer := auth.Identity{Subject: "vic", Tenant: r.id, MemberRole: membership.RoleViewer, Roles: membership.IdentityRoles(membership.RoleViewer)}
	if out := r.getAs(viewer, "/v1/me/usage"); out["store"].(map[string]any)["app_account_token"] != nil {
		t.Fatalf("a viewer gets a token: %v", out["store"])
	}
	// A trial reads as one that hasn't started, whatever its dates.
	for _, meta := range []map[string]any{
		{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-10-25T00:00:00Z"},
		{tenant.MetadataKeyPlan: "trial"},
	} {
		r, _ := packsRig(t, meta)
		trial, ok := r.get("/v1/me/usage")["trial"].(map[string]any)
		if !ok || trial["ends_at"] != nil || num(trial["days_left"]) != 0 || num(trial["tasks_left"]) != 0 || num(trial["actions_left"]) != 0 {
			t.Fatalf("%v: trial %v", meta, trial)
		}
	}
}

// One billing line: Apple with its subscriptions page; kiff.dev with none
// in the read (Manage billing opens the portal when pressed); a contract
// with none; nothing billed with none. Tasks have no limit on any plan.
func TestUsageBillingSource(t *testing.T) {
	for name, c := range map[string]struct {
		meta   map[string]any
		phone  bool
		source string
		manage string
	}{
		"apple":         {map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple"}, true, "apple", AppleManageURL},
		"stripe, web":   {map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeyBillingSource: "stripe", billing.MetaStripeCustomerID: "cus_9"}, false, "stripe", ""},
		"stripe, phone": {map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeyBillingSource: "stripe", billing.MetaStripeCustomerID: "cus_9"}, true, "stripe", ""},
		"contract":      {map[string]any{tenant.MetadataKeyPlan: "company"}, false, "contract", ""},
		"trial, none":   {map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyTrialEndsAt: "2026-10-25T00:00:00Z"}, true, "", ""},
	} {
		t.Run(name, func(t *testing.T) {
			r, _ := packsRig(t, c.meta)
			who := r.admin()
			if c.phone {
				who.DeviceKey = []byte("phone")
			}
			out := r.getAs(who, "/v1/me/usage")
			b := out["billing"].(map[string]any)
			manage, _ := b["manage_url"].(string)
			if b["source"] != c.source || manage != c.manage {
				t.Fatalf("billing: %v", b)
			}
			if left := out["tasks"].(map[string]any)["left"]; left != nil || out["can_add_tasks"] != false {
				t.Fatalf("tasks left %v, can add %v", left, out["can_add_tasks"])
			}
		})
	}
}

// Requests in the read: every open one for the billing admin; a member's
// own for the member.
func TestUsageRequests(t *testing.T) {
	r, ledger := packsRig(t, map[string]any{tenant.MetadataKeyPlan: "team"})
	ctx := context.Background()
	end := r.now.AddDate(0, 0, 9)
	for _, who := range []string{"bob", "carol"} {
		if _, err := ledger.Ask(ctx, packs.Request{TenantID: r.id, AskedBy: who, Pack: "pico", CreatedAt: r.now.Add(-time.Hour), ExpiresAt: end}); err != nil {
			t.Fatal(err)
		}
	}
	if reqs := r.get("/v1/me/usage")["requests"].([]any); len(reqs) != 2 {
		t.Fatalf("the admin's: %v", reqs)
	}
	bob := auth.Identity{Subject: "bob", Tenant: r.id, MemberRole: membership.RoleEditor, Roles: membership.IdentityRoles(membership.RoleEditor)}
	reqs := r.getAs(bob, "/v1/me/usage")["requests"].([]any)
	if len(reqs) != 1 || reqs[0].(map[string]any)["asked_by"] != "bob" || reqs[0].(map[string]any)["status"] != "open" {
		t.Fatalf("bob's: %v", reqs)
	}
}

// startsOff counts the packs seeded off sale in the App Store, which this
// list doesn't show with no sold switches to read (as in packsRig).
func startsOff(c packs.Catalog) int {
	n := 0
	for _, p := range c.Packs {
		if on, ok := offering.Seeded(p.ID, offering.Apple); ok && !on {
			n++
		}
	}
	return n
}

// The store list an app before the offering reads lists a pack in a store
// only while its sold switch is on there, as the offering does: a size
// turned off in the App Store has no Apple product, one off in both stores
// isn't listed, and one turned on is, whatever it was seeded.
func TestUsageStoreListReadsTheSoldSwitches(t *testing.T) {
	off := map[string]bool{
		offering.SwitchName("credits-500", offering.Apple):   true,
		offering.SwitchName("credits-1500", offering.Apple):  true,
		offering.SwitchName("credits-1500", offering.Google): true,
	}
	on := map[string]bool{offering.SwitchName("credits-3000", offering.Google): true}
	sold := func(_ context.Context, name string) bool {
		if on[name] {
			return true
		}
		if off[name] {
			return false
		}
		seeded := false
		for _, p := range []string{"credits-500", "credits-1500", "credits-firstmonth"} {
			for _, ch := range []offering.Channel{offering.Apple, offering.Google} {
				if name == offering.SwitchName(p, ch) {
					seeded, _ = offering.Seeded(p, ch)
				}
			}
		}
		return seeded
	}
	r := newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google"})
	catalog, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	ledger := packs.NewMemory()
	r.mux = http.NewServeMux()
	NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithPacks(ledger, catalog).WithRequests(ledger).WithBought(ledger).
		WithApple(appstore.NewMemoryAccounts()).WithGoogle().WithSold(sold).
		WithClock(func() time.Time { return r.now }).Register(r.mux)
	list := storePacks(t, r.get("/v1/me/usage"))
	if p := list["credits-500"]; p == nil || p["apple_product"] != "" && p["apple_product"] != nil || p["google_product"] != "bot.tafs.credits.500" {
		t.Fatalf("500, off in the App Store: %v", p)
	}
	if _, listed := list["credits-1500"]; listed {
		t.Fatalf("1,500, off in both stores: %v", list)
	}
	if _, listed := list["credits-5000"]; listed {
		t.Fatalf("5,000, retired: %v", list)
	}
	if p := list["credits-3000"]; p == nil || p["google_product"] != "bot.tafs.credits.3000" || p["apple_product"] != "" && p["apple_product"] != nil {
		t.Fatalf("3,000, on in Google Play only: %v", p)
	}
	if len(list) != 3 {
		t.Fatalf("listed: %v", list)
	}
}

// App Review's account finds the packs waiting for Apple's review in the App
// Store list, their Apple cells off, and nothing else beside what's on sale:
// no retired 5,000, no Google product a switch keeps off, no other account.
// Once an Apple cell is on, the pack is listed to everyone, as before.
func TestUsageStoreListShowsThePacksInAppleReviewToAppReviewOnly(t *testing.T) {
	catalog, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	// Three packs waiting for Apple's review, as 1,000, 3,000 and 12,000 did
	// before tafs 1.1 (none waits now: TestNoPackWaitsForApple).
	inReview := []string{"credits-1000", "credits-3000", "credits-12000"}
	waiting := map[string]bool{}
	for _, id := range inReview {
		waiting[id] = true
	}
	other := tenant.NewID()
	rig := func(sold func(context.Context, string) bool) *usageRig {
		r := newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyBillingSource: "apple"})
		ledger := packs.NewMemory()
		r.mux = http.NewServeMux()
		h := NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithPacks(ledger, catalog).WithRequests(ledger).WithBought(ledger).
			WithApple(appstore.NewMemoryAccounts()).WithGoogle().
			WithAppleReviewAccounts(" ", other+" ", r.id, "").
			WithClock(func() time.Time { return r.now })
		h.inAppleReview = waiting
		if sold != nil {
			h.WithSold(sold)
		}
		h.Register(r.mux)
		return r
	}

	r := rig(nil)
	list := storePacks(t, r.get("/v1/me/usage"))
	for _, id := range inReview {
		want := "bot.tafs." + strings.Replace(id, "-", ".", 1)
		if p := list[id]; p == nil || p["apple_product"] != want || p["google_product"] != nil {
			t.Fatalf("%s, waiting for Apple's review, on App Review's account: %v", id, p)
		}
	}
	if _, listed := list["credits-5000"]; listed {
		t.Fatalf("5,000, retired, listed to App Review: %v", list)
	}
	if p := list["credits-500"]; p == nil || p["apple_product"] != "bot.tafs.credits.500" {
		t.Fatalf("500, on sale: %v", p)
	}
	apple := 0
	for _, p := range list {
		if p["apple_product"] != nil && p["apple_product"] != "" {
			apple++
		}
	}
	if apple != 5 {
		t.Fatalf("App Review's account lists in the App Store: %v", list)
	}

	// Any other account sees only what's on sale.
	r = rig(nil)
	r.mux = http.NewServeMux()
	h := NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithPacks(packs.NewMemory(), catalog).WithApple(appstore.NewMemoryAccounts()).WithGoogle().
		WithAppleReviewAccounts(other).WithClock(func() time.Time { return r.now })
	h.inAppleReview = waiting
	h.Register(r.mux)
	list = storePacks(t, r.get("/v1/me/usage"))
	for _, id := range append(inReview, "credits-5000") {
		if _, listed := list[id]; listed {
			t.Fatalf("%s listed to an account App Review doesn't use: %v", id, list)
		}
	}

	// With no review accounts named, nothing changes.
	r = newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyBillingSource: "apple"})
	r.mux = http.NewServeMux()
	h = NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithPacks(packs.NewMemory(), catalog).WithApple(appstore.NewMemoryAccounts()).
		WithAppleReviewAccounts(strings.Split("", ",")...).WithClock(func() time.Time { return r.now })
	h.inAppleReview = waiting
	h.Register(r.mux)
	if list = storePacks(t, r.get("/v1/me/usage")); list["credits-1000"] != nil {
		t.Fatalf("no review account named: %v", list)
	}

	// Approved and turned on, a pack is listed to everyone; Google stays its own switch.
	r = rig(func(_ context.Context, name string) bool {
		if name == offering.SwitchName("credits-1000", offering.Apple) {
			return true
		}
		for _, p := range []string{"credits-500", "credits-1500"} {
			for _, ch := range []offering.Channel{offering.Apple, offering.Google} {
				if name == offering.SwitchName(p, ch) {
					return true
				}
			}
		}
		return false
	})
	if p := storePacks(t, r.get("/v1/me/usage"))["credits-1000"]; p == nil || p["apple_product"] != "bot.tafs.credits.1000" || p["google_product"] != nil {
		t.Fatalf("1,000 turned on in the App Store: %v", p)
	}
}

// A pack waits for Apple's review only with an App Store product and cell,
// and never one retired. None waits now: 1,000, 3,000 and 12,000 were
// approved with tafs 1.1 and their Apple cells turned on, so App Review's
// accounts see what everyone sees.
func TestNoPackWaitsForApple(t *testing.T) {
	catalog, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	byID := map[string]packs.Pack{}
	for _, p := range catalog.Packs {
		byID[p.ID] = p
	}
	for id := range offering.InAppleReview {
		if id == "credits-5000" || byID[id].AppleProduct == "" || byID[id].Credits == 0 {
			t.Fatalf("%s: %+v", id, byID[id])
		}
		if _, ok := offering.Seeded(id, offering.Apple); !ok {
			t.Fatalf("%s has no App Store cell", id)
		}
	}
	for _, id := range []string{"credits-1000", "credits-3000", "credits-12000"} {
		if offering.InAppleReview[id] {
			t.Fatalf("%s still waits for Apple's review", id)
		}
	}
	// The real list on an App Review account: nothing beyond what's on sale.
	r := newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: "trial", tenant.MetadataKeyBillingSource: "apple"})
	r.mux = http.NewServeMux()
	NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithPacks(packs.NewMemory(), catalog).WithApple(appstore.NewMemoryAccounts()).
		WithAppleReviewAccounts(r.id).WithClock(func() time.Time { return r.now }).Register(r.mux)
	for _, id := range []string{"credits-1000", "credits-3000", "credits-12000"} {
		if p := storePacks(t, r.get("/v1/me/usage"))[id]; p != nil {
			t.Fatalf("%s listed to App Review with its seeded cell off: %v", id, p)
		}
	}
}
