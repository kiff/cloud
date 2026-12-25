package main

import (
	"slices"
	"testing"
)

// A Card that buys by itself is signed only in the currency KIFF's own stop for a day counts in, by an account KIFF pays it for.
func TestACardBuysAloneOnlyInTheStopsCurrency(t *testing.T) {
	pays := paysByCard(func(k string) string {
		return map[string]string{envPurchases: "on", envPurchaseTenants: "one, two", envCardPaysTenants: "one", envCardPaysDay: "EUR:25000:100000"}[k]
	})
	for c, want := range map[[2]string]bool{{"one", "EUR"}: true, {"one", "USD"}: false, {"one", ""}: false, {"two", "EUR"}: false, {"other", "EUR"}: false} {
		if got := pays(c[0], c[1]); got != want {
			t.Errorf("%v: %v", c, got)
		}
	}
	in := cardPaysIn(func(k string) string {
		return map[string]string{envPurchases: "on", envPurchaseTenants: "one, two", envCardPaysTenants: "one", envCardPaysDay: "EUR:25000:100000"}[k]
	})
	if !slices.Equal(in("one"), []string{"EUR"}) || len(in("two")) != 0 || len(cardPaysIn(func(string) string { return "" })("one")) != 0 {
		t.Errorf("the currencies told: %v, %v", in("one"), in("two"))
	}
	if paysByCard(func(string) string { return "" })("one", "") {
		t.Error("with nothing set, and no currency")
	}
}
