package pages

import (
	"encoding/json"
	"fmt"
)

// TafsAppDescription is tafs's official description, used the same way
// everywhere: the site's structured data, llms.txt and the stores'
// listings.
const TafsAppDescription = "tafs is an AI agent app for businesses, made by KIFF. Its agents do routine work in the apps you already use, such as email, customer replies, lead follow-up and scheduling, each within limits you set on its Card, and anything outside those limits waits for your yes."

// TafsAppJSONLD is the tafs app's structured data (schema.org
// SoftwareApplication), for the head of /tafs, /tafs/download and
// /tafs/pricing, beside the site's KIFF Organization, which publishes it. Its
// offers are today's plans from the prices above, VAT included; its sameAs are
// the store listings that are live (Google Play, and the App Store once
// appStoreLive). Nothing in it is a rating, a review or a claim the pages
// don't make.
func TafsAppJSONLD(playURL string, appStoreLive bool) string {
	offer := func(name string, cents, credits int) map[string]any {
		return map[string]any{
			"@type":         "Offer",
			"name":          name,
			"price":         fmt.Sprintf("%d.%02d", cents/100, cents%100),
			"priceCurrency": "EUR",
			"description":   fmt.Sprintf("A month, VAT included, with %d credits a month.", credits),
			"url":           "https://kiff.dev/tafs/pricing",
		}
	}
	var sameAs []string
	if playURL != "" {
		sameAs = append(sameAs, playURL)
	}
	if appStoreLive {
		sameAs = append(sameAs, AppStoreURL)
	}
	app := map[string]any{
		"@context":            "https://schema.org",
		"@type":               "SoftwareApplication",
		"@id":                 "https://kiff.dev/tafs#app",
		"name":                "tafs",
		"applicationCategory": "BusinessApplication",
		"operatingSystem":     "iOS, iPadOS, Android, macOS, Windows, Linux",
		"url":                 "https://kiff.dev/tafs",
		"downloadUrl":         "https://kiff.dev/tafs/download",
		"description":         TafsAppDescription,
		"publisher":           map[string]any{"@type": "Organization", "@id": "https://kiff.dev/#org", "name": "KIFF"},
		"offers": []any{
			offer("Solo", TafsSoloCents, TafsSoloCredits),
			offer("Solo Plus", TafsSoloPlusCents, TafsSoloPlusCredits),
			offer("Solo Max", TafsSoloMaxCents, TafsSoloMaxCredits),
		},
	}
	if len(sameAs) > 0 {
		app["sameAs"] = sameAs
	}
	b, _ := json.Marshal(app)
	return string(b)
}

// TafsAskJSONLD is /tafs's questions (tafs_ask.go) as schema.org FAQPage
// structured data, in lang: the same five questions and answers the page
// shows, word for word.
func TafsAskJSONLD(lang string) string {
	a, ok := tafsAsks[lang]
	if !ok {
		return ""
	}
	qs := make([]map[string]any, 0, len(a.QA))
	for _, qa := range a.QA {
		qs = append(qs, map[string]any{
			"@type":          "Question",
			"name":           qa[0],
			"acceptedAnswer": map[string]any{"@type": "Answer", "text": qa[1]},
		})
	}
	b, err := json.Marshal(map[string]any{
		"@context":   "https://schema.org",
		"@type":      "FAQPage",
		"@id":        "https://kiff.dev/tafs#questions",
		"inLanguage": lang,
		"mainEntity": qs,
	})
	if err != nil {
		return ""
	}
	return string(b)
}
