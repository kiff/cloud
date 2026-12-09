package pages

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// tafs Privacy says what a taf's items are and who sees them, as tafs cloud keeps them: people
// who manage the taf see all of them; anyone else sees one only if every version it keeps was
// written while the taf read inside the account only and quotes no one (items.ts shownToMembers,
// items-store.ts keptReach). Each item keeps its last 10 versions (ITEM_LIMITS). An item that
// isn't done is kept until it's marked done; a done item is kept 30 days after its last change.
// Items go with their taf or the account, and sit in the table's point-in-time copies for up to
// 35 days like the rest of tafs cloud's table.
func TestTafsPrivacyNamesWhatATafsItemsKeep(t *testing.T) {
	var b bytes.Buffer
	if err := TafsPrivacy().Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(b.String(), "&#39;", "'")
	for _, want := range []string{
		"what a taf makes and keeps up to date for you",
		"People who manage a taf see all its items.",
		"sees an item only if, each time it was written, the taf read nothing but your own account's data, and the item quotes no one else",
		"each with its last 10 versions: an item that isn't done is kept until it's marked done.",
		"A done item is kept 30 days after its last change, then deleted automatically within a few days.",
		"Removing the taf or deleting your account deletes them sooner.",
		"for up to 35 days, used only to restore it after a failure",
		"A copy of your data that you ask for includes the items you can see.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("/tafs/privacy lacks %q", want)
		}
	}
}

// Every language has both items lines once, each where the English page has it: what items
// are, right after the taf's work; how long they're kept, right after the files a taf delivers.
func TestTafsPrivacyItemsInEveryLanguage(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(cardLimitsRefused) {
		t.Fatalf("%d tafs privacy pages, %d languages known", len(files), len(cardLimitsRefused))
	}
	what := regexp.MustCompile(`<li id="items"><strong>[^<]+</strong> [^<]+</li>`)
	kept := regexp.MustCompile(`<li id="items-kept">[^<]+</li>`)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(raw), "\n")
		at := func(re *regexp.Regexp) int {
			n := -1
			for i, l := range lines {
				if re.MatchString(l) {
					if n >= 0 {
						t.Errorf("%s: %s twice", f, re)
					}
					n = i
				}
			}
			if n < 1 || n+1 >= len(lines) {
				t.Errorf("%s: no %s", f, re)
				return -1
			}
			return n
		}
		if n := at(what); n > 0 {
			if !strings.Contains(lines[n], "taf") {
				t.Errorf("%s: the items line doesn't name a taf", f)
			}
			if !strings.Contains(lines[n-1], "<strong>") || !strings.Contains(lines[n+1], "Telegram") {
				t.Errorf("%s: the items line isn't between the taf's work and Doors", f)
			}
		}
		if n := at(kept); n > 0 {
			for _, want := range []string{"30", "10", "35", "tafs"} {
				if !strings.Contains(lines[n], want) {
					t.Errorf("%s: the items kept line lacks %q", f, want)
				}
			}
			if !strings.Contains(lines[n-1], "35") || !strings.Contains(lines[n+1], "planque") {
				t.Errorf("%s: the items kept line isn't between the files a taf delivers and planque's record", f)
			}
		}
	}
}
