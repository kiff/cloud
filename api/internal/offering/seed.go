package offering

import "github.com/kiff/cloud/api/internal/switches"

// seed is what's on sale before any operator changes it: exactly what KIFF
// sold when the offering was built (deployed 7986484), cell by cell from its
// code, so nothing visible changes when this merges. A cell left out is a
// channel that can't sell the item, which no switch can turn on.
//
//   - Solo on the web: off ("solo_in_the_app"; kiff.dev's checkout sells it
//     once its web checkout ships, by turning the cell on).
//   - Solo Plus and Solo Max on the web: on (tierCheckout, with solo_tiers on).
//   - Company on the web: on ({"plan": "team"}).
//   - Packs of credits on the web: off ("credit_packs_in_the_app"), and the
//     table names no web product for them yet.
//   - Every plan and pack a store has a product for: on in that store.
//   - The old packs of tasks: in none (sold nowhere since 7 November; an old
//     receipt is still granted as tasks).
var seed = map[string]map[Channel]bool{
	Solo:                 {Web: false, Apple: true, Google: true},
	SoloPlus:             {Web: true, Apple: true, Google: true},
	SoloMax:              {Web: true, Apple: true, Google: true},
	Company:              {Web: true},
	"credits-500":        {Web: false, Apple: true, Google: true},
	"credits-1500":       {Web: false, Apple: true, Google: true},
	"credits-5000":       {Web: false, Apple: true, Google: true},
	"credits-firstmonth": {Google: true},
}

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
var seedOrder = []string{Solo, SoloPlus, SoloMax, Company, "credits-500", "credits-1500", "credits-5000", "credits-firstmonth"}
