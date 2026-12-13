package handlers

import (
	"fmt"
	"html"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/pages"
)

// /tafs's last screen is its five questions, in each language /tafs speaks,
// and the page's FAQPage data says the same questions and answers, word for
// word, beside the tafs app's data.
func TestTheQuestionsAreTafsLastScreen(t *testing.T) {
	o := OfferLinks{PlayURL: "https://play.google.com/store/apps/details?id=dev.kiff.tafs"}
	for _, lang := range []string{"en", "de", "es", "fr", "it", "nl", "pl", "pt"} {
		var body, path string
		if lang == "en" {
			path, body = "/tafs", serveLD(t, Tafs(o), "/tafs", "")
		} else {
			path = "/" + lang + "/tafs"
			body = serveLD(t, Translated(lang, "/tafs", o), path, "")
		}
		qa := pages.TafsAskQA(lang)
		if len(qa) != 5 {
			t.Fatalf("%s: %d questions, want 5", path, len(qa))
		}
		main, foot := strings.Index(body, "</main>"), strings.Index(body, `<footer class="kf">`)
		ask := strings.Index(body, `<section class="fq" id="questions"`)
		if ask < main || ask > foot {
			t.Errorf("%s: the questions aren't between the screens and the footer (%d, %d, %d)", path, main, ask, foot)
		}
		for i, q := range qa {
			if !strings.Contains(body, html.EscapeString(q[0])) || !strings.Contains(body, html.EscapeString(q[1])) {
				t.Errorf("%s: question %d isn't on the page as written", path, i+1)
			}
		}
		if strings.Count(body, `<details class="fq-q"`) != 5 {
			t.Errorf("%s: want five question cards", path)
		}
		if i := strings.Index(body, `<details class="fq-q"`); i < 0 {
			t.Errorf("%s: no question card", path)
		} else if tag := body[i : i+strings.Index(body[i:], ">")]; !strings.HasSuffix(tag, " open") {
			t.Errorf("%s: the first question isn't open: %s", path, tag)
		}
		if strings.Count(body, `<details class="fq-q" style="--c:`) != 5 {
			t.Errorf("%s: the question cards lost their colours", path)
		}
		var faq map[string]any
		types := []string{}
		for _, v := range ldObjects(t, body) {
			types = append(types, fmt.Sprint(v["@type"]))
			if v["@type"] == "FAQPage" {
				faq = v
			}
		}
		if faq == nil {
			t.Fatalf("%s: no FAQPage data (types %v)", path, types)
		}
		if faq["inLanguage"] != lang {
			t.Errorf("%s: FAQPage inLanguage %v", path, faq["inLanguage"])
		}
		items, _ := faq["mainEntity"].([]any)
		if len(items) != 5 {
			t.Fatalf("%s: FAQPage has %d questions", path, len(items))
		}
		for i, it := range items {
			m := it.(map[string]any)
			ans := m["acceptedAnswer"].(map[string]any)
			if m["name"] != qa[i][0] || ans["text"] != qa[i][1] {
				t.Errorf("%s: FAQPage question %d differs from the page's", path, i+1)
			}
		}
		var app map[string]any
		for _, v := range ldObjects(t, body) {
			if v["@type"] == "SoftwareApplication" {
				app = v
			}
		}
		if app == nil {
			t.Fatalf("%s: the FAQPage replaced the app's data (types %v)", path, types)
		}
		// The app's data is in the page's language too.
		if app["inLanguage"] != lang {
			t.Errorf("%s: the app's data is in %v", path, app["inLanguage"])
		}
		if lang == "en" && app["description"] != pages.TafsAppDescription {
			t.Errorf("%s: the app's description isn't the official one", path)
		}
		if lang != "en" && app["description"] == pages.TafsAppDescription {
			t.Errorf("%s: the app's description is still English", path)
		}
	}
	// The download page carries the app's data, and no questions.
	for _, v := range ldObjects(t, serveLD(t, Download(o, false), "/tafs/download", "")) {
		if v["@type"] == "FAQPage" {
			t.Error("/tafs/download carries the FAQPage data")
		}
	}
}

// Each desk's page serves in English and in each of /tafs's languages, with
// its giant word, what it may do (two ✓, two ?), its day in three steps, and
// a language row to the same desk. Refunds and Growth say first that they
// aren't running yet.
func TestEachDeskPageSaysWhatItDoesToday(t *testing.T) {
	o := OfferLinks{}
	for _, slug := range pages.TafsDeskSlugs {
		for _, lang := range []string{"en", "de", "es", "fr", "it", "nl", "pl", "pt"} {
			page := "/tafs/desks/" + slug
			var body, path string
			if lang == "en" {
				path, body = page, serveLD(t, TafsDesk(slug), page, "")
			} else {
				path = "/" + lang + page
				body = serveLD(t, Translated(lang, page, o), path, "")
			}
			d, ok := pages.TafsDeskFor(lang, slug)
			if !ok {
				t.Fatalf("%s: no words", path)
			}
			for _, want := range []string{
				`<h1 class="dk-word">` + html.EscapeString(d[0]) + `</h1>`,
				`<p class="dk-lead">` + html.EscapeString(d[1]) + `</p>`,
				`href="` + page + `" hreflang="en" lang="en"`,
			} {
				if !strings.Contains(body, want) {
					t.Errorf("%s: missing %s", path, want)
				}
			}
			if n := strings.Count(body, `class="dk-dot dk-ok"`); n != 2 {
				t.Errorf("%s: %d ✓ rows, want 2", path, n)
			}
			if n := strings.Count(body, `class="dk-dot dk-ask"`); n != 2 {
				t.Errorf("%s: %d ? rows, want 2", path, n)
			}
			if n := strings.Count(body, `<span class="dk-n"`); n != 3 {
				t.Errorf("%s: %d steps, want 3", path, n)
			}
			if lang == "en" && slug != "support" && !strings.HasPrefix(d[1], "Coming next, not running yet.") {
				t.Errorf("%s: a desk that isn't running doesn't say so first: %q", path, d[1])
			}
			// Every answer to a customer waits for a person today (tafs cloud
			// holds a reply to any address that isn't paired), so the Support
			// page says a person sends it, never that the taf answers alone.
			if lang == "en" && slug == "support" {
				for _, want := range []string{"a person at KIFF reads it and sends it", "Every answer, until a person at KIFF sends it", "Nothing goes out on its own."} {
					if !strings.Contains(body, html.EscapeString(want)) {
						t.Errorf("%s: missing %q", path, want)
					}
				}
			}
			if strings.Contains(strings.ToLower(body), "tested") {
				t.Errorf("%s: says tested", path)
			}
		}
	}
}
