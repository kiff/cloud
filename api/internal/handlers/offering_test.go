package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/offering"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/switches"
	"github.com/kiff/cloud/api/internal/tenant"
)

var updateOfferingContract = flag.Bool("update-offering-contract", false, "rewrite testdata/offering-*.json")

// pinnedAmounts are the web prices as a deployment pins them at boot, VAT
// included.
var pinnedAmounts = billing.Amounts{
	"solo": {Minor: 1249, Currency: "EUR"}, "solo_plus": {Minor: 4900, Currency: "EUR"}, "solo_max": {Minor: 14900, Currency: "EUR"},
	"credits-500": {Minor: 1149, Currency: "EUR"}, "credits-1500": {Minor: 2999, Currency: "EUR"}, "credits-5000": {Minor: 8499, Currency: "EUR"},
}

// boughtSet is what an account bought, as packs.BoughtRead reads it.
type boughtSet map[string]bool

func (b boughtSet) BoughtPacks(context.Context, string) (map[string]bool, error) { return b, nil }

// The accounts the offering is read for.
var (
	noPlan     = map[string]any(nil)
	soloStripe = map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe", billing.MetaBillingStatus: billing.StatusActive,
		tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z"}
	soloGoogle = map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google",
		tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z"}
)

// offeringRig is GET /v1/offering on the production pack table, for one
// account, with the switches in store (an empty table: as seeded), the
// solo_tiers switch on, and both stores' apps able to change a tier.
type offeringRig struct {
	t   *testing.T
	mux *http.ServeMux
	id  string
}

func newOfferingRig(t *testing.T, meta map[string]any, store switches.Store, amounts billing.Amounts, bought packs.BoughtRead) *offeringRig {
	t.Helper()
	tenants := tenant.NewMemoryStore()
	r := &offeringRig{t: t, mux: http.NewServeMux(), id: tenant.NewID()}
	if err := tenants.Create(context.Background(), tenant.Tenant{ID: r.id, Slug: "acme", Status: tenant.StatusActive, Metadata: meta}); err != nil {
		t.Fatal(err)
	}
	if store == nil {
		store = &switches.MemoryStore{}
	}
	if bought == nil {
		bought = boughtSet{}
	}
	sw := &switches.Reader{Store: store}
	NewOfferingHandler(tenants, seededCatalog(t), slog.Default()).WithSwitches(sw.On).
		WithTiers(func(context.Context) bool { return true }).
		// The stores' apps can change a tier; kiff.dev can't, as tier_changes_web starts off (TestOfferingChangesATierOnTheWeb).
		WithTierChanges(func(_ context.Context, where string) bool { return where != "web" }).
		WithWebPrices(amounts).WithBought(bought).
		WithClock(func() time.Time { return time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC) }).Register(r.mux)
	return r
}

// raw is the answer to path as id reads it, as sent.
func (r *offeringRig) raw(id auth.Identity, path string, header map[string]string) []byte {
	r.t.Helper()
	if id.Tenant == "" {
		id = auth.Identity{Subject: "alice", Tenant: r.id, MemberRole: membership.RoleAdmin, Roles: membership.IdentityRoles(membership.RoleAdmin)}
	}
	rr := serve(r.mux, id, http.MethodGet, path, "", header)
	if rr.Code != http.StatusOK {
		r.t.Fatalf("GET %s: %d %s", path, rr.Code, rr.Body.String())
	}
	return rr.Body.Bytes()
}

// get is the answer to path for the account's admin, decoded.
func (r *offeringRig) get(path string, header map[string]string) offeringView {
	r.t.Helper()
	var v offeringView
	if err := json.Unmarshal(r.raw(auth.Identity{}, path, header), &v); err != nil {
		r.t.Fatal(err)
	}
	return v
}

// offSwitches is a switches table with each of names off.
// offSwitches is a switch store with each of names turned off, or, written
// "on:<name>", turned on, as an operator would.
func offSwitches(t *testing.T, names ...string) *switches.MemoryStore {
	t.Helper()
	s := &switches.MemoryStore{}
	for _, n := range names {
		name, on := strings.CutPrefix(n, "on:")
		if err := s.Set(context.Background(), switches.Switch{Name: name, On: on, Reason: "test", ChangedBy: "test", ChangedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// firstMonthGoogle is the First month pack's one cell. It starts off since 4
// December; the google contract turns it on, as an operator could, so the
// file still shows a pack sold once (once) as the apps decode it.
const firstMonthGoogle = "sold.credits-firstmonth.google"

// offeringContracts are the answers the apps' plan screens decode, each
// written from the handler's own answer: the files kiff/tafs's contracts
// (kiff-offering-*.json) copy byte for byte.
var offeringContracts = []struct {
	name, about, path string
	meta              map[string]any
	// off are switches turned off for the case; "on:<name>" turns one on.
	off []string
}{
	{"apple", "GET /v1/offering?channel=apple (KIFF; by hand, as data, until KIFF writes it from its own test, then copied here byte for byte): what the App Store sells this account, with no plan, in English. Items are in display order, plans first; with no plan there are no packs, since a pack is sold only while a Solo plan runs; only those on sale in this channel and country are listed. No price anywhere: the store's own local price string fills the button and the per-1,000 figure. bar_pct is the plan's credits as a share of the largest plan listed (at least 2). A field that doesn't apply is absent, never null: badge and badge_key on a plan with none, once on a pack sold any number of times, change on a first purchase. featured is true on the one plan a plan screen opens on (outlined on the iPad and the desktop): Solo Plus while it's listed here, and no plan when it isn't, so the screen opens on the first plan listed. billed_by is who bills the account's plan (stripe, apple, google or contract), absent with no plan. A plan the account isn't on carries change and change_note in a store channel that bills the plan: on the App Store and Google Play a Choose buys the other product in the same subscription group from inside the app, so the button stays Choose; google_replacement goes with change in the google channel (the replacement mode the app passes to Play). In a channel that doesn't bill the account's plan, no plan carries change, and words.billed_elsewhere is drawn in place of the plans' buttons; packs stay on sale. manage_url is the store's subscriptions page when this channel's store bills the plan, absent otherwise (on the web, the apps open POST /v1/me/billing-portal as today). Every file shows the shape as if each item were on sale in its channel; KIFF's sold switches decide what's listed, except the account's current Solo plan: it's always listed, current, with no buy or change, even when its switch is off, and on the web even when its price wasn't pinned (then with no price); it has no product where that channel's catalog has none for its tier. buy is true on an item this account can buy in this channel now, and absent on one it can't (the current plan; any plan in a channel that doesn't bill the account's plan; another plan while kiff.dev bills one, since the billing portal doesn't switch plans): a card without buy draws no Buy. words carries only lines that depend on the account or the channel; the view's fixed labels (a month, VAT included; per 1,000; What you get; Current plan; the Buy template; Compare plans) are the apps' own words. country is the buyer's country the words were decided for (ISO 3166-1 alpha-2, as the app sent it from its store's storefront or billing country, for display only), absent when none was sent. words.per_month follows each plan's price: \"a month, VAT included\" where that channel's price includes VAT in that country (the web always; the App Store and Google Play everywhere but where tax is added at checkout, as in the United States and Canada), and \"a month\" where it doesn't or the country isn't known, so it never says a tax is included on a guess. who_key and badge_key are the keys of those lines in KIFF's catalog (plans.who_*, plans.badge_*): ids for tests, since who and badge come in the reader's language.",
		"/v1/offering?channel=apple&country=FR", noPlan, nil},
	{"web", "GET /v1/offering?channel=web (KIFF; by hand, as data, until KIFF writes it from its own test): what kiff.dev sells an account on Solo, billed by kiff.dev, in English, for the desktop apps' Buy on kiff.dev. The web channel alone carries price: Stripe's price as KIFF pinned it at its boot (VAT included for Solo's plans and the packs), its text in the reader's language, and the price per 1,000 credits (text drops zero cents, as €49; per_thousand always has two decimals, rounded half up); a store channel never does, since the store's own price string is the one a buyer is charged. The current plan is marked current. The billing portal doesn't switch plans, so while kiff.dev bills a plan no other plan carries buy or change, and words.cancel_first is drawn in place of their buttons. product is the Stripe price's lookup key: the apps never send it, they POST /v1/me/billing/checkout {plan} or {pack} with the item's id. With nothing on sale here, items holds only the current plan (or is [] with no plan) and words.none says so. featured is true on the one plan a plan screen opens on (outlined on the iPad and the desktop): Solo Plus while it's listed here, and no plan when it isn't, so the screen opens on the first plan listed. billed_by is who bills the account's plan (stripe, apple, google or contract), absent with no plan. A plan the account isn't on carries change and change_note in a store channel that bills the plan: on the App Store and Google Play a Choose buys the other product in the same subscription group from inside the app, so the button stays Choose; google_replacement goes with change in the google channel (the replacement mode the app passes to Play). In a channel that doesn't bill the account's plan, no plan carries change, and words.billed_elsewhere is drawn in place of the plans' buttons; packs stay on sale. manage_url is the store's subscriptions page when this channel's store bills the plan, absent otherwise (on the web, the apps open POST /v1/me/billing-portal as today). Every file shows the shape as if each item were on sale in its channel; KIFF's sold switches decide what's listed, except the account's current Solo plan: it's always listed, current, with no buy or change, even when its switch is off, and on the web even when its price wasn't pinned (then with no price); it has no product where that channel's catalog has none for its tier. buy is true on an item this account can buy in this channel now, and absent on one it can't (the current plan; any plan in a channel that doesn't bill the account's plan; another plan while kiff.dev bills one, since the billing portal doesn't switch plans): a card without buy draws no Buy. words carries only lines that depend on the account or the channel; the view's fixed labels (a month, VAT included; per 1,000; What you get; Current plan; the Buy template; Compare plans) are the apps' own words. country is the buyer's country the words were decided for (ISO 3166-1 alpha-2, as the app sent it from its store's storefront or billing country, for display only), absent when none was sent. words.per_month follows each plan's price: \"a month, VAT included\" where that channel's price includes VAT in that country (the web always; the App Store and Google Play everywhere but where tax is added at checkout, as in the United States and Canada), and \"a month\" where it doesn't or the country isn't known, so it never says a tax is included on a guess. who_key and badge_key are the keys of those lines in KIFF's catalog (plans.who_*, plans.badge_*): ids for tests, since who and badge come in the reader's language.",
		"/v1/offering?channel=web&country=FR", soloStripe, nil},
	{"web-no-plan", "GET /v1/offering?channel=web (KIFF; by hand, as data): what kiff.dev sells an account with no plan, in English. Its three plans can be bought; no pack is listed, since a pack is sold only while a Solo plan runs. price is as in kiff-offering-web.json. featured is true on the one plan a plan screen opens on (outlined on the iPad and the desktop): Solo Plus while it's listed here, and no plan when it isn't, so the screen opens on the first plan listed. billed_by is who bills the account's plan (stripe, apple, google or contract), absent with no plan. A plan the account isn't on carries change and change_note in a store channel that bills the plan: on the App Store and Google Play a Choose buys the other product in the same subscription group from inside the app, so the button stays Choose; google_replacement goes with change in the google channel (the replacement mode the app passes to Play). In a channel that doesn't bill the account's plan, no plan carries change, and words.billed_elsewhere is drawn in place of the plans' buttons; packs stay on sale. manage_url is the store's subscriptions page when this channel's store bills the plan, absent otherwise (on the web, the apps open POST /v1/me/billing-portal as today). Every file shows the shape as if each item were on sale in its channel; KIFF's sold switches decide what's listed, except the account's current Solo plan: it's always listed, current, with no buy or change, even when its switch is off, and on the web even when its price wasn't pinned (then with no price); it has no product where that channel's catalog has none for its tier. buy is true on an item this account can buy in this channel now, and absent on one it can't (the current plan; any plan in a channel that doesn't bill the account's plan; another plan while kiff.dev bills one, since the billing portal doesn't switch plans): a card without buy draws no Buy. words carries only lines that depend on the account or the channel; the view's fixed labels (a month, VAT included; per 1,000; What you get; Current plan; the Buy template; Compare plans) are the apps' own words. country is the buyer's country the words were decided for (ISO 3166-1 alpha-2, as the app sent it from its store's storefront or billing country, for display only), absent when none was sent. words.per_month follows each plan's price: \"a month, VAT included\" where that channel's price includes VAT in that country (the web always; the App Store and Google Play everywhere but where tax is added at checkout, as in the United States and Canada), and \"a month\" where it doesn't or the country isn't known, so it never says a tax is included on a guess. who_key and badge_key are the keys of those lines in KIFF's catalog (plans.who_*, plans.badge_*): ids for tests, since who and badge come in the reader's language.",
		"/v1/offering?channel=web&country=FR", noPlan, nil},
	{"google", "GET /v1/offering?channel=google (KIFF; by hand, as data, until KIFF writes it from its own test): what Google Play sells an account on Solo billed by Google Play, that hasn't bought the First month pack, in English, for a buyer in the United States, where Play adds tax at checkout (so words.per_month is \"a month\"). No price anywhere: Play's own local price string fills the button and the per-1,000 figure. once is true on a pack an account buys only once; once it's bought, it isn't listed. featured is true on the one plan a plan screen opens on (outlined on the iPad and the desktop): Solo Plus while it's listed here, and no plan when it isn't, so the screen opens on the first plan listed. billed_by is who bills the account's plan (stripe, apple, google or contract), absent with no plan. A plan the account isn't on carries change and change_note in a store channel that bills the plan: on the App Store and Google Play a Choose buys the other product in the same subscription group from inside the app, so the button stays Choose; google_replacement goes with change in the google channel (the replacement mode the app passes to Play). In a channel that doesn't bill the account's plan, no plan carries change, and words.billed_elsewhere is drawn in place of the plans' buttons; packs stay on sale. manage_url is the store's subscriptions page when this channel's store bills the plan, absent otherwise (on the web, the apps open POST /v1/me/billing-portal as today). Every file shows the shape as if each item were on sale in its channel; KIFF's sold switches decide what's listed, except the account's current Solo plan: it's always listed, current, with no buy or change, even when its switch is off, and on the web even when its price wasn't pinned (then with no price); it has no product where that channel's catalog has none for its tier. buy is true on an item this account can buy in this channel now, and absent on one it can't (the current plan; any plan in a channel that doesn't bill the account's plan; another plan while kiff.dev bills one, since the billing portal doesn't switch plans): a card without buy draws no Buy. words carries only lines that depend on the account or the channel; the view's fixed labels (a month, VAT included; per 1,000; What you get; Current plan; the Buy template; Compare plans) are the apps' own words. country is the buyer's country the words were decided for (ISO 3166-1 alpha-2, as the app sent it from its store's storefront or billing country, for display only), absent when none was sent. words.per_month follows each plan's price: \"a month, VAT included\" where that channel's price includes VAT in that country (the web always; the App Store and Google Play everywhere but where tax is added at checkout, as in the United States and Canada), and \"a month\" where it doesn't or the country isn't known, so it never says a tax is included on a guess. who_key and badge_key are the keys of those lines in KIFF's catalog (plans.who_*, plans.badge_*): ids for tests, since who and badge come in the reader's language.",
		"/v1/offering?channel=google&country=US", soloGoogle, []string{"on:" + firstMonthGoogle}},
	{"apple-billed-elsewhere", "GET /v1/offering?channel=apple (KIFF; by hand, as data): what the App Store shows an account whose Solo plan Google Play bills, in English. The plans are listed, the current one marked, but none carries change: the plan is changed where it's billed, and words.billed_elsewhere says where, in place of the plans' buttons. Packs stay on sale here. featured is true on the one plan a plan screen opens on (outlined on the iPad and the desktop): Solo Plus while it's listed here, and no plan when it isn't, so the screen opens on the first plan listed. billed_by is who bills the account's plan (stripe, apple, google or contract), absent with no plan. A plan the account isn't on carries change and change_note in a store channel that bills the plan: on the App Store and Google Play a Choose buys the other product in the same subscription group from inside the app, so the button stays Choose; google_replacement goes with change in the google channel (the replacement mode the app passes to Play). In a channel that doesn't bill the account's plan, no plan carries change, and words.billed_elsewhere is drawn in place of the plans' buttons; packs stay on sale. manage_url is the store's subscriptions page when this channel's store bills the plan, absent otherwise (on the web, the apps open POST /v1/me/billing-portal as today). Every file shows the shape as if each item were on sale in its channel; KIFF's sold switches decide what's listed, except the account's current Solo plan: it's always listed, current, with no buy or change, even when its switch is off, and on the web even when its price wasn't pinned (then with no price); it has no product where that channel's catalog has none for its tier. buy is true on an item this account can buy in this channel now, and absent on one it can't (the current plan; any plan in a channel that doesn't bill the account's plan; another plan while kiff.dev bills one, since the billing portal doesn't switch plans): a card without buy draws no Buy. words carries only lines that depend on the account or the channel; the view's fixed labels (a month, VAT included; per 1,000; What you get; Current plan; the Buy template; Compare plans) are the apps' own words. country is the buyer's country the words were decided for (ISO 3166-1 alpha-2, as the app sent it from its store's storefront or billing country, for display only), absent when none was sent. words.per_month follows each plan's price: \"a month, VAT included\" where that channel's price includes VAT in that country (the web always; the App Store and Google Play everywhere but where tax is added at checkout, as in the United States and Canada), and \"a month\" where it doesn't or the country isn't known, so it never says a tax is included on a guess. who_key and badge_key are the keys of those lines in KIFF's catalog (plans.who_*, plans.badge_*): ids for tests, since who and badge come in the reader's language.",
		"/v1/offering?channel=apple&country=FR", soloGoogle, nil},
	{"web-billed-elsewhere", "GET /v1/offering?channel=web (KIFF; by hand, as data): what kiff.dev shows an account whose Solo plan Google Play bills, in English. The plans are listed, the current one marked, but none carries buy or change: the plan is changed where it's billed, and words.billed_elsewhere says where, in place of the plans' buttons. Packs stay on sale here. price is as in kiff-offering-web.json. featured is true on the one plan a plan screen opens on (outlined on the iPad and the desktop): Solo Plus while it's listed here, and no plan when it isn't, so the screen opens on the first plan listed. billed_by is who bills the account's plan (stripe, apple, google or contract), absent with no plan. A plan the account isn't on carries change and change_note in a store channel that bills the plan: on the App Store and Google Play a Choose buys the other product in the same subscription group from inside the app, so the button stays Choose; google_replacement goes with change in the google channel (the replacement mode the app passes to Play). In a channel that doesn't bill the account's plan, no plan carries change, and words.billed_elsewhere is drawn in place of the plans' buttons; packs stay on sale. manage_url is the store's subscriptions page when this channel's store bills the plan, absent otherwise (on the web, the apps open POST /v1/me/billing-portal as today). Every file shows the shape as if each item were on sale in its channel; KIFF's sold switches decide what's listed, except the account's current Solo plan: it's always listed, current, with no buy or change, even when its switch is off, and on the web even when its price wasn't pinned (then with no price); it has no product where that channel's catalog has none for its tier. buy is true on an item this account can buy in this channel now, and absent on one it can't (the current plan; any plan in a channel that doesn't bill the account's plan; another plan while kiff.dev bills one, since the billing portal doesn't switch plans): a card without buy draws no Buy. words carries only lines that depend on the account or the channel; the view's fixed labels (a month, VAT included; per 1,000; What you get; Current plan; the Buy template; Compare plans) are the apps' own words. country is the buyer's country the words were decided for (ISO 3166-1 alpha-2, as the app sent it from its store's storefront or billing country, for display only), absent when none was sent. words.per_month follows each plan's price: \"a month, VAT included\" where that channel's price includes VAT in that country (the web always; the App Store and Google Play everywhere but where tax is added at checkout, as in the United States and Canada), and \"a month\" where it doesn't or the country isn't known, so it never says a tax is included on a guess. who_key and badge_key are the keys of those lines in KIFF's catalog (plans.who_*, plans.badge_*): ids for tests, since who and badge come in the reader's language.",
		"/v1/offering?channel=web&country=FR", soloGoogle, nil},
	{"none", "GET /v1/offering?channel=google (KIFF; by hand, as data): nothing on sale in this channel for an account with no Solo plan. items is [] and words.none is the line drawn instead of any Buy. An account on Solo is never shown an empty list: its current plan is always listed (current, with no buy or change, as in the other offering files) and words.none is drawn beside it when nothing else is. buy, featured and billed_by are as in the other offering files. country is the buyer's country the words were decided for (ISO 3166-1 alpha-2, as the app sent it from its store's storefront or billing country, for display only), absent when none was sent. words.per_month follows each plan's price: \"a month, VAT included\" where that channel's price includes VAT in that country (the web always; the App Store and Google Play everywhere but where tax is added at checkout, as in the United States and Canada), and \"a month\" where it doesn't or the country isn't known, so it never says a tax is included on a guess. who_key and badge_key are the keys of those lines in KIFF's catalog (plans.who_*, plans.badge_*): ids for tests, since who and badge come in the reader's language.",
		"/v1/offering?channel=google", noPlan, []string{"sold.solo.google", "sold.solo_plus.google", "sold.solo_max.google",
			"sold.credits-500.google", "sold.credits-1500.google", "sold.credits-5000.google", "sold.credits-firstmonth.google"}},
}

// TestOfferingContract pins GET /v1/offering as the apps decode it, one file
// a case.
//
//	Regenerate intentionally with: go test ./internal/handlers/ \
//	  -run TestOfferingContract -update-offering-contract
func TestOfferingContract(t *testing.T) {
	for _, c := range offeringContracts {
		r := newOfferingRig(t, c.meta, offSwitches(t, c.off...), pinnedAmounts, nil)
		var buf bytes.Buffer
		enc := json.NewEncoder(&buf)
		enc.SetEscapeHTML(false)
		enc.SetIndent("", "  ")
		if err := enc.Encode(struct {
			About  string          `json:"about"`
			Answer json.RawMessage `json:"answer"`
		}{c.about, r.raw(auth.Identity{}, c.path, nil)}); err != nil {
			t.Fatal(err)
		}
		path := filepath.Join("testdata", "offering-"+c.name+".json")
		if *updateOfferingContract {
			if err := os.WriteFile(path, buf.Bytes(), 0o644); err != nil {
				t.Fatal(err)
			}
			continue
		}
		want, err := os.ReadFile(path)
		if err != nil {
			t.Fatalf("%v (write it with -update-offering-contract)", err)
		}
		if !bytes.Equal(want, buf.Bytes()) {
			t.Fatalf("GET /v1/offering changed: the apps read %s. If the change is meant, write it again with -update-offering-contract and copy it to kiff/tafs's contracts/.\ngot:\n%s", path, buf.String())
		}
	}
}

// ids are the items' ids, in order.
func (v offeringView) ids() []string {
	out := []string{}
	for _, it := range v.Items {
		out = append(out, it.ID)
	}
	return out
}

// Invariant: ?country= is for display only: whatever country an app sends, or none, the same items are listed, with the same
// buy and the same prices; only words.per_month follows it.
// Category: money
// Attack: an app or a script sending another storefront's country to be listed, or charged, what its own isn't
func TestOfferingCountryIsForDisplayOnly(t *testing.T) {
	for _, ch := range []string{"web", "apple", "google"} {
		r := newOfferingRig(t, soloGoogle, nil, pinnedAmounts, nil)
		base := r.get("/v1/offering?channel="+ch, nil)
		for _, country := range []string{"FR", "us", "KR", "JP"} {
			v := r.get("/v1/offering?channel="+ch+"&country="+country, nil)
			if v.Country != strings.ToUpper(country) || strings.Join(v.ids(), ",") != strings.Join(base.ids(), ",") {
				t.Fatalf("%s %s: %v %v", ch, country, v.Country, v.ids())
			}
			for i := range v.Items {
				a, b := v.Items[i], base.Items[i]
				if a.Buy != b.Buy || (a.Price == nil) != (b.Price == nil) || (a.Price != nil && *a.Price != *b.Price) {
					t.Fatalf("%s %s: %+v, without a country %+v", ch, country, a, b)
				}
			}
		}
		if base.Country != "" {
			t.Fatalf("%s: a country with none sent: %q", ch, base.Country)
		}
	}
	// A store's price is said to include VAT only where it's known to: never on a guess.
	r := newOfferingRig(t, noPlan, nil, pinnedAmounts, nil)
	for path, want := range map[string]string{
		"/v1/offering?channel=apple":            "a month",
		"/v1/offering?channel=apple&country=CA": "a month",
		"/v1/offering?channel=apple&country=DE": "a month, VAT included",
		"/v1/offering?channel=web":              "a month, VAT included",
		"/v1/offering?channel=web&country=US":   "a month, VAT included",
	} {
		if got := r.get(path, nil).Words.PerMonth; got != want {
			t.Errorf("%s: per_month %q, want %q", path, got, want)
		}
	}
	for _, path := range []string{"/v1/offering", "/v1/offering?channel=stripe", "/v1/offering?channel=web&country=FRA", "/v1/offering?channel=web&country=F1"} {
		if rr := serve(r.mux, auth.Identity{Subject: "alice", Tenant: r.id, MemberRole: membership.RoleAdmin}, http.MethodGet, path, "", nil); rr.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", path, rr.Code)
		}
	}
}

// Invariant: buy is said only on what the reader can buy in this channel now: never to a member who can't pay, never on the
// current plan, never on a plan another channel bills; and an item whose switch is off, whose switches can't be read, or whose
// web price wasn't pinned at boot isn't listed at all.
// Category: money
// Attack: a Buy drawn for a checkout that refuses it, or for an item an operator took off sale; a price shown that isn't the
// one charged
func TestOfferingListsOnlyWhatCanBeBought(t *testing.T) {
	// An editor can't pay: everything listed, nothing to buy.
	r := newOfferingRig(t, soloGoogle, nil, pinnedAmounts, nil)
	editor := auth.Identity{Subject: "bob", Tenant: r.id, MemberRole: membership.RoleEditor, Roles: membership.IdentityRoles(membership.RoleEditor)}
	var v offeringView
	if err := json.Unmarshal(r.raw(editor, "/v1/offering?channel=google", nil), &v); err != nil {
		t.Fatal(err)
	}
	for _, it := range v.Items {
		if it.Buy {
			t.Fatalf("an editor may buy %s", it.ID)
		}
	}
	// The three plans and the 500 and 1,500 packs: the First month pack is off on sale since 4 December.
	if got := strings.Join(v.ids(), ","); got != "solo,solo_plus,solo_max,credits-500,credits-1500" {
		t.Fatalf("an editor's list: %v", v.ids())
	}
	// A cell switched off isn't listed; the rest are.
	r = newOfferingRig(t, noPlan, offSwitches(t, "sold.solo_max.web"), pinnedAmounts, nil)
	if got := strings.Join(r.get("/v1/offering?channel=web", nil).ids(), ","); got != "solo,solo_plus" {
		t.Fatalf("solo_max off: %s", got)
	}
	// Switches that can't be read: nothing on sale anywhere. The plan the account is on is still listed, as current.
	for _, ch := range []string{"web", "apple", "google"} {
		r = newOfferingRig(t, soloGoogle, switches.Failing{Err: errors.New("down")}, pinnedAmounts, nil)
		v := r.get("/v1/offering?channel="+ch, nil)
		if len(v.Items) != 1 || v.Items[0].ID != "solo" || v.Items[0].Current == nil || !*v.Items[0].Current || v.Items[0].Buy || v.Words.None == "" {
			t.Fatalf("%s, switches down: %+v", ch, v)
		}
		r = newOfferingRig(t, noPlan, switches.Failing{Err: errors.New("down")}, pinnedAmounts, nil)
		if v := r.get("/v1/offering?channel="+ch, nil); len(v.Items) != 0 || v.Words.None == "" || v.Words.Renews != "" {
			t.Fatalf("%s, switches down, no plan: %+v", ch, v)
		}
	}
	// A web price not pinned at boot: that item isn't listed on the web, and the stores are as before.
	r = newOfferingRig(t, soloGoogle, nil, billing.Amounts{"solo": pinnedAmounts["solo"], "credits-500": pinnedAmounts["credits-500"]}, nil)
	if got := strings.Join(r.get("/v1/offering?channel=web", nil).ids(), ","); got != "solo,credits-500" {
		t.Fatalf("web, two pinned: %s", got)
	}
	if got := len(r.get("/v1/offering?channel=apple", nil).Items); got != 5 {
		t.Fatalf("apple moved: %d", got)
	}
	// The First month pack, once bought, isn't listed again; nor while what was bought can't be read.
	for name, b := range map[string]packs.BoughtRead{"bought": boughtSet{"credits-firstmonth": true}, "unreadable": failingBought{}} {
		r = newOfferingRig(t, soloGoogle, nil, pinnedAmounts, b)
		if got := r.get("/v1/offering?channel=google", nil).ids(); got[len(got)-1] == "credits-firstmonth" {
			t.Fatalf("%s: %v", name, got)
		}
	}
	// No plan: no pack anywhere.
	for _, ch := range []string{"web", "apple", "google"} {
		r = newOfferingRig(t, noPlan, nil, pinnedAmounts, nil)
		for _, it := range r.get("/v1/offering?channel="+ch, nil).Items {
			if it.Kind != "plan" || !it.Buy || it.Current == nil || *it.Current {
				t.Fatalf("%s, no plan: %+v", ch, it)
			}
		}
	}
	// On Google Play, a downgrade waits for the renewal; and Company's plan isn't listed anywhere.
	r = newOfferingRig(t, map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google", tenant.MetadataKeySoloTier: "max",
		tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z"}, nil, pinnedAmounts, nil)
	v = r.get("/v1/offering?channel=google", nil)
	if solo := v.Items[0]; solo.Change != "downgrade" || solo.GoogleReplacement != "deferred" || !strings.Contains(solo.ChangeNote, "10 November 2026") || !solo.Buy {
		t.Fatalf("a downgrade: %+v", solo)
	}
	if max := v.Items[2]; max.Current == nil || !*max.Current || max.Buy || max.Change != "" {
		t.Fatalf("the current plan: %+v", max)
	}
	// A downgrade the store has scheduled for the renewal: its row says so with the store's date, and has no buy, as asking
	// again would ask the store for the same change. The other tier can still be chosen. Once the date is past, the mark
	// isn't read: the renewal's own transaction says the tier.
	maxOnPlay := map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google", tenant.MetadataKeySoloTier: "max",
		tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z",
		tenant.MetadataKeySoloTierNext: map[string]any{"tier": "solo", "at": "2026-11-10T00:00:00Z", "source": "google"}}
	v = newOfferingRig(t, maxOnPlay, nil, pinnedAmounts, nil).get("/v1/offering?channel=google", nil)
	if solo := v.Items[0]; !solo.Scheduled || !strings.Contains(solo.ScheduledLine, "10 November 2026") || solo.Buy || solo.Change != "" ||
		solo.ChangeNote != "" || solo.GoogleReplacement != "" || (solo.Current != nil && *solo.Current) {
		t.Fatalf("the scheduled plan: %+v", solo)
	}
	if plus := v.Items[1]; plus.Scheduled || !plus.Buy || plus.Change != "downgrade" {
		t.Fatalf("the other tier, with a change scheduled: %+v", plus)
	}
	if max := v.Items[2]; max.Scheduled || max.Current == nil || !*max.Current || max.Buy {
		t.Fatalf("the current plan, with a change scheduled: %+v", max)
	}
	raw := string(newOfferingRig(t, maxOnPlay, nil, pinnedAmounts, nil).raw(auth.Identity{}, "/v1/offering?channel=google", nil))
	if !strings.Contains(raw, `"scheduled":true`) || !strings.Contains(raw, `"scheduled_line":"You'll move to Solo at your next renewal, on 10 November 2026.`) {
		t.Fatalf("the scheduled row as the apps read it: %s", raw)
	}
	maxOnPlay[tenant.MetadataKeySoloTierNext] = map[string]any{"tier": "solo", "at": "2026-10-22T11:00:00Z", "source": "google"}
	if solo := newOfferingRig(t, maxOnPlay, nil, pinnedAmounts, nil).get("/v1/offering?channel=google", nil).Items[0]; solo.Scheduled || !solo.Buy {
		t.Fatalf("a scheduled change whose date is past: %+v", solo)
	}
	// A mark a store left, on an account kiff.dev now bills (its store billing reset, then Solo Max bought on the web
	// before the old date): only the store that scheduled a change renews into it, so no row is scheduled.
	maxOnWeb := map[string]any{}
	for k, v := range maxOnPlay {
		maxOnWeb[k] = v
	}
	maxOnWeb[tenant.MetadataKeyBillingSource] = "stripe"
	maxOnWeb[tenant.MetadataKeySoloTierNext] = map[string]any{"tier": "solo", "at": "2026-11-10T00:00:00Z", "source": "google"}
	for _, it := range newOfferingRig(t, maxOnWeb, nil, pinnedAmounts, nil).get("/v1/offering?channel=web", nil).Items {
		if it.Scheduled || it.ScheduledLine != "" {
			t.Fatalf("a store's scheduled change on an account the web bills: %+v", it)
		}
	}
	// A mark left on an account with no Solo plan (it ended, and nothing read the store since): no row is scheduled, as
	// there is no renewal to move it.
	noPlan := map[string]any{tenant.MetadataKeyBillingSource: "google",
		tenant.MetadataKeySoloTierNext: map[string]any{"tier": "plus", "at": "2026-11-10T00:00:00Z", "source": "google"}}
	items := newOfferingRig(t, noPlan, nil, pinnedAmounts, nil).get("/v1/offering?channel=google", nil).Items
	if len(items) < 2 || items[1].ID != offering.SoloPlus || !items[1].Buy {
		t.Fatalf("Plus with no Solo plan: %+v", items)
	}
	for _, it := range items {
		if it.Scheduled || it.ScheduledLine != "" {
			t.Fatalf("a scheduled row with no Solo plan: %+v", it)
		}
	}
	for _, ch := range []string{"web", "apple", "google"} {
		for _, it := range newOfferingRig(t, noPlan, nil, pinnedAmounts, nil).get("/v1/offering?channel="+ch, nil).Items {
			if it.ID == offering.Company {
				t.Fatalf("%s lists Company", ch)
			}
		}
	}
}

// The plan the account is on is always listed, as current and never to buy, even when it isn't on sale in the
// channel now: an app always knows which plan the others would replace (a second store subscription otherwise).
func TestOfferingAlwaysListsTheCurrentPlan(t *testing.T) {
	plus := map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "google", tenant.MetadataKeySoloTier: "plus",
		tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z"}
	current := func(t *testing.T, v offeringView, id string) offeringItemView {
		t.Helper()
		var found []offeringItemView
		for _, it := range v.Items {
			if it.Current != nil && *it.Current {
				found = append(found, it)
			}
		}
		if len(found) != 1 || found[0].ID != id || found[0].Buy || found[0].Change != "" {
			t.Fatalf("current plan: want %s alone, not to buy: %+v", id, v.Items)
		}
		return found[0]
	}
	// Solo Plus, billed by Google Play, switched off there: listed as current; the other plans are the changes from it.
	r := newOfferingRig(t, plus, offSwitches(t, "sold.solo_plus.google"), pinnedAmounts, nil)
	v := r.get("/v1/offering?channel=google", nil)
	if got := strings.Join(v.ids(), ","); !strings.HasPrefix(got, "solo,solo_plus,solo_max,") {
		t.Fatalf("google, plus off: %s", got)
	}
	if it := current(t, v, "solo_plus"); it.Product == "" {
		t.Fatalf("the current plan keeps its product, for the app's replacement: %+v", it)
	}
	if v.Items[0].Change != "downgrade" || v.Items[2].Change != "upgrade" || v.Words.None != "" {
		t.Fatalf("the changes from the current plan: %+v", v)
	}
	// Every plan switched off: only the current one, and the line that nothing is on sale.
	r = newOfferingRig(t, plus, offSwitches(t, "sold.solo.google", "sold.solo_plus.google", "sold.solo_max.google",
		"sold.credits-500.google", "sold.credits-1500.google", "sold.credits-5000.google", "sold.credits-firstmonth.google"), pinnedAmounts, nil)
	v = r.get("/v1/offering?channel=google", nil)
	if len(v.Items) != 1 || v.Words.None == "" {
		t.Fatalf("google, all off: %+v", v)
	}
	current(t, v, "solo_plus")
	// On the web, a current plan whose price wasn't pinned at boot is listed with no price; another plan isn't listed.
	r = newOfferingRig(t, soloStripe, nil, billing.Amounts{"solo_max": pinnedAmounts["solo_max"], "credits-500": pinnedAmounts["credits-500"]}, nil)
	v = r.get("/v1/offering?channel=web", nil)
	if it := current(t, v, "solo"); it.Price != nil {
		t.Fatalf("web, unpinned current plan: %+v", it)
	}
	if got := strings.Join(v.ids(), ","); got != "solo,solo_max,credits-500" {
		t.Fatalf("web, two pinned: %s", got)
	}
	// An account with no plan has no current plan: what's switched off stays off.
	r = newOfferingRig(t, noPlan, offSwitches(t, "sold.solo.apple"), pinnedAmounts, nil)
	if got := strings.Join(r.get("/v1/offering?channel=apple", nil).ids(), ","); got != "solo_plus,solo_max" {
		t.Fatalf("no plan, solo off: %s", got)
	}
}

// The offering's words come in the reader's language: ?lang= first, else Accept-Language; English for one KIFF has none in.
// The keys of who and badge stay the same in every language.
func TestOfferingWordsInTheReadersLanguage(t *testing.T) {
	r := newOfferingRig(t, soloStripe, nil, pinnedAmounts, nil)
	en := r.get("/v1/offering?channel=web&country=FR", nil)
	lv := r.get("/v1/offering?channel=web&country=FR&lang=lv", map[string]string{"Accept-Language": "de"})
	de := r.get("/v1/offering?channel=web&country=FR", map[string]string{"Accept-Language": "de-DE,de;q=0.9"})
	if lv.Items[1].Badge != "Jauns" || lv.Items[1].BadgeKey != en.Items[1].BadgeKey || lv.Items[0].WhoKey != "plans.who_solo" ||
		lv.Words.PerMonth != "mēnesī, ar PVN" || lv.Items[0].Who == en.Items[0].Who {
		t.Fatalf("lv: %+v %+v", lv.Items[1], lv.Words)
	}
	if de.Items[1].Price.Text != "49 €" || de.Items[2].Price.PerThousand != "12,42 €" || de.Words.CancelFirst == en.Words.CancelFirst {
		t.Fatalf("de: %+v %+v", de.Items[1].Price, de.Words)
	}
	if en.Items[4].Price.PerThousand != "€19.99" || en.Items[1].Price.Text != "€49" {
		t.Fatalf("en: %+v %+v", en.Items[4].Price, en.Items[1].Price)
	}
}

// While tier_changes_web is on, a Solo plan Stripe bills changes its tier in place on kiff.dev: the other plans carry
// buy and change, an upgrade now and a downgrade at renewal, and no line says to cancel first. Off, as before. A
// store channel is never the web's: an account kiff.dev bills changes nothing in a store's offering.
func TestOfferingChangesATierOnTheWeb(t *testing.T) {
	plus := map[string]any{tenant.MetadataKeyPlan: "solo", tenant.MetadataKeyBillingSource: "stripe", billing.MetaBillingStatus: billing.StatusActive,
		tenant.MetadataKeySoloTier: "plus", tenant.MetadataKeyPeriodStart: "2026-10-10T00:00:00Z", tenant.MetadataKeyPeriodEnd: "2026-11-10T00:00:00Z"}
	rig := func(web bool) *offeringRig {
		r := newOfferingRig(t, plus, nil, pinnedAmounts, nil)
		r.mux = http.NewServeMux()
		tenants := tenant.NewMemoryStore()
		if err := tenants.Create(context.Background(), tenant.Tenant{ID: r.id, Slug: "acme", Status: tenant.StatusActive, Metadata: plus}); err != nil {
			t.Fatal(err)
		}
		sw := &switches.Reader{Store: &switches.MemoryStore{}}
		NewOfferingHandler(tenants, seededCatalog(t), slog.Default()).WithSwitches(sw.On).
			WithTiers(func(context.Context) bool { return true }).
			WithTierChanges(func(_ context.Context, where string) bool { return where != "web" || web }).
			WithWebPrices(pinnedAmounts).WithBought(boughtSet{}).
			WithClock(func() time.Time { return time.Date(2026, 10, 22, 12, 0, 0, 0, time.UTC) }).Register(r.mux)
		return r
	}
	v := rig(true).get("/v1/offering?channel=web", nil)
	byID := map[string]offeringItemView{}
	for _, it := range v.Items {
		byID[it.ID] = it
	}
	if solo := byID["solo"]; solo.Change != "downgrade" || !solo.Buy || !strings.Contains(solo.ChangeNote, "10 November 2026") || solo.GoogleReplacement != "" {
		t.Fatalf("a downgrade on the web: %+v", solo)
	}
	if max := byID["solo_max"]; max.Change != "upgrade" || !max.Buy || max.ChangeNote == "" {
		t.Fatalf("an upgrade on the web: %+v", max)
	}
	if cur := byID["solo_plus"]; cur.Current == nil || !*cur.Current || cur.Buy || cur.Change != "" {
		t.Fatalf("the current plan: %+v", cur)
	}
	if v.Words.CancelFirst != "" {
		t.Fatalf("cancel first while the web changes a tier: %q", v.Words.CancelFirst)
	}
	// Off: no change, no buy, and the line to cancel first, as before.
	v = rig(false).get("/v1/offering?channel=web", nil)
	for _, it := range v.Items {
		if it.Kind == "plan" && (it.Change != "" || it.Buy) {
			t.Fatalf("off: %+v", it)
		}
	}
	if v.Words.CancelFirst == "" {
		t.Fatal("off: no line to cancel first")
	}
	// The App Store's offering for an account kiff.dev bills: billed elsewhere, no change.
	for _, it := range rig(true).get("/v1/offering?channel=apple", nil).Items {
		if it.Change != "" {
			t.Fatalf("apple, billed by kiff.dev: %+v", it)
		}
	}
}
