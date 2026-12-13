package pages

import (
	"encoding/json"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"
)

// Download my data and Export my chats both carry the items the person can see and the cases of the
// tafs they manage (tafs cloud's exportData feeds both; the download's zip has tafs/items.json and
// tafs/doors/). Every language's /privacy said only Export my chats did. The section must not say so
// again in any language: testdata holds each language's old sentence, and the section's last sentence
// in English says both. Plant: the old English or French sentence put back fails.
func TestPrivacySaysBothDownloadsHoldItemsAndCases(t *testing.T) {
	raw, err := os.ReadFile(filepath.Join("testdata", "privacy_export_also_old.json"))
	if err != nil {
		t.Fatal(err)
	}
	var old map[string]string
	if err := json.Unmarshal(raw, &old); err != nil {
		t.Fatal(err)
	}
	section := regexp.MustCompile(`(?s)<h3 id="export-chats">.*?</p>`)
	files, err := filepath.Glob("*privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	seen := 0
	for _, f := range files {
		if strings.Contains(f, "tafs_privacy") {
			continue
		}
		lang := strings.TrimSuffix(strings.TrimSuffix(f, "privacy.templ"), "_")
		if lang == "" {
			lang = "en"
		}
		src, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		sec := section.FindString(string(src))
		if sec == "" {
			t.Errorf("%s: no export-chats section", f)
			continue
		}
		was, ok := old[lang]
		if !ok {
			t.Errorf("%s: no old sentence on record for %q", f, lang)
			continue
		}
		seen++
		if strings.Contains(sec, was) {
			t.Errorf("%s: still says only Export my chats holds the items and cases", f)
		}
		if lang == "en" && !strings.Contains(sec, "Either way, the download also holds the items you can see and the cases of the tafs you manage.") {
			t.Errorf("%s: doesn't say both downloads hold the items and cases", f)
		}
	}
	if seen != len(old) {
		t.Errorf("read %d privacy pages, the record has %d languages", seen, len(old))
	}
}
