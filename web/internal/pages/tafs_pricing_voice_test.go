package pages

import (
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// TestTafsPricingVoiceMatchesTheMeter reads KIFF's meter, the figures a call
// is charged by, and holds the pricing page's Talk line to them: each Solo
// tier's included minutes and the credits a minute past them.
func TestTafsPricingVoiceMatchesTheMeter(t *testing.T) {
	b, err := os.ReadFile(filepath.Join("..", "..", "..", "api", "internal", "meter", "voice.go"))
	if err != nil {
		t.Fatalf("the meter: %v", err)
	}
	src := string(b)
	read := func(name string) int {
		m := regexp.MustCompile(`(?m)^\s*` + name + `\s*=\s*(\d+)(\s*\*\s*60)?\s*$`).FindStringSubmatch(src)
		if m == nil {
			t.Fatalf("the meter has no %s", name)
		}
		n, _ := strconv.Atoi(m[1])
		if m[2] != "" {
			n *= 60
		}
		return n
	}
	for _, c := range []struct {
		meter string
		page  int
	}{
		{"VoiceSoloSeconds", VoiceSoloMinutes * 60},
		{"VoiceSoloPlusSeconds", VoiceSoloPlusMinutes * 60},
		{"VoiceSoloMaxSeconds", VoiceSoloMaxMinutes * 60},
		{"VoiceCreditsPerMinute", VoiceCreditsPerMinute},
	} {
		if got := read(c.meter); got != c.page {
			t.Errorf("%s is %d in the meter, %d on the pricing page", c.meter, got, c.page)
		}
	}
}

// TestTafsPricingSaysWhatACallUses: every language's limits name each tier's
// included minutes and the credits a minute, with no placeholder left.
func TestTafsPricingSaysWhatACallUses(t *testing.T) {
	for lang := range tafsPricingByLang {
		v := tafsPricingViewIn(lang, OfferLinks{})
		line := v.fill(v.W.LimitVoiceF, 0)
		if line == "" || strings.Contains(line, "{") {
			t.Errorf("%s: the Talk line is %q", lang, line)
			continue
		}
		for _, n := range []int{VoiceSoloMinutes, VoiceSoloPlusMinutes, VoiceSoloMaxMinutes, VoiceCreditsPerMinute} {
			if !strings.Contains(line, v.number(n)) {
				t.Errorf("%s: the Talk line doesn't say %d: %q", lang, n, line)
			}
		}
		if got := v.limits(); got[len(got)-1] != line {
			t.Errorf("%s: the limits don't end with the Talk line", lang)
		}
	}
}
