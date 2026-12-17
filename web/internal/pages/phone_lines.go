package pages

import (
	"bytes"
	_ "embed"
	"encoding/json"
)

// PhoneLinesForCustomers is true once a phone line a taf answers is charged
// to customers' accounts in credits (the owner's ask: "get your line for 2000
// credits"); minutes and their rate join the sentence only once a meter
// charges them. The tafs Terms say so only then. It's page first, like the
// browser's minutes: phone_lines.json turns true, and that deploy is live,
// before any line that isn't KIFF's own or a test account is charged. That
// change also moves the tafs Terms' "Last updated" line in every language to
// its own day.
var PhoneLinesForCustomers = mustPhoneLines(phoneLinesJSON).Customers

// phone_lines.json holds the switch and, per language, the Terms sentence.
// Each part of the sentence rests on what tafs cloud and KIFF build today,
// and is true before the switch turns true: the month's credits are the ones
// the Card shows (the line's offer, per country and type), held before the
// claim and taken once the claim succeeds; no line is claimed when the
// balance can't cover the first month, even with the Card approved; and the
// line takes voice messages of up to 3 minutes, which no meter charges. The
// monthly renewal, the minutes' rate and the release of an unpaid line are
// not built, so the sentence says none of them; each comes back with the
// code that does it.
//
//go:embed phone_lines.json
var phoneLinesJSON []byte

var phoneLinesText = mustPhoneLines(phoneLinesJSON).Terms

type phoneLines struct {
	Customers bool
	Terms     map[string]string
}

func mustPhoneLines(b []byte) phoneLines {
	var v struct {
		Customers *bool             `json:"customers"`
		Terms     map[string]string `json:"terms"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Customers == nil || len(v.Terms) == 0 {
		panic("pages: phone_lines.json: want {\"customers\": true|false, \"terms\": {lang: sentence}}")
	}
	return phoneLines{*v.Customers, v.Terms}
}

// phoneTermsWords is the tafs Terms' phone line sentence in lang, with its
// leading space, or nothing while phone lines aren't charged to customers.
func phoneTermsWords(lang string) string {
	if !PhoneLinesForCustomers {
		return ""
	}
	w, ok := phoneLinesText[lang]
	if !ok {
		w = phoneLinesText["en"]
	}
	if lang == "ja" || lang == "zh" {
		return w
	}
	return " " + w
}

// phone_privacy.json holds, per language, what /tafs/privacy says of a phone
// line while PhoneLinesForCustomers is true: Label and Text are the item in
// "What we collect", after Doors; Sharing is the paragraph after the
// companies; Kept is the item in "How long we keep it", after a door's
// cases. Each part rests on the phone door's design
// (design/2026-12-15-phone-door.md, sections 1, 2 and 4): the greeting comes
// first; a line takes voicemail alone, of at most 3 minutes (chutchut's
// call.ts); a voicemail's audio stays in us-east-1 and is deleted once
// Amazon Transcribe has written it down, with the bucket's 1-day expiry
// behind it; the case in tafs cloud holds the text and the caller's last 4
// digits; KIFF's mail service (chutchut) files the call with the full number
// and purges it after 30 days, as it does mail; and Amazon Connect keeps its
// contact record for its default 24 months. Live holds what each part adds
// while PhoneLiveCalls is on (phone_aws.go): Amazon Web Services' AI answers
// in the United States, nothing is recorded, and the text is kept there 7
// days. It says nothing about training: that waits until the AI services
// opt-out is read.
//
//go:embed phone_privacy.json
var phonePrivacyJSON []byte

type phonePrivacyItem struct {
	Label   string           `json:"label"`
	Text    string           `json:"text"`
	Sharing string           `json:"sharing"`
	Kept    string           `json:"kept"`
	Live    phonePrivacyLive `json:"live"`
}

type phonePrivacyLive struct {
	Text    string `json:"text"`
	Sharing string `json:"sharing"`
	Kept    string `json:"kept"`
}

var phonePrivacyText = mustPhonePrivacy(phonePrivacyJSON)

func mustPhonePrivacy(b []byte) map[string]phonePrivacyItem {
	var m map[string]phonePrivacyItem
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		panic("pages: phone_privacy.json: " + err.Error())
	}
	for lang, it := range m {
		if it.Label == "" || it.Text == "" || it.Sharing == "" || it.Kept == "" ||
			it.Live.Text == "" || it.Live.Sharing == "" || it.Live.Kept == "" {
			panic("pages: phone_privacy.json: " + lang + " is missing a field")
		}
	}
	if _, ok := m["en"]; !ok {
		panic("pages: phone_privacy.json: no English")
	}
	return m
}

// phonePrivacyWords is /tafs/privacy's phone line words in lang, falling back
// to English. The page shows them only while PhoneLinesForCustomers is true;
// live answering's parts follow only while PhoneLiveCalls is on.
func phonePrivacyWords(lang string) phonePrivacyItem {
	it, ok := phonePrivacyText[lang]
	if !ok {
		it = phonePrivacyText["en"]
	}
	if PhoneLiveCalls {
		it.Text += it.Live.Text
		it.Sharing += it.Live.Sharing
		it.Kept += it.Live.Kept
	}
	return it
}
