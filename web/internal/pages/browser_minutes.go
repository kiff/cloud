package pages

import (
	_ "embed"
	"encoding/json"
)

// BrowserMinutesForCustomers is true once the browser KIFF runs for a taf
// (planque's hosted browser) charges customers' accounts for its minutes:
// KIFF holds a session's credits before it starts and counts them once when
// it closes (meter.BrowserCredits, meter.SweepBrowserHolds). The tafs Terms say
// so only then. It's page first, like voice: browser_minutes.json turns true,
// and that deploy is live, before PLANQUE_BROWSER_HOLDS is on for any account
// that isn't a test account. That change also moves the tafs Terms' "Last
// updated" line in every language to its own day.
var BrowserMinutesForCustomers = mustBrowserMinutes(browserMinutesJSON).Customers

// browser_minutes.json holds the switch and, per language, the Terms
// sentence and the line after Coach's. Each part rests on KIFF's code: 1
// credit a minute (meter.BrowserCreditsPerMinute), counted by the second; a
// run's browser seconds added to its AI credits and the total rounded up once
// per run, as the owner ruled (d-2026-12-15-owner-browser-rate), so these
// words ship in the same release as KIFF's per-run rounding; the credits
// held before each session starts (POST /v1/browser/holds, still the
// session's whole bound, rounded up), only the seconds used counted at the
// end (the settle, at most the bound), no session when the credits can't pay
// for it (the check and the hold refuse), and none of a run's browser time
// counted when the run failed on our side, a swept hold's included (the
// owner's yes, 15 Dec). Coach's runs and setting tafs up are free for their AI
// within Coach's fair use, but not for their browser minutes: browser_minutes.json's
// "coach" line says so right after that sentence.
//
//go:embed browser_minutes.json
var browserMinutesJSON []byte

var browserMinutesText = mustBrowserMinutes(browserMinutesJSON).Terms

var browserCoachText = mustBrowserMinutes(browserMinutesJSON).Coach

type browserMinutes struct {
	Customers bool
	Terms     map[string]string
	Coach     map[string]string
}

func mustBrowserMinutes(b []byte) browserMinutes {
	var v struct {
		Customers *bool             `json:"customers"`
		Terms     map[string]string `json:"terms"`
		Coach     map[string]string `json:"coach"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Customers == nil || len(v.Terms) == 0 || len(v.Coach) != len(v.Terms) {
		panic("pages: browser_minutes.json: want {\"customers\": true|false, \"terms\": {lang: sentence}, \"coach\": {lang: sentence}}, a coach line for each language")
	}
	return browserMinutes{*v.Customers, v.Terms, v.Coach}
}

// browserTermsWords is the tafs Terms' browser minutes sentence in lang,
// with its leading space, or nothing while the browser's minutes aren't
// charged to customers.
func browserTermsWords(lang string) string {
	if !BrowserMinutesForCustomers {
		return ""
	}
	w, ok := browserMinutesText[lang]
	if !ok {
		w = browserMinutesText["en"]
	}
	if lang == "ja" || lang == "zh" {
		return w
	}
	return " " + w
}

// browserCoachWords is the line after the tafs Terms' Coach sentence in lang,
// with its leading space (none in Japanese and Chinese): Coach's and setup's
// browser minutes aren't within Coach's fair use. Nothing while the browser's
// minutes aren't charged to customers.
func browserCoachWords(lang string) string {
	if !BrowserMinutesForCustomers {
		return ""
	}
	w, ok := browserCoachText[lang]
	if !ok {
		w = browserCoachText["en"]
	}
	if lang == "ja" || lang == "zh" {
		return w
	}
	return " " + w
}
