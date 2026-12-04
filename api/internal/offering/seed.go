package offering

import "github.com/kiff/cloud/api/internal/switches"

// seed is what's on sale before any operator changes it: exactly what KIFF's
// checkouts sell, cell by cell from its code, so nothing visible changes when
// this merges. A cell left out is a channel that can't sell the item, which
// no switch can turn on.
//
//   - Solo on the web: on (soloCheckout, at its pinned web price).
//   - Solo Plus and Solo Max on the web: on (tierCheckout, with solo_tiers on).
//   - Company on the web: on ({"plan": "team"}).
//   - Packs of credits on the web: on (packCheckout, each at the Stripe price
//     the packs table names for it).
//   - Every plan and pack a store has a product for: on in that store.
//   - The old packs of tasks: in none (sold nowhere since 7 November; an old
//     receipt is still granted as tasks).
//   - The top-ups of 1,000, 3,000 and 12,000 credits: off in every channel
//     until that channel's product (a store's, or Stripe's price at the
//     table's amount) exists; operators then turn each cell on.
//   - The 5,000: off in every channel, retired for new buyers. A 5,000
//     bought keeps its credits, and a late receipt for one is still granted.
//   - The First month pack: off on Google Play, its one store, since 4
//     December (the owner's decision). It stays in the packs table, so one
//     bought keeps its credits and a late receipt for one is still granted.
var seed = map[string]map[Channel]bool{
	Solo:                 {Web: true, Apple: true, Google: true},
	SoloPlus:             {Web: true, Apple: true, Google: true},
	SoloMax:              {Web: true, Apple: true, Google: true},
	Company:              {Web: true},
	"credits-500":        {Web: true, Apple: true, Google: true},
	"credits-1500":       {Web: true, Apple: true, Google: true},
	"credits-5000":       {Web: false, Apple: false, Google: false},
	"credits-firstmonth": {Google: false},
	"credits-1000":       {Web: false, Apple: false, Google: false},
	"credits-3000":       {Web: false, Apple: false, Google: false},
	"credits-12000":      {Web: false, Apple: false, Google: false},
}

// InAppleReview is the packs whose App Store products are waiting for Apple's
// review: listed to App Review's own accounts (the App Store's sandbox
// tenants) while their Apple cell is off, so the reviewer finds and buys what
// the build submits, and no live install, iPhone or Mac, shows a row the App
// Store can't price yet. Once Apple approves them, operators turn each Apple
// cell on, and the pack leaves this list.
//
// None waits now: 1,000, 3,000 and 12,000 were approved with tafs 1.1, and
// their Apple cells are on.
var InAppleReview = map[string]bool{}

// Seeded says whether item starts on sale in ch, and whether the cell exists.
func Seeded(item string, ch Channel) (on, ok bool) {
	on, ok = seed[item][ch]
	return on, ok
}

// Each cell is a switch operators turn on and off like any other, audited:
// a cell that starts on is on until turned off, one that starts off is off
// until turned on.
func init() {
	for _, item := range seedOrder {
		for _, ch := range Channels {
			if on, ok := seed[item][ch]; ok {
				switches.Register(SwitchName(item, ch), !on)
			}
		}
	}
}

// seedOrder is the order operators see the cells in.
var seedOrder = []string{Solo, SoloPlus, SoloMax, Company, "credits-500", "credits-1000", "credits-1500", "credits-3000", "credits-5000", "credits-12000", "credits-firstmonth"}
