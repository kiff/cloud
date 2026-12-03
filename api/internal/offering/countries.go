package offering

import "strings"

// notYet are the countries a channel doesn't sell an item in yet, by item,
// then channel, with why. It starts empty (the owner, 3 December 2026): a
// country is added here when wording can't make a sale there lawful (Korea's
// and Japan's were made so by the Terms and the seller notice), so the day one
// is needed it's a one-line change, reviewed like any money change.
var notYet = map[string]map[Channel]map[string]string{}

// SoldInCountry reports whether ch sells item in country. An unknown country
// ("") is sold in: on the web the billing country is known only on Stripe's
// page, so a country the web doesn't sell in is also refused there.
func SoldInCountry(item string, ch Channel, country string) bool {
	_, no := notYet[item][ch][strings.ToUpper(strings.TrimSpace(country))]
	return !no
}

// WhyNotSold is why ch doesn't sell item in country, or "".
func WhyNotSold(item string, ch Channel, country string) string {
	return notYet[item][ch][strings.ToUpper(strings.TrimSpace(country))]
}
