package words

import (
	"strings"
	"testing"
)

// A count over 999 is grouped like the language's amounts, in every Card
// line that writes one: "10,000 calls a day", never "10000".
func TestCardCountsAreGroupedLikeAmounts(t *testing.T) {
	// The separator each language's amounts use: "," in English, "." in
	// German, a non-breaking space in French.
	sep := map[Lang]string{EN: ",", DE: ".", ES: ".", FR: "\u00a0", IT: ".", NL: ".", PL: "\u00a0", PT: "\u00a0"}
	for lang, s := range sep {
		w := Of(lang)
		if w.Money.Thousands != s {
			t.Fatalf("%s: thousands separator %q, want %q", lang, w.Money.Thousands, s)
		}
		n := "10" + s + "000"
		for name, line := range map[string]string{
			"CallCount":       w.CallCount(10000),
			"OverCalls":       w.OverCalls(10000, w.Ordinal(10001)),
			"PendingCalls":    w.PendingCalls(10000),
			"PendingNoUnit":   w.PendingNoUnit(10000),
			"PendingAmount":   w.PendingAmount("€1", 10000),
			"PurchasesADay":   w.PurchasesADay(10000),
			"PurchasesAnHour": w.PurchasesAnHour(10000),
		} {
			if !strings.Contains(line, n) || strings.Contains(line, "10000 ") {
				t.Errorf("%s %s = %q, want the count written %q", lang, name, line, n)
			}
		}
		// Small counts don't change.
		if got := w.CallCount(20); !strings.HasPrefix(got, "20 ") {
			t.Errorf("%s CallCount(20) = %q", lang, got)
		}
	}
}

func TestGroupThousands(t *testing.T) {
	for in, want := range map[string]string{"0": "0", "999": "999", "1000": "1,000", "10000": "10,000", "1234567": "1,234,567", "-1000": "-1,000"} {
		if got := groupThousands(in, ","); got != want {
			t.Errorf("groupThousands(%q) = %q, want %q", in, got, want)
		}
	}
}
