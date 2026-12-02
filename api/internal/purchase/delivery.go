package purchase

import (
	"strings"
	"unicode"

	"golang.org/x/text/language"
	"golang.org/x/text/unicode/norm"
)

// deliveryLangs are the languages a page may name its country in, for an
// exact match: KIFF's eight.
var deliveryLangs = []string{"en", "fr", "de", "es", "it", "nl", "pl", "pt"}

// maxAddressField is the longest address field read: a longer one is no
// address (a page that pads a field to hide what follows it).
const maxAddressField = 200

// fold is an address field as compared: case, one accent on a letter, and
// runs of plain spaces folded, nothing else. "12, rue" and "12 rue" differ: a
// comparison that refuses more is the safe side. Only the first combining
// mark after a letter goes; any more stay, so a pile of marks never folds
// away (plainField refuses them before this).
func fold(s string) string {
	var b strings.Builder
	marks := 0
	for _, r := range norm.NFD.String(s) {
		if unicode.Is(unicode.Mn, r) {
			marks++
			if marks == 1 {
				continue
			}
		} else {
			marks = 0
		}
		b.WriteRune(r)
	}
	out := norm.NFC.String(b.String())
	return strings.Join(strings.FieldsFunc(strings.ToLower(out), func(r rune) bool { return r == ' ' || r == '\t' }), " ")
}

// plainField says a field is one an owner reads as it's compared: no
// control or format characters (U+0085, zero-width ones), no line or
// paragraph separators, no run of more than two combining marks, and at
// most maxAddressField characters. Anything else could hide part of the
// address from the comparison, so it's no address read.
func plainField(s string) bool {
	if len([]rune(s)) > maxAddressField {
		return false
	}
	marks := 0
	for _, r := range norm.NFD.String(s) {
		switch {
		case unicode.Is(unicode.Cc, r) && r != '\t', unicode.Is(unicode.Cf, r), unicode.Is(unicode.Zl, r), unicode.Is(unicode.Zp, r):
			return false
		case unicode.Is(unicode.Mn, r):
			if marks++; marks > 2 {
				return false
			}
		default:
			marks = 0
		}
	}
	return true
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
	for _, f := range []string{page.Name, page.Line1, page.Line2, page.PostalCode, page.City, page.Region, page.Country} {
		if !plainField(f) {
			return false
		}
	}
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
