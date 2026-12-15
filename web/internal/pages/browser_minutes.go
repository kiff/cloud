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
// sentence. Each part of the sentence rests on KIFF's code: 1 credit a minute
// (meter.BrowserCreditsPerMinute), part of a minute counted as a whole one
// (meter.BrowserCredits rounds a session's seconds up once), the credits held
// before the session starts (POST /v1/browser/holds), only the seconds used
// counted at the end (the settle, at most the bound), and no session when the
// credits can't pay for it (the check and the hold refuse).
//
//go:embed browser_minutes.json
var browserMinutesJSON []byte

var browserMinutesText = mustBrowserMinutes(browserMinutesJSON).Terms

type browserMinutes struct {
	Customers bool
	Terms     map[string]string
}

func mustBrowserMinutes(b []byte) browserMinutes {
	var v struct {
		Customers *bool             `json:"customers"`
		Terms     map[string]string `json:"terms"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Customers == nil || len(v.Terms) == 0 {
		panic("pages: browser_minutes.json: want {\"customers\": true|false, \"terms\": {lang: sentence}}")
	}
	return browserMinutes{*v.Customers, v.Terms}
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
