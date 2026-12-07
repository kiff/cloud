package words

import (
	"fmt"
	"regexp"
	"strings"
	"testing"
)

// The Cards pages' phone line is in every language /upgrade speaks, in that
// language's own words, naming the tafs app and the Card.
func TestCardPhoneInEveryUpgradeLanguage(t *testing.T) {
	if len(cardPhone) != len(UpgradeLanguages) {
		t.Errorf("%d lines for %d languages", len(cardPhone), len(UpgradeLanguages))
	}
	en := cardPhone["en"]
	for _, tag := range UpgradeLanguages {
		s, ok := cardPhone[tag]
		if !ok {
			t.Errorf("%s: no line", tag)
			continue
		}
		if tag != "en" && s == en {
			t.Errorf("%s: still English", tag)
		}
		if !strings.Contains(s, "tafs") || !strings.Contains(s, "Card") {
			t.Errorf("%s: %q names no tafs app or no Card", tag, s)
		}
	}
	if CardPhone("xx") != en || CardPhone(UpgradeFromHeader("de-AT,de;q=0.9")) != cardPhone["de"] {
		t.Error("CardPhone doesn't follow the /upgrade pick")
	}
}

// Card is masculine in European Portuguese (o Card), as KIFF's API words and
// the apps write it, so no Portuguese line of the web says "uma Card".
func TestPortugueseCardIsMasculineOnTheWeb(t *testing.T) {
	feminine := regexp.MustCompile(`\b(?i:a|da|na|pela|uma|sua|esta|essa|desta|nesta|dessa|nessa|nova) Card\b`)
	// %v writes every line of a language's struct, slices and maps included.
	var lines []string
	for _, tag := range []string{"pt", "pt-BR"} {
		lines = append(lines, cardPhone[tag], fmt.Sprintf("%v", coach[tag]), fmt.Sprintf("%v", upgrade[tag]), fmt.Sprintf("%v", buying[tag]))
	}
	for _, s := range lines {
		if m := feminine.FindString(s); m != "" {
			t.Errorf("a Portuguese line says %q", m)
		}
	}
}
