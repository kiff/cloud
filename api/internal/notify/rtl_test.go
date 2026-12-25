package notify

import (
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/words"
)

// Every email in a right-to-left language says so on its body and its tables, not only on <html>, which webmail
// drops; KIFF in the subject and the zone's city are isolated; and a date and a place in Arabic, Persian and Urdu take
// the Arabic comma, never a Latin one.
func TestARightToLeftEmailIsMarkedWhereWebmailKeepsIt(t *testing.T) {
	at := time.Date(2026, 12, 6, 11, 18, 0, 0, time.UTC)
	paris, _ := time.LoadLocation("Europe/Paris")
	for _, lang := range []words.Lang{"ar", "he", "ur", "fa"} {
		l := string(lang)
		pages := map[string]string{}
		_, _, h, err := renderSignInCode("483 920", lang, CodeAsked{At: at, Browser: "Chrome", Country: "FR"})
		pages["code"] = h
		if err != nil {
			t.Fatal(err)
		}
		nd := sampleNewDevice(t)
		nd.Lang, nd.At, nd.Zone, nd.City, nd.Country = lang, at, paris, "Haguenau", "FR"
		_, ndText, h, err := renderNewDevice(nd)
		if err != nil {
			t.Fatal(err)
		}
		pages["new device"] = h
		held := heldForTest()
		held.Lang = lang
		_, _, h, err = renderHeld(held)
		if err != nil {
			t.Fatal(err)
		}
		pages["held"] = h
		_, _, pages["invite"] = renderInvite(MemberInvite{Account: "Acme", Role: "admin", AcceptURL: "https://app.kiff.dev/invite/abc", ExpiresAt: at.Add(72 * time.Hour), Lang: lang})
		e := words.AccountEmailFor(lang)
		if pages["suspended"], err = renderLayout(mail{Lang: lang, Title: e.SuspendedSubject, Lead: e.SuspendedBody}); err != nil {
			t.Fatal(err)
		}
		for name, page := range pages {
			if !strings.Contains(page, `lang="`+l+`"`) {
				continue // not in this language yet: laid out in the language its words are in
			}
			for _, want := range []string{`<body dir="rtl" lang="` + l + `"`, `<table role="presentation" dir="rtl" lang="` + l + `"`, `max-width:560px`} {
				if !strings.Contains(page, want) {
					t.Errorf("%s %s: no %q", l, name, want)
				}
			}
			// The logo's and the buttons' gaps sit on the side the words read toward.
			if strings.Contains(page, "margin:0 8px 0 0") || strings.Contains(page, "margin:0 8px 8px 0") {
				t.Errorf("%s %s: a gap on the left-to-right side", l, name)
			}
			if strings.Count(page, `dir="rtl"`) < 4 {
				t.Errorf("%s %s: the direction is on fewer than the html, body and two tables", l, name)
			}
		}
		// The rows' values keep their own direction, and the code reads left to right.
		if strings.Contains(pages["new device"], `lang="`+l+`"`) && !strings.Contains(pages["new device"], "<bdi>") {
			t.Errorf("%s new device: the rows' values aren't isolated", l)
		}
		if strings.Contains(pages["code"], `lang="`+l+`"`) && !strings.Contains(pages["code"], `<td dir="ltr"`) {
			t.Errorf("%s code: the code isn't left to right", l)
		}
		// KIFF in the subject and the zone's city are isolated, the city in the reader's own language.
		ndSubject, _, _, _ := renderNewDevice(nd)
		if strings.Contains(pages["new device"], `lang="`+l+`"`) {
			if !strings.Contains(ndSubject, "\u2068KIFF\u2069") {
				t.Errorf("%s new device: KIFF isn't isolated in the subject %q", l, ndSubject)
			}
			if paris := map[string]string{"ar": "باريس", "he": "פריז", "ur": "پیرس", "dv": "Paris"}[l]; paris == "" || !strings.Contains(ndText, "\u2068"+paris+"\u2069") {
				t.Errorf("%s new device: the zone's city isn't isolated:\n%s", l, ndText)
			}
		}
		if l == "he" || !strings.Contains(pages["new device"], `lang="`+l+`"`) {
			continue // Hebrew writes ","; a language without the email's lines yet gets English's
		}
		if !strings.Contains(ndText, "2026، ") || !strings.Contains(ndText, "Haguenau، ") {
			t.Errorf("%s new device: a Latin comma in the date or the place:\n%s", l, ndText)
		}
	}
}
