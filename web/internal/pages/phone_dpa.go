package pages

import (
	"bytes"
	_ "embed"
	"encoding/json"
)

// phone_dpa.json holds, for the DPA in its 8 languages, Annex 4's row for a
// taf's phone line while PhoneLinesForCustomers is true. It says what the
// served /tafs/privacy retention line says: the text kept as the door's case
// with the last 4 digits, the call's record with the full number in KIFF's
// phone service (chutchut, eu-west-1) for 30 days or as long as its case, a
// voicemail's recording until it's written down, the keyed-hash day count for
// two days, and Amazon Web Services' own call record for 24 months. Live
// holds what each part adds while PhoneLiveCalls is on (phone_aws.go).
//
//go:embed phone_dpa.json
var phoneDPAJSON []byte

type phoneDPAItem struct {
	Data     string       `json:"data"`
	Where    string       `json:"where"`
	Contains string       `json:"contains"`
	Kept     string       `json:"kept"`
	Live     phoneDPALive `json:"live"`
}

type phoneDPALive struct {
	Where    string `json:"where"`
	Contains string `json:"contains"`
	Kept     string `json:"kept"`
}

var phoneDPAText = mustPhoneDPA(phoneDPAJSON)

func mustPhoneDPA(b []byte) map[string]phoneDPAItem {
	var m map[string]phoneDPAItem
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		panic("pages: phone_dpa.json: " + err.Error())
	}
	for lang, it := range m {
		if it.Data == "" || it.Where == "" || it.Contains == "" || it.Kept == "" ||
			it.Live.Where == "" || it.Live.Contains == "" || it.Live.Kept == "" {
			panic("pages: phone_dpa.json: " + lang + " is missing a part")
		}
	}
	return m
}

// phoneDPAWords is Annex 4's phone-line row in lang. The DPA draws it only
// while PhoneLinesForCustomers is true; live answering's parts follow only
// while PhoneLiveCalls is on.
func phoneDPAWords(lang string) phoneDPAItem {
	it := phoneDPAText[lang]
	if PhoneLiveCalls {
		it.Where += it.Live.Where
		it.Contains += it.Live.Contains
		it.Kept += it.Live.Kept
	}
	return it
}
