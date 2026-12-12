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

// /tafs/privacy names "Download my data" only once the app's row is there
// for everyone. data_export.json flips with that release, not before.
// Download my data is offered in every app since tafs cloud's TAFS_DATA_EXPORT
// went on, with every part of the download live (the account's record named in
// README.txt from a device session), so the page names it.
func TestDataExportIsOnAsShipped(t *testing.T) {
	if !mustDataExport(dataExportJSON) {
		t.Error(`data_export.json says shown: false, but the apps' Download my data row is live`)
	}
}

func TestDataExportSwitchRefusesAnythingElse(t *testing.T) {
	for _, bad := range []string{`{}`, `{"shown": "yes"}`, `{"shown": false, "extra": 1}`, `true`, ``} {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%q was accepted", bad)
				}
			}()
			mustDataExport([]byte(bad))
		}()
	}
}

// Every language's page asks for its own words, never the English fallback:
// the rights paragraph ends with dataExportRights, and the kept item closes the
// retention list. Each language has today's sentence and both new lines.
func TestEveryPrivacyLanguageHasDataExportWords(t *testing.T) {
	files, err := filepath.Glob("*tafs_privacy.templ")
	if err != nil || len(files) == 0 {
		t.Fatal("no privacy templates found")
	}
	if len(dataExportText) != len(files) || len(dataExportNow) != len(files) {
		t.Errorf("%d languages of words and %d of today's sentences for %d pages", len(dataExportText), len(dataExportNow), len(files))
	}
	rights := regexp.MustCompile(`\{ dataExportRights\("([a-z-]+)"\) \}</p>`)
	kept := regexp.MustCompile(`if DataExportShown \{\s*<li>\{ dataExportWords\("([a-z-]+)"\)\.Kept \}</li>\s*\}\s*</ul>`)
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		s := string(b)
		r := rights.FindAllStringSubmatch(s, -1)
		if len(r) != 1 || strings.Count(s, "dataExportRights(") != 1 {
			t.Errorf("%s: want the rights paragraph to end with dataExportRights, once", f)
			continue
		}
		at := strings.Index(s, `<section id="retention">`)
		k := kept.FindAllStringSubmatch(s[max(at, 0):], -1)
		if at < 0 || len(k) != 1 || strings.Count(s, "dataExportWords(") != 1 || kept.FindStringIndex(s[at:])[0] > strings.Index(s[at:], "</ul>") {
			t.Errorf("%s: want the kept item to close the retention list, once", f)
			continue
		}
		lang := r[0][1]
		if k[0][1] != lang {
			t.Errorf("%s: rights in %q, kept in %q", f, lang, k[0][1])
		}
		w, ok := dataExportText[lang]
		if !ok || w.Rights == "" || w.Kept == "" || dataExportNow[lang] == "" {
			t.Errorf("%s: no Download my data words for %q", f, lang)
		}
	}
}

// The English lines say only what is true: what the download holds, and that
// it and its record go 24 hours after the request.
func TestDataExportEnglishSaysWhatIsTrue(t *testing.T) {
	w := dataExportText["en"]
	for _, want := range []string{"Account → Download my data", "your chats and notes", "your approvals and devices", "what your role lets you see", "in one download"} {
		if !strings.Contains(w.Rights, want) {
			t.Errorf("the English rights line lacks %q", want)
		}
	}
	for _, want := range []string{"the file and the record of your request", "24 hours from when you asked", "then deleted automatically, within a few days"} {
		if !strings.Contains(w.Kept, want) {
			t.Errorf("the English kept item lacks %q", want)
		}
	}
	for lang, w := range dataExportText {
		for _, s := range []string{w.Rights, w.Kept} {
			if strings.Contains(strings.ToLower(s), "files") {
				t.Errorf("%s: the download holds no files of yours; %q", lang, s)
			}
		}
	}
}

func TestDataExportShowsOnlyWhenOn(t *testing.T) {
	saved := DataExportShown
	defer func() { DataExportShown = saved }()
	for _, p := range []struct {
		lang, old, near string
		page            templ.Component
	}{
		{"en", "In the app, Account → Export my chats downloads your own chats and notes.", "within the first month.", TafsPrivacy()},
		{"fr", "Dans l'app, Compte → Exporter mes chats télécharge vos propres chats et vos notes.", "nous vous le disons dans le premier mois.", TafsPrivacyFR()},
	} {
		render := func() string {
			var b bytes.Buffer
			if err := p.page.Render(context.Background(), &b); err != nil {
				t.Fatal(err)
			}
			return strings.ReplaceAll(b.String(), "&#39;", "'")
		}
		w := dataExportText[p.lang]
		DataExportShown = false
		off := render()
		if p.old != dataExportNow[p.lang] || !strings.Contains(off, p.near+" "+p.old+"</p>") {
			t.Errorf("%s: with the switch off, today's sentence isn't where it was", p.lang)
		}
		if strings.Contains(off, w.Rights) || strings.Contains(off, w.Kept) {
			t.Errorf("%s: the page names Download my data while it's off", p.lang)
		}
		DataExportShown = true
		on := render()
		if !strings.Contains(on, p.near+" "+w.Rights+"</p>") || strings.Contains(on, p.old) {
			t.Errorf("%s: with the switch on, the rights line doesn't replace today's sentence", p.lang)
		}
		if !strings.Contains(on, "<li>"+w.Kept+"</li></ul>") {
			t.Errorf("%s: with the switch on, the kept item doesn't close the retention list", p.lang)
		}
	}
}
