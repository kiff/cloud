package currency

import (
	"strings"
	"testing"
)

// Each exponent class is ISO 4217's: none for the yen, the won or the CFA francs, three for the Gulf and North
// African dinars, four for the Chilean and Uruguayan units of account, two for the rest; and a code ISO doesn't list
// (or no longer does) has none.
// Category: authority
// Attack: a checkout in Kuwaiti dinars counted at two decimals, so its total is read ten times too small against a
// card's cap; or a made-up code counted at all
func TestEachCurrencyIsCountedAtItsISOExponent(t *testing.T) {
	for code, want := range map[string]int{
		"JPY": 0, "KRW": 0, "VND": 0, "CLP": 0, "ISK": 0, "XOF": 0, "UGX": 0,
		"EUR": 2, "USD": 2, "GBP": 2, "CHF": 2, "MGA": 2, "HUF": 2, "XCG": 2,
		"KWD": 3, "BHD": 3, "JOD": 3, "OMR": 3, "TND": 3, "IQD": 3, "LYD": 3,
		"CLF": 4, "UYW": 4,
		" kwd ": 3, "eur": 2,
	} {
		if e, ok := Exponent(code); !ok || e != want {
			t.Errorf("%q: %d %v, want %d", code, e, ok, want)
		}
	}
	for _, code := range []string{"", "XXX", "XAU", "XDR", "XTS", "ANG", "BGN", "HRK", "SLL", "ZWL", "CUC", "EURO", "points", "E"} {
		if e, ok := Exponent(code); ok {
			t.Errorf("%q counted, at %d", code, e)
		}
	}
}

// The table lists each code once, as three capital letters.
func TestTheTableListsEachCodeOnce(t *testing.T) {
	seen := map[string]bool{}
	for _, list := range []string{zero, two, three, four} {
		for _, c := range strings.Fields(list) {
			if len(c) != 3 || strings.ToUpper(c) != c || seen[c] {
				t.Errorf("%q", c)
			}
			seen[c] = true
		}
	}
	if len(seen) != len(exponents) || len(seen) < 150 {
		t.Errorf("%d codes listed, %d in the table", len(seen), len(exponents))
	}
}
