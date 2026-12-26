package contract

import (
	_ "embed"
	"encoding/json"
	"slices"
)

// ShopKind is a kind of shop that a Card may let an agent buy at: the card issuer's own code for it, which a payment card is
// made with and a charge comes back with, and what people call it in English.
type ShopKind struct {
	Code string `json:"code"`
	En   string `json:"en"`
}

// The kinds a Card may name. The issuer has some 300 codes, most of them no shop's; these are the ones that sell goods to
// people and small businesses. Whoever writes a rule that buys picks from here, KIFF refuses a kind that isn't here, and each
// has its words in every language a Card is read in. A code is the issuer's to the letter, its spelling included: a card made
// with another is refused.
//
//go:embed shop_kinds.json
var shopKindsJSON []byte

var shopKinds = func() []ShopKind {
	var out []ShopKind
	if err := json.Unmarshal(shopKindsJSON, &out); err != nil {
		panic("contract: shop_kinds.json: " + err.Error())
	}
	return out
}()

// ShopKinds is every kind a Card may name, what sells most things people ask for first.
func ShopKinds() []ShopKind { return slices.Clone(shopKinds) }

// ShopKindCodes is their codes.
func ShopKindCodes() []string {
	out := make([]string, len(shopKinds))
	for i, k := range shopKinds {
		out[i] = k.Code
	}
	return out
}
