package contract

import (
	"slices"
	"testing"
)

// Invariant: the sites of a browser's connection are told only where its signed name lists them whole, and a page is on one only by its host
// Category: authority
// Attack: a list that was cut short, or "Websites", is read as the few it names; a host that ends in a site's letters passes for it
func TestSitesAreNamedWholeOrNotAtAll(t *testing.T) {
	for name, want := range map[string][]string{
		"shop.example":                         {"shop.example"},
		"shop.example, www.other.example":      {"shop.example", "www.other.example"},
		"Websites":                             nil,
		"":                                     nil,
		"shop.example, \u2026":                 nil,
		"shop.example, a-long-name.exam\u2026": nil,
		"shop.example,":                        nil,
		"shop.example and more":                nil,
	} {
		if got := SitesNamed(name); !slices.Equal(got, want) {
			t.Errorf("%q: %q, want %q", name, got, want)
		}
	}
	for host, want := range map[string]bool{"shop.example": true, "www.shop.example": true, "myshop.example": false, "shop.example.net": false, "": false} {
		if OnSites(host, []string{"shop.example"}) != want {
			t.Errorf("%q on shop.example: want %v", host, want)
		}
	}
	if OnSites("shop.example", nil) {
		t.Error("a connection that names no site has a page on one")
	}
}
