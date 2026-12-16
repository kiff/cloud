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
// default 24 months; Amazon Chime SDK Voice Connector passes a live call on
// to Microsoft's voice service (phone_azure.go); a voicemail's
// audio stays in us-east-1 until Amazon Transcribe has written it down, then
// it's deleted, with the bucket's 1-day expiry behind it; what's written down
// is kept in Ireland. While the switch is off, the rows read as they did
// before, word for word.
//
//go:embed phone_aws.json
var phoneAWSJSON []byte

type phoneAWSItem struct {
	Purpose string `json:"purpose"`
	Data    string `json:"data"`
	USOn    string `json:"us_on"`
	USOff   string `json:"us_off"`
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
		if it.Purpose == "" || it.Data == "" || it.USOn == "" || it.USOff == "" {
			panic("pages: phone_aws.json: " + lang + " is missing a part")
		}
	}
	return m
}

// phoneAWSWords is what AWS's row adds for a taf's phone line in lang, or
// nothing while phone lines aren't offered to customers.
func phoneAWSWords(lang string) phoneAWSItem {
	if !PhoneLinesForCustomers {
		return phoneAWSItem{}
	}
	return phoneAWSText[lang]
}

// awsUSWords is the last sentence of AWS's region in lang: what's in the
// United States.
func awsUSWords(lang string) string {
	if PhoneLinesForCustomers {
		return phoneAWSText[lang].USOn
	}
	return phoneAWSText[lang].USOff
}
