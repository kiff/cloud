package contract

import (
	"regexp"
	"slices"
	"testing"
)

func TestShopKinds(t *testing.T) {
	code := regexp.MustCompile(`^[a-z][a-z0-9_]{3,79}$`)
	seen, words := map[string]bool{}, map[string]bool{}
	for _, k := range ShopKinds() {
		if !code.MatchString(k.Code) || k.En == "" || seen[k.Code] || words[k.En] {
			t.Errorf("%q, %q: a code or a name that isn't one, or stands twice", k.Code, k.En)
		}
		seen[k.Code], words[k.En] = true, true
	}
	if len(seen) < 40 {
		t.Errorf("%d kinds", len(seen))
	}
	// The issuer spells this one with an a, and the one beside it with an e.
	codes := ShopKindCodes()
	for _, c := range []string{"stationary_office_supplies_printing_and_writing_paper", "stationery_stores_office_and_school_supply_stores"} {
		if !slices.Contains(codes, c) {
			t.Errorf("%s isn't as the issuer writes it", c)
		}
	}
	ShopKinds()[0].Code = "changed"
	if ShopKinds()[0].Code == "changed" {
		t.Error("whoever reads the list can change it")
	}
}
