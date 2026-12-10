package pages

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// tafs Privacy's Chrome item says what the tafs extension does with the cookie setting the
// person said yes to: the taf's own tabs send the Global Privacy Control signal, which is a
// request the site decides whether to honour, and a taf never answers a cookie banner for the
// person. It never says the taf refuses or blocks cookies, since the signal does neither.
func TestTafsPrivacyChromeNamesGPC(t *testing.T) {
	var b bytes.Buffer
	if err := TafsPrivacy().Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(b.String(), "&#39;", "'")
	for _, want := range []string{
		"If you said yes to it, a taf's own tabs also ask each site not to sell or share your data, with the Global Privacy Control signal.",
		"The site decides whether to honour it.",
		"A taf never answers a cookie banner for you: it stays yours to answer.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("/tafs/privacy lacks %q", want)
		}
	}
	for _, never := range []string{"refuses cookies", "blocks cookies", "rejects cookies"} {
		if strings.Contains(s, never) {
			t.Errorf("/tafs/privacy says %q, which the signal doesn't do", never)
		}
	}
}

// Every language names the signal once, by its own name, inside its Chrome item.
func TestTafsPrivacyGPCInEveryLanguage(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(cardLimitsRefused) {
		t.Fatalf("%d tafs privacy pages, %d languages known", len(files), len(cardLimitsRefused))
	}
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(raw)
		if n := strings.Count(s, "Global Privacy Control"); n != 1 {
			t.Errorf("%s: Global Privacy Control named %d times, want once", f, n)
			continue
		}
		for _, l := range strings.Split(s, "\n") {
			if strings.Contains(l, "Global Privacy Control") && !(strings.Contains(l, "<li><strong>") && strings.Contains(l, "Chrome")) {
				t.Errorf("%s: Global Privacy Control isn't in the Chrome item", f)
			}
		}
	}
}
