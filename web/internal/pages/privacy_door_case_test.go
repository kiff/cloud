package pages

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"regexp"
	"strings"
	"testing"

	"github.com/a-h/templ"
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
		m := regexp.MustCompile(`\{ doorMailWords\("([a-z-]+)"\) \}`).FindStringSubmatch(s)
		if m == nil {
			t.Fatalf("%s: no doorMailWords", f)
		}
		lang := m[1]
		w, ok := doorCasesLines[lang]
		if !ok {
			t.Fatalf("%s: no door case lines for %q", f, lang)
		}
		for _, call := range []string{`{ doorCasesText("` + lang + `") }{ doorMailWords("` + lang + `") }`, `{ doorCasesWords("` + lang + `").Kept }`} {
			if !strings.Contains(s, call) {
				t.Errorf("%s: lacks %s", f, call)
			}
		}
		for name, part := range map[string]string{"Doors item": w.Case, "retention list": w.Kept} {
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

// tafs's doors keep cases (DOORS_KEEP_CASES is on), so /tafs/privacy says
// what a case keeps. door_cases.json turns false only with that switch off.
func TestDoorCasesIsOnAsShipped(t *testing.T) {
	if !mustDoorCases(doorCasesJSON) {
		t.Error(`door_cases.json says shown: false while doors keep cases; the page must say what a case keeps`)
	}
	if !DoorCasesShown {
		t.Error("DoorCasesShown is false as built; /tafs/privacy would say nothing of a door's case")
	}
}

func TestDoorCasesSwitchRefusesAnythingElse(t *testing.T) {
	for _, bad := range []string{`{}`, `{"shown": "yes"}`, `{"shown": false, "extra": 1}`, `true`, ``} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%q was accepted", bad)
				}
			}()
			mustDoorCases([]byte(bad))
		}()
	}
}

func TestDoorCasesShowOnlyWhenOn(t *testing.T) {
	saved := DoorCasesShown
	defer func() { DoorCasesShown = saved }()
	for _, p := range []struct {
		lang, before string
		page         templ.Component
	}{
		{"en", "Slack and Telegram carry the messages under their own terms. ", TafsPrivacy()},
		{"ja", "", TafsPrivacyJA()},
	} {
		render := func() string {
			var b bytes.Buffer
			if err := p.page.Render(context.Background(), &b); err != nil {
				t.Fatal(err)
			}
			return strings.ReplaceAll(b.String(), "&#39;", "'")
		}
		w := doorCasesLines[p.lang]
		mail := strings.ReplaceAll(doorMailWords(p.lang), "&#39;", "'")
		DoorCasesShown = false
		off := render()
		if strings.Contains(off, w.Case) || strings.Contains(off, w.Kept) {
			t.Errorf("%s: the page says what a case keeps while doors keep none", p.lang)
		}
		if !strings.Contains(off, p.before+mail) {
			t.Errorf("%s: with the switch off, the Doors item doesn't read as before", p.lang)
		}
		DoorCasesShown = true
		on := render()
		if !strings.Contains(on, p.before+w.Case+mail) {
			t.Errorf("%s: with the switch on, the case sentences aren't before the mail door's", p.lang)
		}
		if !strings.Contains(on, "<li>"+w.Kept+"</li>") {
			t.Errorf("%s: with the switch on, the retention list lacks the cases item", p.lang)
		}
	}
}
