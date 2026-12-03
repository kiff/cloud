package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
)

var updatePlansContract = flag.Bool("update-plans-contract", false, "rewrite testdata/usage-plans.json")

// plansRig is the usage read with the store, Google Play, and the solo_tiers
// switch read from *on; an app on either store can change a tier.
func plansRig(t *testing.T, meta map[string]any) (*usageRig, *bool) {
	t.Helper()
	return plansRigChanging(t, meta, map[string]bool{"apple": true, "google": true})
}

// plansRigChanging is plansRig with the stores whose app can change a tier
// (the tier_changes_apple and tier_changes_google switches) as given.
func plansRigChanging(t *testing.T, meta map[string]any, changes map[string]bool) (*usageRig, *bool) {
	t.Helper()
	r := newUsageRig(t, meta)
	catalog, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	r.catalog = catalog
	on := new(bool)
	r.mux = http.NewServeMux()
	NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithPacks(packs.NewMemory(), catalog).
		WithApple(appstore.NewMemoryAccounts()).WithGoogle().WithTiers(func(context.Context) bool { return *on }).
		WithTierChanges(func(_ context.Context, store string) bool { return changes[store] }).
		WithClock(func() time.Time { return r.now }).Register(r.mux)
	return r, on
}

func plansOf(t *testing.T, r *usageRig) ([]map[string]any, map[string]any) {
	t.Helper()
	store := r.get("/v1/me/usage")["store"].(map[string]any)
	var rows []map[string]any
	for _, p := range store["plans"].([]any) {
		rows = append(rows, p.(map[string]any))
	}
	words, _ := store["plans_words"].(map[string]any)
	if store["solo_product"] != r.catalog.Solo.AppleProduct || store["google_solo_product"] != r.catalog.Solo.GoogleProduct {
		t.Fatalf("Solo's products for apps from before: %v", store)
	}
	return rows, words
}

// Invariant: while the solo_tiers switch is off, the apps are offered Solo alone, as before; an account already on a tier sees
// its own row, marked current, and nothing it could buy.
// Category: money
// Attack: a picker showing Plus and Max before the owner's yes, or a Plus subscriber's tier vanishing from the app when it's off
func TestThePlansListSoloAloneWhileTheTiersAreOff(t *testing.T) {
	r, _ := plansRig(t, nil)
	rows, words := plansOf(t, r)
	if len(rows) != 1 || rows[0]["id"] != "solo" || num(rows[0]["credits"]) != 500 || rows[0]["current"] != false || rows[0]["change"] != nil {
		t.Fatalf("no plan, off: %v", rows)
	}
	if rows[0]["line"] != "500 credits a month" || words["no_rollover"] == "" || words["billed_elsewhere"] != nil {
		t.Fatalf("words: %v %v", rows[0], words)
	}
	held, _ := plansRig(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google", tenant.MetadataKeySoloTier: "plus"})
	rows, _ = plansOf(t, held)
	if len(rows) != 2 || rows[1]["id"] != "plus" || rows[1]["current"] != true || rows[0]["change"] != "downgrade" {
		t.Fatalf("a plus account, off: %v", rows)
	}
}

// Invariant: with the switch on, the three tiers are listed in order, the current one marked, and every other row says what buying
// it does: an upgrade charged as a full new period now (Play's charge_full_price, never a proration that charges part of a period whose full credits the tier gives), a downgrade at the
// next renewal (deferred). The store that bills the plan is named, for an app on the other store.
// Category: money
// Attack: an app upgrading with a proration (WITH_TIME_PRORATION, or CHARGE_PRORATED_PRICE on day 29 for about a euro, then a
// deferred downgrade) to get a tier's credits for next to nothing, or a picker on the iPhone selling against a Google Play
// subscription
func TestThePlansSayWhatEachChangeDoes(t *testing.T) {
	r, on := plansRig(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google", tenant.MetadataKeySoloTier: "plus",
		tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z"})
	*on = true
	rows, words := plansOf(t, r)
	if len(rows) != 3 || rows[0]["id"] != "solo" || rows[1]["id"] != "plus" || rows[2]["id"] != "max" {
		t.Fatalf("rows: %v", rows)
	}
	for i, want := range []struct {
		credits                      int
		current                      bool
		change, replacement, product string
	}{
		{500, false, "downgrade", "deferred", "bot.tafs.solo.monthly"},
		{3000, true, "", "", "bot.tafs.soloplus.monthly"},
		{12000, false, "upgrade", "charge_full_price", "bot.tafs.solomax.monthly"},
	} {
		row := rows[i]
		change, _ := row["change"].(string)
		repl, _ := row["google_replacement"].(string)
		if num(row["credits"]) != want.credits || row["current"] != want.current || change != want.change || repl != want.replacement ||
			row["google_product"] != want.product || row["apple_product"] != want.product {
			t.Fatalf("row %d: %v", i, row)
		}
		if (change == "") != (row["change_note"] == nil) {
			t.Fatalf("row %d's note: %v", i, row)
		}
	}
	if note := rows[0]["change_note"].(string); !bytes.Contains([]byte(note), []byte("10 November 2026")) || !bytes.Contains([]byte(note), []byte("Solo")) {
		t.Fatalf("the downgrade's note: %q", note)
	}
	if words["billed_elsewhere"] == nil || !bytes.Contains([]byte(words["billed_elsewhere"].(string)), []byte("Google Play")) {
		t.Fatalf("billed elsewhere: %v", words)
	}
	// No plan: a first purchase, so no row is a change.
	fresh, fon := plansRig(t, nil)
	*fon = true
	rows, _ = plansOf(t, fresh)
	for _, row := range rows {
		if row["current"] != false || row["change"] != nil || row["google_replacement"] != nil {
			t.Fatalf("no plan: %v", row)
		}
	}
}

// TestUsagePlansContract pins store.plans and store.plans_words as the apps
// decode them (a Solo account billed by Google Play, the switch on).
//
//	Regenerate intentionally with: go test ./internal/handlers/ \
//	  -run TestUsagePlansContract -update-plans-contract
func TestUsagePlansContract(t *testing.T) {
	r, on := plansRig(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google",
		tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z"})
	*on = true
	store := r.get("/v1/me/usage")["store"].(map[string]any)
	var buf bytes.Buffer
	enc := json.NewEncoder(&buf)
	enc.SetEscapeHTML(false)
	enc.SetIndent("", "  ")
	if err := enc.Encode(map[string]any{
		"about": "GET /v1/me/usage, store.plans and store.plans_words: a Solo account billed by Google Play, the solo_tiers switch on. Solo's products (solo_product, google_solo_product) stay beside them for apps from before.",
		"answer": map[string]any{"solo_product": store["solo_product"], "google_solo_product": store["google_solo_product"],
			"plans": store["plans"], "plans_words": store["plans_words"]},
	}); err != nil {
		t.Fatal(err)
	}
	path := filepath.Join("testdata", "usage-plans.json")
	if *updatePlansContract {
		if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (write it with -update-plans-contract)", err)
	}
	if !bytes.Equal(want, buf.Bytes()) {
		t.Fatalf("store.plans changed: the apps read %s. If the change is meant, write it again with -update-plans-contract and copy it to kiff/tafs's contracts/.\ngot:\n%s", path, buf.String())
	}
}

// Invariant: can_buy.tiers is offered only while the switch is on, to someone who manages billing, on an account that is on Solo or
// has no plan, billed by nothing but a store.
// Category: money
// Attack: a Company account billed by Stripe offered a store tier, a second billing source on one account
func TestCanBuyTiers(t *testing.T) {
	catalog, err := packs.LoadCatalog()
	if err != nil {
		t.Fatal(err)
	}
	h := (&CreditsHandler{}).WithCatalog(catalog)
	admin := newUsageRig(t, nil).admin()
	for name, c := range map[string]struct {
		meta  map[string]any
		kind  string
		tiers bool
		want  bool
	}{
		"no plan, on":           {nil, "none", true, true},
		"no plan, off":          {nil, "none", false, false},
		"solo on google, on":    {map[string]any{tenant.MetadataKeyBillingSource: "google"}, "solo", true, true},
		"solo on apple, on":     {map[string]any{tenant.MetadataKeyBillingSource: "apple"}, "solo", true, true},
		"company on stripe":     {map[string]any{tenant.MetadataKeyBillingSource: "stripe"}, "company", true, false},
		"solo billed by stripe": {map[string]any{tenant.MetadataKeyBillingSource: "stripe"}, "solo", true, false},
	} {
		v := h.view(admin, tenant.Tenant{Metadata: c.meta}, meterBalance(c.kind), time.Time{}, time.Time{}, false, c.tiers, func(string) bool { return true })
		if v.CanBuy.Tiers != c.want {
			t.Errorf("%s: tiers %v", name, v.CanBuy.Tiers)
		}
	}
}

// meterBalance is a balance of kind ("none", "solo", "company").
func meterBalance(kind string) meter.Balance { return meter.Balance{Kind: meter.BalanceKind(kind)} }

// The downgrade's date is the renewal as the account's zone reads it: a period that ends at 23:30 UTC renews the next day in
// Tokyo, and the note says that day.
func TestTheDowngradeDateIsInTheAccountsZone(t *testing.T) {
	r, on := plansRig(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google", tenant.MetadataKeySoloTier: "max",
		tenant.MetadataKeyTimeZone: "Asia/Tokyo", tenant.MetadataKeyPeriodStart: "2026-10-10T23:30:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T23:30:00Z"})
	*on = true
	rows, _ := plansOf(t, r)
	if note, _ := rows[0]["change_note"].(string); !bytes.Contains([]byte(note), []byte("11 November 2026")) {
		t.Fatalf("the downgrade's date in Tokyo: %q", note)
	}
}

// Invariant: until an app on the store that bills the plan can change a tier, KIFF never tells the owner to change it in the
// tafs app there, nor says what a change would do: the plan is managed or cancelled in the store's own subscriptions. Each
// store's switch starts off, and a store whose app can tells the owner to change it there, with each row's change and note.
// While it is off, no row carries a change, a note or a Play replacement mode, so no app offers one.
// Category: money
// Attack: a Play subscriber told "change it in the tafs app on Android" by a build that can't, and "Your new monthly credits
// start now" beside Play's own page, which can only cancel; or the App Store's line on a Mac, before the iPhone app can
func TestABilledPlanIsChangedInTheAppOnlyOnceAnAppThereCan(t *testing.T) {
	google := map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google", tenant.MetadataKeySoloTier: "plus",
		tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z"}
	apple := map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "apple", tenant.MetadataKeySoloTier: "plus",
		tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z"}
	for _, c := range []struct {
		name    string
		meta    map[string]any
		changes map[string]bool
		want    string
		notes   bool
	}{
		{"play, no app can", google, nil, "Your plan is billed by Google Play. Manage or cancel it in your Google Play subscriptions.", false},
		{"play, only the iPhone can", google, map[string]bool{"apple": true}, "Your plan is billed by Google Play. Manage or cancel it in your Google Play subscriptions.", false},
		{"play, Android can", google, map[string]bool{"google": true}, "Your plan is billed by Google Play. Change it in the tafs app on Android.", true},
		{"app store, no app can", apple, nil, "Your plan is billed by the App Store. Manage or cancel it in your Apple subscriptions.", false},
		{"app store, the iPhone can", apple, map[string]bool{"apple": true}, "Your plan is billed by the App Store. Change it in the tafs app on your iPhone or iPad.", true},
	} {
		r, on := plansRigChanging(t, c.meta, c.changes)
		*on = true
		rows, words := plansOf(t, r)
		if words["billed_elsewhere"] != c.want {
			t.Fatalf("%s: billed_elsewhere %q", c.name, words["billed_elsewhere"])
		}
		if len(rows) < 2 {
			t.Fatalf("%s: rows %v", c.name, rows)
		}
		for i, row := range rows {
			// A change is offered, said and given its Play mode only where the switch is on: all three, or none.
			want := c.notes && row["current"] == false
			for _, k := range []string{"change", "change_note", "google_replacement"} {
				if has := row[k] != nil; has != want {
					t.Fatalf("%s: row %d's %s: %v", c.name, i, k, row)
				}
			}
		}
	}
	// With no plan, nothing is billed: no line, and nothing to change.
	fresh, on := plansRigChanging(t, nil, nil)
	*on = true
	if _, words := plansOf(t, fresh); words["billed_elsewhere"] != nil {
		t.Fatalf("no plan: %v", words)
	}
}
