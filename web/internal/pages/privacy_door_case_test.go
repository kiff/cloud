package pages

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// /tafs/privacy says what a door's case keeps, in every language. The Doors item and the
// retention list each give its 30 days and the newest 100 cases per taf (cases.ts CASES_KEPT),
// and each says again, with the 100 a second time, that a case with a reply waiting for the
// owner's Send is kept past them (cases.ts mayDrop). They name no Gmail or Outlook mailbox
// case, which isn't built. The AI section says that a
// reply a taf sends on its own, within its Card, carries a line saying an AI assistant sent it.
func TestTafsPrivacyDoorCases(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	section := func(s, open string) string {
		i := strings.Index(s, open)
		if i < 0 {
			return ""
		}
		j := strings.Index(s[i:], "</section>")
		if j < 0 {
			return ""
		}
		return s[i : i+j]
	}
	n := 0
	for _, f := range files {
		n++
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		i := strings.Index(s, "{ doorMailWords(")
		if i < 0 {
			t.Fatalf("%s: no doorMailWords", f)
		}
		doors := s[strings.LastIndex(s[:i], "<li>"):i]
		ret := section(s, `<section id="retention">`)
		for name, part := range map[string]string{"Doors item": doors, "retention list": ret} {
			for _, want := range []string{"30", "100"} {
				if !strings.Contains(part, want) {
					t.Errorf("%s: the %s lacks %q", f, name, want)
				}
			}
			if strings.Count(part, "100") < 2 {
				t.Errorf("%s: the %s should say a case with a reply waiting for the Send is kept past the newest 100", f, name)
			}
			for _, not := range []string{"Gmail", "Outlook"} {
				if strings.Contains(part, not) {
					t.Errorf("%s: the %s names a %s mailbox case, which isn't built", f, name, not)
				}
			}
		}
		ai := section(s, `<section id="ai">`)
		for _, want := range []string{"Slack", "Telegram", "Solo"} {
			if !strings.Contains(ai, want) {
				t.Errorf("%s: the AI section should name %s for the AI line's bot posts and whose behalf", f, want)
			}
		}
	}
	if n != 49 {
		t.Fatalf("got %d tafs privacy files, want 49", n)
	}
	// The AI line names the taf's company, then the name the account chose to
	// show, then the account's company name: a shown name such as a trading
	// name replaces the company name, on any account.
	en, err := os.ReadFile("tafs_privacy.templ")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(en), "the taf's company where one is set, otherwise the name you choose to show, otherwise your account's company name.") {
		t.Error("tafs_privacy.templ: the AI line's order should be the taf's company, the shown name, then the account's company name")
	}
}
