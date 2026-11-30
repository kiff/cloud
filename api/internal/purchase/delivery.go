package purchase

import (
	"strings"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/runes"
	"golang.org/x/text/transform"
	"golang.org/x/text/unicode/norm"
)

// deliveryLangs are the languages a page may name its country in, for an
// exact match: KIFF's eight.
var deliveryLangs = []string{"en", "fr", "de", "es", "it", "nl", "pl", "pt"}

// fold is an address field as compared: case, accents and runs of spaces
// folded, nothing else. "12, rue" and "12 rue" differ: a comparison that
// refuses more is the safe side.
func fold(s string) string {
	t := transform.Chain(norm.NFD, runes.Remove(runes.In(unicode.Mn)), norm.NFC)
	out, _, err := transform.String(t, s)
	if err != nil {
		out = s
	}
	return strings.Join(strings.Fields(strings.ToLower(out)), " ")
}

// CountryCode is a page's country as an ISO code: a two-letter code, or a
// country's exact name (folded) in one of KIFF's languages. Anything else is
// "": unread, never a guess.
func CountryCode(s string) string {
	s = strings.TrimSpace(s)
	if len(s) == 2 {
		if r, err := language.ParseRegion(s); err == nil && r.IsCountry() {
			return strings.ToUpper(s)
		}
		return ""
	}
	want := fold(s)
	if want == "" {
		return ""
	}
	for code := range servedCountries {
		for _, l := range deliveryLangs {
			if fold(CountryName(code, l)) == want {
				return code
			}
		}
	}
	return ""
}

// DeliveryRead says the page's shipping fields name a whole address: a
// street, a postal code, a city and a country KIFF reads.
func DeliveryRead(page Address) bool {
	return strings.TrimSpace(page.Line1) != "" && strings.TrimSpace(page.PostalCode) != "" && strings.TrimSpace(page.City) != "" &&
		CountryCode(page.Country) != ""
}

// SameDelivery says the page's address is the Card's, field by field after
// the same folding on both sides: street, postal code, city and country, and
// line 2 when the Card has one. A name, or a line 2 the Card doesn't have,
// isn't compared: the hold shows both.
func SameDelivery(card, page Address) bool {
	if !DeliveryRead(page) {
		return false
	}
	if fold(card.Line1) != fold(page.Line1) || fold(card.PostalCode) != fold(page.PostalCode) || fold(card.City) != fold(page.City) ||
		CountryCode(card.Country) == "" || CountryCode(card.Country) != CountryCode(page.Country) {
		return false
	}
	return strings.TrimSpace(card.Line2) == "" || fold(card.Line2) == fold(page.Line2)
}
