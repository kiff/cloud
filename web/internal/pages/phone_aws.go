package pages

import (
	"bytes"
	_ "embed"
	"encoding/json"
)

// phone_aws.json holds, for /subprocessors and the DPA in their 8 languages,
// what Amazon Web Services' row says of a taf's phone line while
// PhoneLinesForCustomers is true: Purpose follows the row's service, Data
// follows the data /subprocessors lists, and USOn replaces the region's last
// sentence, USOff, which says only CloudFront's certificates are in the
// United States. Each part rests on the phone door's design
// (design/2026-12-15-phone-door.md, sections 4 and 4b): Amazon Connect
// carries the calls in us-east-1 and keeps each contact record for its
// default 24 months; a line takes voicemail alone, so no live call is passed
// on unless PhoneLiveCalls; a voicemail's
// audio stays in us-east-1 until Amazon Transcribe has written it down, then
// it's deleted, with the bucket's 1-day expiry behind it; what's written down
// is kept in Ireland. While the switch is off, the rows read as they did
// before, word for word.
//
//go:embed phone_aws.json
var phoneAWSJSON []byte

type phoneAWSItem struct {
	Purpose     string `json:"purpose"`
	Data        string `json:"data"`
	USOn        string `json:"us_on"`
	USOff       string `json:"us_off"`
	LivePurpose string `json:"live_purpose"`
	LiveData    string `json:"live_data"`
	USLive      string `json:"us_live"`
}

var phoneAWSText = mustPhoneAWS(phoneAWSJSON)

func mustPhoneAWS(b []byte) map[string]phoneAWSItem {
	var m map[string]phoneAWSItem
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		panic("pages: phone_aws.json: " + err.Error())
	}
	for lang, it := range m {
		if it.Purpose == "" || it.Data == "" || it.USOn == "" || it.USOff == "" ||
			it.LivePurpose == "" || it.LiveData == "" || it.USLive == "" {
			panic("pages: phone_aws.json: " + lang + " is missing a part")
		}
	}
	return m
}

// PhoneLiveCalls is whether a taf's phone line can answer calls live. It
// can't yet: a line takes voicemail alone. Live answering is Amazon Connect's
// own AI in us-east-1: Amazon Lex hears the caller, Amazon Q in
// Connect answers with a model AWS runs on Amazon Bedrock, nothing is
// recorded, and the bot's text log is kept 7 days in us-east-1 before tafs
// files the text as the door's case. No other company takes part, so no
// other row names phone lines. It turns on with the live branch's own go,
// and these words with it.
var PhoneLiveCalls = false

// phoneAWSWords is what AWS's row adds for a taf's phone line in lang, or
// nothing while phone lines aren't offered to customers. Live answering's
// parts follow only while PhoneLiveCalls is on.
func phoneAWSWords(lang string) phoneAWSItem {
	if !PhoneLinesForCustomers {
		return phoneAWSItem{}
	}
	it := phoneAWSText[lang]
	if PhoneLiveCalls {
		it.Purpose += it.LivePurpose
		it.Data += it.LiveData
	}
	return it
}

// awsUSWords is the last sentence of AWS's region in lang: what's in the
// United States.
func awsUSWords(lang string) string {
	switch {
	case PhoneLinesForCustomers && PhoneLiveCalls:
		return phoneAWSText[lang].USLive
	case PhoneLinesForCustomers:
		return phoneAWSText[lang].USOn
	}
	return phoneAWSText[lang].USOff
}
