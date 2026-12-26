package words

import "testing"

// A kind of shop is the card issuer's own code, to the letter: a payment card made with another is refused. The issuer writes
// the first of these with an a, and the second with an e (docs.stripe.com/issuing/categories).
func TestAKindOfShopIsTheIssuersOwnCode(t *testing.T) {
	langs := []Lang{EN, DE, FR, ES, IT, PT, NL, PL}
	for tag := range EmailMore {
		langs = append(langs, Lang(tag))
	}
	for _, l := range langs {
		kinds := Of(l).ShopKinds
		if len(kinds) != 5 || kinds["stationary_office_supplies_printing_and_writing_paper"] == "" || kinds["stationery_stores_office_and_school_supply_stores"] == "" {
			t.Errorf("%s: %v", l, kinds)
		}
	}
}
