package pages

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// /tafs/privacy says, in every language, what tafs keeps of a person's first screens: when they
// first saw the welcome and the page asking their yes to the AI, and when they first said yes to
// a Card (tafs runtime/src/cloud/welcome.ts: welcome-seen, yes-seen and card-yes, each kept
// WELCOME_KEPT_MS, ten years, under the account's prefix, so deleting the account erases them).
// The item stands once, in section 8, and gives the 10 years in Western digits.
func TestTafsPrivacyFirstScreens(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) < 49 {
		t.Fatalf("%d tafs privacy pages, want 49", len(files))
	}
	item := regexp.MustCompile(`(?s)<li id="first-screens">(.*?)</li>`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		all := item.FindAllStringSubmatch(s, -1)
		if len(all) != 1 {
			t.Errorf("%s: %d first-screens items, want 1", f, len(all))
			continue
		}
		i := strings.Index(s, `id="retention"`)
		j := strings.Index(s, `id="first-screens"`)
		if i < 0 || j < i || strings.Contains(s[i:j], "</section>") {
			t.Errorf("%s: the first-screens item isn't in section 8, How long we keep it", f)
		}
		if !strings.Contains(all[0][1], "10") {
			t.Errorf("%s: the first-screens item doesn't say 10 years", f)
		}
		if !strings.Contains(all[0][1], "tafs") {
			t.Errorf("%s: the first-screens item doesn't name tafs", f)
		}
	}
}
