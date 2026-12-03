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
		WithTierChanges(func(context.Context, string) bool { return true }).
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
func offSwitches(t *testing.T, names ...string) *switches.MemoryStore {
	t.Helper()
	s := &switches.MemoryStore{}
	for _, n := range names {
		if err := s.Set(context.Background(), switches.Switch{Name: n, Reason: "test", ChangedBy: "test", ChangedAt: time.Now()}); err != nil {
			t.Fatal(err)
		}
	}
	return s
}

// offeringContracts are the answers the apps' plan screens decode, each
// written from the handler's own answer: the files kiff/tafs's contracts
// (kiff-offering-*.json) copy byte for byte.
var offeringContracts = []struct {
	name, about, path string
	meta              map[string]any
	off               []string
}{
	{"apple", "GET /v1/offering?channel=apple&country=FR: what the App Store sells an account with no plan, in English: its three plans, no pack (a pack is sold only while a Solo plan runs), no price (the store's own is the one charged).",
		"/v1/offering?channel=apple&country=FR", noPlan, nil},
	{"web", "GET /v1/offering?channel=web&country=FR: what kiff.dev sells an account on Solo that kiff.dev bills, in English: its packs at the prices pinned at boot; no other plan, since the billing portal doesn't switch plans (words.cancel_first).",
		"/v1/offering?channel=web&country=FR", soloStripe, nil},
	{"web-no-plan", "GET /v1/offering?channel=web&country=FR: what kiff.dev sells an account with no plan, in English: its three plans at the prices pinned at boot, no pack.",
		"/v1/offering?channel=web&country=FR", noPlan, nil},
	{"google", "GET /v1/offering?channel=google&country=US: what Google Play sells an account on Solo that Google Play bills and that hasn't bought the First month pack, in English, for a buyer in the United States, where Play adds tax at checkout: its upgrades with their Play replacement mode, and the packs.",
		"/v1/offering?channel=google&country=US", soloGoogle, nil},
	{"apple-billed-elsewhere", "GET /v1/offering?channel=apple&country=FR: what the App Store shows an account on Solo that Google Play bills, in English: the plans with none to buy (words.billed_elsewhere), the packs on sale.",
		"/v1/offering?channel=apple&country=FR", soloGoogle, nil},
	{"web-billed-elsewhere", "GET /v1/offering?channel=web&country=FR: what kiff.dev shows an account on Solo that Google Play bills, in English: the plans with none to buy (words.billed_elsewhere), the packs on sale at the prices pinned at boot.",
		"/v1/offering?channel=web&country=FR", soloGoogle, nil},
	{"none", "GET /v1/offering?channel=google: nothing on sale in this channel for an account with no plan (every Google Play cell switched off): items is [] and words.none is drawn instead.",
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
	if len(v.Items) != 7 {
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
	if got := len(r.get("/v1/offering?channel=apple", nil).Items); got != 6 {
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
	if en.Items[5].Price.PerThousand != "€17.00" || en.Items[1].Price.Text != "€49" {
		t.Fatalf("en: %+v %+v", en.Items[5].Price, en.Items[1].Price)
	}
}
