package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// KIFF's Privacy Policy, in each of its 49 languages, says in the same
// "Communications" item as the support address that mail to the privacy and
// legal addresses is read by an AI agent too: since 16 December that mail
// goes to a KIFF door in tafs cloud, which drafts and never sends.
func TestPrivacyPagesSayAnAIReadsPrivacyAndLegalMail(t *testing.T) {
	files, err := filepath.Glob("*privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	n := 0
	for _, f := range files {
		if strings.Contains(f, "tafs") {
			continue
		}
		n++
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		i := strings.Index(s, "support@kiff.dev")
		if i < 0 {
			t.Errorf("%s: no support address", f)
			continue
		}
		start := strings.LastIndex(s[:i], "<li>")
		end := strings.Index(s[i:], "</li>")
		if start < 0 || end < 0 {
			t.Errorf("%s: the support address isn't in a list item", f)
			continue
		}
		item := s[start : i+end]
		for _, addr := range []string{"privacy@kiff.dev", "legal@kiff.dev", "KIFF"} {
			if !strings.Contains(item[i-start:], addr) {
				t.Errorf("%s: the Communications item doesn't name %s after the support line", f, addr)
			}
		}
	}
	if n != 49 {
		t.Errorf("got %d KIFF Privacy pages, want 49", n)
	}
}
