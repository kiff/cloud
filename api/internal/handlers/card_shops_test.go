package handlers

import (
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: the shops a Card names are the ones KIFF keeps, serves and says to whoever signs it
// Category: truth, authority
// Attack: they're dropped on the way in, so the Card buys anywhere, or on the way out, so its owner signs without reading them
// Refused: each step carries them, in their order
func TestACardsShopsAreKeptServedAndSaid(t *testing.T) {
	shops := []string{"stationer.example", "paper.example"}
	rule := mandate.PurchaseRule{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, PerWeek: 10000, Categories: []string{"stationery_stores_office_and_school_supply_stores"}, Shops: shops}
	served := purchaseBody(&rule)
	if !slices.Equal(served.Shops, shops) {
		t.Errorf("served: %q", served.Shops)
	}
	if kept := purchaseRule(served); !slices.Equal(kept.Shops, shops) {
		t.Errorf("kept: %q", kept.Shops)
	}
	w := words.Of(words.EN)
	line, err := cardwords.PurchaseLine(*shownPurchase(served), w)
	if err != nil || !strings.Contains(line, w.BuysOnlyAt(shops)) {
		t.Errorf("said: %q %v", line, err)
	}
	if line, err = cardwords.PurchaseLine(*shownPurchase(map[string]any{"mode": mandate.PurchaseAskEachTime, "currency": "EUR", "shops": []any{"stationer.example"}, "categories": []any{rule.Categories[0]}}), w); err != nil || !strings.Contains(line, w.BuysOnlyAt(shops[:1])) {
		t.Errorf("said, of a body as it came: %q %v", line, err)
	}
}
