package pages

import (
	"bytes"
	_ "embed"
	"encoding/json"
)

// PhoneLinesForCustomers is true once a phone line a taf answers is charged
// to customers' accounts in credits: a month's credits with call minutes
// included, then a rate a minute (the owner's ask: "get your line for 2000
// credits"). The tafs Terms say so only then. It's page first, like the
// browser's minutes: phone_lines.json turns true, and that deploy is live,
// before any line that isn't KIFF's own or a test account is charged. That
// change also moves the tafs Terms' "Last updated" line in every language to
// its own day.
var PhoneLinesForCustomers = mustPhoneLines(phoneLinesJSON).Customers

// phone_lines.json holds the switch and, per language, the Terms sentence.
// Each part of the sentence must rest on tafs cloud's line billing before the
// switch turns true: the month's credits and included minutes are the ones
// the Card shows (the line's offer, per country and type), taken at the claim
// and then on the claim's day of each month, or the 28th for a claim on the
// 29th, 30th or 31st; no line is claimed when the balance can't cover the
// first month, even with the Card approved (the credits are held before the
// claim, and the hold becomes the charge only once the claim succeeds);
// included minutes don't carry over; calls are counted by
// the second; past the included minutes, 20 credits a minute, rounded up to a
// whole credit once per call; with no credits left, calls go to voicemail; and
// when the credits can't cover the next month, 7 days of voicemail only, then
// the number is released.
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
// first; no live call is recorded; a voicemail's audio stays in us-east-1
// and is deleted once Amazon Transcribe has written it down, with the
// bucket's 1-day expiry behind it; the case in tafs cloud holds the text and
// the caller's last 4 digits; KIFF's mail service (chutchut) keeps the call's
// record with the full number like a mail door's message, 30 days or with
// its case; and Amazon Connect keeps its contact record for its default 24
// months. A live call reaches Amazon Connect through an Amazon Chime SDK
// Voice Connector, and its voice is answered by Microsoft's voice service in
// the EU, as for voice in tafs. It says nothing about training: that waits
// until the AI services opt-out and Microsoft's handling of the audio are
// both read.
//
//go:embed phone_privacy.json
var phonePrivacyJSON []byte

type phonePrivacyItem struct {
	Label   string `json:"label"`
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
		if it.Label == "" || it.Text == "" || it.Sharing == "" || it.Kept == "" {
			panic("pages: phone_privacy.json: " + lang + " is missing a field")
		}
	}
	if _, ok := m["en"]; !ok {
		panic("pages: phone_privacy.json: no English")
	}
	return m
}

// phonePrivacyWords is /tafs/privacy's phone line words in lang, falling back
// to English. The page shows them only while PhoneLinesForCustomers is true.
func phonePrivacyWords(lang string) phonePrivacyItem {
	if it, ok := phonePrivacyText[lang]; ok {
		return it
	}
	return phonePrivacyText["en"]
}
