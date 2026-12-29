package mandate

import (
	"encoding/json"
	"fmt"
	"os"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a shop on a Card is one shop's host, kept one way, and a page is at it only on that host or one under it.
// Category: authority
// Attack: a Card names a domain that anybody may have a shop under, or a host that only ends in the shop's letters passes for it
// Refused: the shared domain can't be named; the look-alike isn't the shop
func TestAShopOnACardIsOneShop(t *testing.T) {
	raw, err := os.ReadFile("../../../contract/testdata/shops.json")
	if err != nil {
		t.Fatal(err)
	}
	var cases struct {
		Named []struct{ Said, Kept string }
		At    []struct {
			Host  string
			Shops []string
			At    bool
		}
	}
	if err := json.Unmarshal(raw, &cases); err != nil || len(cases.Named) == 0 || len(cases.At) == 0 {
		t.Fatalf("the shared cases: %v", err)
	}
	for _, c := range cases.Named {
		if got := ShopNamed(c.Said); got != c.Kept {
			t.Errorf("%q is kept as %q, want %q", c.Said, got, c.Kept)
		}
		if c.Kept != "" && ShopNamed(c.Kept) != c.Kept {
			t.Errorf("%q isn't kept as it is", c.Kept)
		}
	}
	for _, c := range cases.At {
		if got := contract.OnSites(c.Host, c.Shops); got != c.At {
			t.Errorf("%s at %v: %v", c.Host, c.Shops, got)
		}
	}
	many := []string{}
	for i := range MaxShops {
		many = append(many, fmt.Sprintf("shop%d.example", i))
	}
	for name, c := range map[string]struct {
		shops []string
		ok    bool
	}{
		"none": {nil, true}, "twenty": {many, true}, "one more": {append(many, "last.example"), false},
		"twice": {[]string{"a.example", "a.example"}, false}, "not as it's kept": {[]string{"www.a.example"}, false}, "a shared domain": {[]string{"myshopify.com"}, false},
	} {
		if got := shopsProblem(c.shops); (got == "") != c.ok {
			t.Errorf("%s: %q", name, got)
		}
	}
}
