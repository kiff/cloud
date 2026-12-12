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

// tafs Privacy says what the tafs service keeps for a door from another application today: each
// key by the SHA-256 of the whole key with the owner's name for it, its last four characters,
// when it was made and last used, and when and by whom it was revoked, never the key itself;
// the last 20 revoked keys' records stay on the door; Coach's draft 7 days; each accepted
// request 30 days (at most 20 fields of 4,000 characters, with its Idempotency-Key and any
// correlation_id); once the door or taf is removed its
// requests can no longer be read and are deleted shortly after, and deleting the account deletes
// them too, while a request accepted before the change went live keeps its full 30 days; a
// refused request keeps nothing.
func TestTafsPrivacyNamesWhatAnAPIDoorKeeps(t *testing.T) {
	var b bytes.Buffer
	if err := TafsPrivacy().Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	s := strings.ReplaceAll(b.String(), "&#39;", "'")
	for _, want := range []string{
		"<strong>From another application:</strong>",
		"keeps each of its keys by a fingerprint of the whole key",
		"its last four characters, when it was made and last used, and when and by whom it was revoked",
		"never the key itself, which is shown once, on your phone",
		"the last 20 revoked keys keep their name and last four characters on the door",
		"A door Coach drafts for your yes is kept 7 days.",
		"Each request the tafs service accepts is kept 30 days",
		"(at most 20, of up to 4,000 characters each), the label it sent so the same request never runs twice, its own reference for the request if it sent one, the run it started",
		"When you remove the door or the taf, its requests can no longer be read and are deleted shortly after; deleting your account deletes them too.",
		"A request accepted on or before 10 December 2026 is kept its full 30 days.",
		"A refused request keeps nothing.",
	} {
		if !strings.Contains(s, want) {
			t.Errorf("/tafs/privacy lacks %q", want)
		}
	}
}

// Every language has the line once, right after its Doors line, with the same numbers and the
// date from which removing the door or taf deletes its requests.
func TestTafsPrivacyAPIDoorsInEveryLanguage(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	if len(files) != len(cardLimitsRefused) {
		t.Fatalf("%d tafs privacy pages, %d languages known", len(files), len(cardLimitsRefused))
	}
	line := regexp.MustCompile(`^\s*<li id="api-doors"><strong>[^<]+</strong> [^<{}]+</li>$`)
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		lines := strings.Split(string(raw), "\n")
		n := -1
		for i, l := range lines {
			if strings.Contains(l, `id="api-doors"`) {
				if n >= 0 {
					t.Errorf("%s: the API doors line twice", f)
				}
				n = i
			}
		}
		if n < 1 {
			t.Errorf("%s: no API doors line", f)
			continue
		}
		if !line.MatchString(lines[n]) {
			t.Errorf("%s: the API doors line isn't one plain item", f)
		}
		if !strings.Contains(lines[n-1], "doorCasesText(") {
			t.Errorf("%s: the API doors line isn't right after Doors", f)
		}
		for _, num := range []string{"20", "7", "30", "taf", "10", "2026"} {
			if !strings.Contains(lines[n], num) {
				t.Errorf("%s: the API doors line lacks %q", f, num)
			}
		}
		if !regexp.MustCompile(`4[.,  ]?000`).MatchString(lines[n]) {
			t.Errorf("%s: the API doors line lacks the 4,000 characters", f)
		}
	}
}
