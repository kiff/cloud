package mandate

import (
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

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
		if got := ShopsProblem(c.shops); (got == "") != c.ok {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// Invariant: a change that lets a purchase, or the address, go to a shop that its owner didn't sign is said as more
// Category: authority
// Attack: a change adds a shop, or takes every shop away so that it buys anywhere again
// Refused: each is a line its owner signs; fewer shops, or one under a shop they signed, is none
func TestMoreShopsOnACardAreSaid(t *testing.T) {
	card := func(mode string, shops ...string) Mandate {
		r := &PurchaseRule{Mode: mode, Currency: "EUR", PerWeek: 10000, Categories: []string{"stationery"}, Shops: shops}
		if mode == PurchaseAsksAbove {
			r.AloneUpTo = 3000
		}
		return Mandate{ID: "c1", TenantID: "t1", Subject: "agent://a", Domain: "gateway", OnExceed: OnExceedOwner,
			Grants: []Grant{{Action: "browse_pay_k3x9", Opens: []Opening{{Class: ClassMoney}}, Purchase: r}}}
	}
	const alone, asks = PurchaseAsksAbove, PurchaseAskEachTime
	const anywhere = "Raises what browse_pay_k3x9 buys without asking you"
	for name, c := range map[string]struct {
		was, is Mandate
		want    string
	}{
		"the same":             {card(alone, "a.example"), card(alone, "a.example"), ""},
		"one more":             {card(alone, "a.example"), card(alone, "a.example", "b.example"), "Sends browse_pay_k3x9's delivery address to a new shop: b.example"},
		"one under it":         {card(alone, "a.example"), card(alone, "a.example", "pay.a.example"), ""},
		"one fewer":            {card(alone, "a.example", "b.example"), card(alone, "a.example"), ""},
		"none any more":        {card(alone, "a.example"), card(alone), anywhere},
		"none, where it asks":  {card(asks, "a.example"), card(asks), ""},
		"named the first time": {card(alone), card(alone, "a.example"), "Sends browse_pay_k3x9's delivery address to a new shop: a.example"},
	} {
		said := []string{}
		for _, w := range Widens(&c.was, c.is) {
			said = append(said, w.Words)
		}
		if got := strings.Join(said, "; "); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		together, sure := WidensTogether("agent://a", []Mandate{c.was}, []Mandate{c.is}, time.Unix(1<<31, 0))
		if !sure || (len(together) > 0) != (c.want != "") {
			t.Errorf("%s, with its other Cards: %+v, sure %v", name, together, sure)
		}
	}
}
