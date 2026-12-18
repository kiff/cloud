// Package offering is what KIFF sells, decided in one place: each item (a
// plan or a pack), the channels that can sell it (kiff.dev through Stripe,
// the App Store, Google Play), whether it's on sale in each now, and the
// countries a channel doesn't sell it in yet. kiff.dev's pricing page and
// checkout, the apps and the support taf all draw this record, so changing
// what's sold is an operator's switch, live within switches.ReadEvery, never
// an app release.
//
// What's on sale decides only what's shown and what a new web checkout may
// open. A grant never reads it: a store receipt, a renewal or a restore is
// granted whatever is on sale, since the customer paid.
//
// Prices are never here: Stripe's (pinned at boot) on the web, the store's in
// the apps.
package offering

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Channel is where an item is sold.
type Channel string

const (
	Web    Channel = "web"    // kiff.dev, through Stripe Checkout
	Apple  Channel = "apple"  // the App Store
	Google Channel = "google" // Google Play
)

// Channels are every channel, in the order operators see them.
var Channels = []Channel{Web, Apple, Google}

// Kind is what an item is.
type Kind string

const (
	Plan Kind = "plan"
	Pack Kind = "pack"
)

// The plans' ids. A pack's id is its id in the pack table ("credits-500").
const (
	Solo     = "solo"
	SoloPlus = "solo_plus"
	SoloMax  = "solo_max"
	Company  = "company"
)

// Item is one thing KIFF sells, or once sold.
type Item struct {
	ID   string
	Kind Kind
	Name string
	// Credits are a plan's included credits a period (Company's a seat) or a
	// pack of credits' credits; Tasks a pack of tasks' (the old packs, sold
	// nowhere, still granted from an old receipt).
	Credits int64
	Tasks   int
	// Once marks a pack an account is offered until it has bought it once.
	Once bool
	// Products are its product in each channel that can sell it: a Stripe
	// price's lookup key, an App Store or a Play product id. A channel with
	// none can't sell it, whatever is on sale.
	Products map[Channel]string
}

// SoldIn reports whether ch can sell the item at all.
func (i Item) SoldIn(ch Channel) bool { return i.Products[ch] != "" }

// Catalog is every item, in display order: the plans smallest first, then
// the packs of credits by their credits, smallest first, then the old packs of tasks. The stores' products
// come from the pack table; the web's from Stripe's lookup keys, a pack's
// from its table row.
func Catalog(c packs.Catalog) []Item {
	out := []Item{{
		ID: Solo, Kind: Plan, Name: "Solo", Credits: meter.SoloIncluded(tenant.TierSolo),
		Products: products(billing.PriceSoloMonthly, c.Solo.AppleProduct, c.Solo.GoogleProduct),
	}}
	for _, t := range c.Tiers {
		tier := tenant.CanonicalTier(tenant.SoloTier(t.ID))
		id := "solo_" + string(tier)
		web, _ := billing.TierPrice(id)
		out = append(out, Item{ID: id, Kind: Plan, Name: t.Name, Credits: meter.SoloIncluded(tier),
			Products: products(web, t.AppleProduct, t.GoogleProduct)})
	}
	out = append(out, Item{ID: Company, Kind: Plan, Name: "Company", Credits: meter.CompanyCreditsPerSeat,
		Products: products(billing.PriceTeamMonthly, "", "")})
	var credits, tasks []Item
	for _, p := range c.Packs {
		it := Item{ID: p.ID, Kind: Pack, Name: p.Name, Credits: p.Credits, Tasks: p.Tasks, Once: p.Once,
			Products: products(p.StripePrice, p.AppleProduct, p.GoogleProduct)}
		if p.Credits > 0 {
			credits = append(credits, it)
		} else {
			tasks = append(tasks, it)
		}
	}
	// By credits, smallest first, whatever the table's order: every app
	// draws the packs in the order KIFF lists them.
	slices.SortStableFunc(credits, func(a, b Item) int { return cmp.Compare(a.Credits, b.Credits) })
	out = append(out, credits...)
	return append(out, tasks...)
}

func products(web, apple, google string) map[Channel]string {
	m := map[Channel]string{}
	for ch, id := range map[Channel]string{Web: web, Apple: apple, Google: google} {
		if id != "" {
			m[ch] = id
		}
	}
	return m
}

// SwitchName is the switch that says item is on sale in ch: "sold.solo_plus.web".
func SwitchName(item string, ch Channel) string { return fmt.Sprintf("sold.%s.%s", item, ch) }

// On says whether a switch is on now (switches.Reader.On). A reader that
// can't read the switches says every one is off.
type On func(name string) bool

// Request is who's asking, where: the channel, and the buyer's country when
// it's known (ISO 3166-1 alpha-2, upper case; "" when not). A country an app
// sends is for display only; a grant is decided from the store's own record.
type Request struct {
	Channel Channel
	Country string
}

// Offered are the items on sale for r, in display order: each the channel
// can sell, whose switch is on, and that the channel sells in r's country.
func Offered(items []Item, on On, r Request) []Item {
	var out []Item
	for _, it := range items {
		if !it.SoldIn(r.Channel) || !on(SwitchName(it.ID, r.Channel)) || !SoldInCountry(it.ID, r.Channel, r.Country) {
			continue
		}
		out = append(out, it)
	}
	return out
}

// IsOffered reports whether item id is on sale for r: what a new web
// checkout checks before it opens.
func IsOffered(items []Item, on On, r Request, id string) bool {
	return slices.ContainsFunc(Offered(items, on, r), func(it Item) bool { return it.ID == id })
}
