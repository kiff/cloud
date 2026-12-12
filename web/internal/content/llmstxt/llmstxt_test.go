package llmstxt

import (
	"strings"
	"testing"
)

// Where Solo, Solo Plus, Solo Max and packs are sold, as the credits page says: kiff.dev and the app's stores, with
// Solo Plus and Solo Max on the App Store (on the Mac from tafs 1.1, which is still in review). The file once said the App Store would come later and packs
// weren't on the web.
func TestWhereThePlansAreSold(t *testing.T) {
	t.Parallel()
	body := Content()
	for _, want := range []string{"Solo Plus", "Solo Max", "Solo Plus and Solo Max on the Mac from tafs 1.1", "on kiff.dev or in the app"} {
		if !strings.Contains(body, want) {
			t.Errorf("llms.txt missing %q", want)
		}
	}
	for _, stale := range []string{"Google Play today", "not on the web", "once tafs for iPhone", "from tafs 1.1 for iPhone and iPad"} {
		if strings.Contains(body, stale) {
			t.Errorf("llms.txt still says %q", stale)
		}
	}
}

// The download line says what the download page and /tafs say: the Mac App
// Store first for macOS 13 or later, and every direct download a beta.
func TestTheDownloadLineSaysWhichAreBetas(t *testing.T) {
	t.Parallel()
	body := Content()
	i := strings.Index(body, "For computers:")
	if i < 0 {
		t.Fatal("llms.txt has no computers sentence")
	}
	line := body[i:]
	line = line[:strings.Index(line, "\n")]
	store, betas := strings.Index(line, "the Mac App Store for macOS 13 or later"), strings.Index(line, "the direct downloads, each a beta:")
	if store < 0 || betas < store {
		t.Errorf("the Mac App Store first, then the direct downloads as betas: %q", line)
	}
	for _, d := range []string{"macOS 12 (Monterey)", "Windows 10 or 11", "Linux"} {
		if j := strings.Index(line, d); j < betas {
			t.Errorf("%s isn't among the betas: %q", d, line)
		}
	}
}
