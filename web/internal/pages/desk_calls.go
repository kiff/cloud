package pages

import (
	"bytes"
	_ "embed"
	"encoding/json"
)

// DeskCallsShown is true once KIFF's own privacy desk numbers in Colombia and
// Ecuador are published: /privacy's contact section then says how a call to
// them is handled. It turns true in the same step as the numbers, and only
// once the live assistant's checks hold: it answers on Amazon Connect's own
// AI in us-east-1 with no recording, its text log masks card and bank
// numbers and is kept 7 days, no transferred call is recorded, and no
// greeting is in a voicemail's text. Until then nothing here is served.
var DeskCallsShown = mustDeskCalls(deskCallsJSON).Shown

//go:embed desk_calls.json
var deskCallsJSON []byte

type deskCalls struct {
	Shown bool              `json:"shown"`
	Words map[string]string `json:"words"`
}

var deskCallsText = mustDeskCalls(deskCallsJSON).Words

func mustDeskCalls(b []byte) deskCalls {
	var d deskCalls
	dec := json.NewDecoder(bytes.NewReader(b))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&d); err != nil {
		panic("pages: desk_calls.json: " + err.Error())
	}
	for _, lang := range []string{"en", "es"} {
		if d.Words[lang] == "" {
			panic("pages: desk_calls.json: no " + lang + " words")
		}
	}
	return d
}

// deskCallsWords is /privacy's desk-calls paragraph in lang, or English's
// where lang has none yet. Every language is written before the switch turns
// on: TestDeskCallsParagraph fails a shown page without its own words.
func deskCallsWords(lang string) string {
	if w := deskCallsText[lang]; w != "" {
		return w
	}
	return deskCallsText["en"]
}
