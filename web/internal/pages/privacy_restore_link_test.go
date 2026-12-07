package pages

import (
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Every language's /privacy, and /security where it's written, say that an account deleted in
// Settings or with an API key comes back by the emailed link. The sentence
// is the one that names Settings a second time and an API key: in every
// language they're kept in Latin letters, so they're checked without
// reading the language. Plant: the de sentence removed from both pages fails
// (before this test, nothing did, as the two pages still matched).
func TestEveryLanguageSaysTheRestoreLink(t *testing.T) {
	files, err := filepath.Glob("*privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	item := regexp.MustCompile(`(?s)<li>(?:[^<]|<(?:[^/]|/[^l]))*?mailto:privacy@kiff\.dev.*?</li>`)
	deletion := regexp.MustCompile(`(?s)<h3 id="deletion">.*?<h3 `)
	n, secs := 0, 0
	for _, f := range files {
		if strings.Contains(f, "tafs_privacy") {
			continue
		}
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		var li string
		for _, x := range item.FindAllString(string(raw), -1) {
			if strings.Contains(x, "Settings → Data &amp; deletion") {
				li = x
			}
		}
		if li == "" {
			t.Errorf("%s: no deletion item", f)
			continue
		}
		if strings.Count(li, "Settings") != 2 || strings.Count(li, "API") != 1 {
			t.Errorf("%s: the deletion item doesn't say the link restore for Settings and API-key deletions (Settings %d times, API %d)", f, strings.Count(li, "Settings"), strings.Count(li, "API"))
		}
		sec := strings.TrimSuffix(f, "privacy.templ") + "security.templ"
		sb, err := os.ReadFile(sec)
		if os.IsNotExist(err) {
			n++ // /security is written in 8 languages; the others link the English
			continue
		}
		if err != nil {
			t.Fatal(err)
		}
		secs++
		if d := deletion.FindString(string(sb)); !strings.Contains(d, "API") {
			t.Errorf("%s: the deletion section doesn't say the link restore for an API-key deletion", sec)
		}
		n++
	}
	if n < 49 || secs < 8 {
		t.Errorf("%d languages' /privacy and %d /security checked, want 49 and 8", n, secs)
	}
}
