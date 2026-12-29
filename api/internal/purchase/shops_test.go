package purchase

import (
	"errors"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a Card that names its shops pays at those by itself, and anywhere else asks
// Category: money
// Attack: a shop bought from before, one that only ends in the shop's letters, or one whose site isn't said, on a Card that names another
// Refused: the purchase waits for its owner
func TestACardThatNamesItsShopsPaysOnlyThere(t *testing.T) {
	for name, c := range map[string]struct {
		shops []string
		site  string
		goes  bool
	}{
		"no shop named": {nil, "stationer.example", true}, "its shop": {[]string{"stationer.example"}, "Stationer.example", true}, "its shop's checkout": {[]string{"stationer.example"}, "checkout.stationer.example", true},
		"the second of two": {[]string{"paper.example", "stationer.example"}, "stationer.example", true}, "another shop": {[]string{"stationer.example"}, "ink.example", false},
		"its letters alone": {[]string{"stationer.example"}, "mystationer.example", false}, "no site said": {[]string{"stationer.example"}, "", false},
	} {
		err := atAShopOf(Case{Merchant: Merchant{Site: c.site}}, LimitsFrom(mandate.PurchaseRule{Shops: c.shops}))
		if (err == nil) != c.goes || err != nil && !errors.Is(err, ErrOutsideLimits) {
			t.Errorf("%s: %v", name, err)
		}
	}
}
