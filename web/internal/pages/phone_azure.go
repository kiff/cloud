package pages

import (
	"bytes"
	_ "embed"
	"encoding/json"
)

// phone_azure.json holds, for /subprocessors and the DPA in their 8
// languages, what Microsoft's speech row adds for a taf's phone line while
// PhoneLinesForCustomers is true: Purpose follows the row's service, and Data
// follows the data /subprocessors lists. It rests on the owner's ruling of 16
// December: a live call's voice is tafs voice's own relay, Azure Voice Live's
// realtime model in the EU Data Zone (Sweden Central), reached from Amazon
// Connect through Amazon Chime SDK Voice Connector; tafs keeps the call only
// as text. While the switch is off, the row reads as it did before.
//
//go:embed phone_azure.json
var phoneAzureJSON []byte

type phoneAzureItem struct {
	Purpose string `json:"purpose"`
	Data    string `json:"data"`
}

var phoneAzureText = mustPhoneAzure(phoneAzureJSON)

func mustPhoneAzure(b []byte) map[string]phoneAzureItem {
	var m map[string]phoneAzureItem
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err := d.Decode(&m); err != nil {
		panic("pages: phone_azure.json: " + err.Error())
	}
	for lang, it := range m {
		if it.Purpose == "" || it.Data == "" {
			panic("pages: phone_azure.json: " + lang + " is missing a part")
		}
	}
	return m
}

// PhoneLiveCalls is whether a taf's phone line answers live calls through
// Microsoft's voice service. It doesn't yet: a line takes voicemail alone
// (Amazon Connect records, Amazon Transcribe writes it down), so Microsoft's
// row says nothing of phone lines even once they're offered to customers. It
// turns on in the change that builds the live voice layer, with its words.
var PhoneLiveCalls = false

// phoneAzureWords is what Microsoft's speech row adds for a taf's phone line in
// lang, or nothing while phone lines aren't offered to customers or don't
// answer live calls.
func phoneAzureWords(lang string) phoneAzureItem {
	if !PhoneLinesForCustomers || !PhoneLiveCalls {
		return phoneAzureItem{}
	}
	return phoneAzureText[lang]
}
