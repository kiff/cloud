package pages

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// VoiceForCustomers is true once voice in tafs (a person talking to their
// taf, through tafs cloud's relay to Microsoft Azure's speech service) is
// offered beyond test accounts. /tafs/privacy describes it, and the tafs
// Terms say a voice call uses credits for its minutes, only then. It's page
// first, like the hosted browser: voice.json turns true, and that deploy is
// live, before the relay serves any account that isn't a test account. That
// change also moves the "Last updated" line of /tafs/privacy and the tafs
// Terms in every language to its own day, since it changes what they say.
//
// The Microsoft Azure (speech) rows on /subprocessors and in the DPA's
// Annex 3 don't wait for it: they go up at least 30 days before the first
// business account uses voice, with the 15 days to object (DPA §10).
var VoiceForCustomers = mustVoice(voiceJSON)

//go:embed voice.json
var voiceJSON []byte

// voice_words.json holds, per language, /tafs/privacy's voice item (its
// label and text), its line in "Who else receives data", and the Terms
// sentence. The item's text is a lead, then consent A v3's body word for
// word as the owner signed it on 6 Dec 2026 (the English binds), then the
// service logs' line. dv, dz, si, ta and tg, which the app doesn't carry,
// have their own translation of that body; dv and dz need a native reader
// before voice is offered in them.
//
//go:embed voice_words.json
var voiceWordsJSON []byte

type voiceItem struct {
	Label   string `json:"label"`
	Text    string `json:"text"`
	Quote   string `json:"quote"` // consent A v3's body as Text quotes it, word for word
	Sharing string `json:"sharing"`
	Terms   string `json:"terms"`
}

var voiceText = mustVoiceWords(voiceWordsJSON)

func mustVoice(b []byte) bool {
	var v struct {
		Customers *bool `json:"customers"`
	}
	if err := json.Unmarshal(b, &v); err != nil || v.Customers == nil {
		panic("pages: voice.json: want {\"customers\": true|false}")
	}
	return *v.Customers
}

func mustVoiceWords(b []byte) map[string]voiceItem {
	var m map[string]voiceItem
	if err := json.Unmarshal(b, &m); err != nil {
		panic("pages: voice_words.json: " + err.Error())
	}
	for lang, w := range m {
		if w.Label == "" || w.Text == "" || w.Quote == "" || w.Sharing == "" || w.Terms == "" {
			panic("pages: voice_words.json: " + lang + " is missing a field")
		}
		if !strings.Contains(w.Text, w.Quote) {
			panic("pages: voice_words.json: " + lang + "'s text doesn't quote its consent")
		}
	}
	if _, ok := m["en"]; !ok {
		panic("pages: voice_words.json: no English")
	}
	return m
}

func voiceWords(lang string) voiceItem {
	if w, ok := voiceText[lang]; ok {
		return w
	}
	return voiceText["en"]
}

// voiceTermsWords is the tafs Terms sentence on voice calls' credits, placed
// right after "Each run of a taf uses credits for the AI it used.", with the
// space before it where the language puts one. It's empty while voice isn't
// offered to customers.
func voiceTermsWords(lang string) string {
	if !VoiceForCustomers {
		return ""
	}
	w := voiceWords(lang).Terms
	if lang == "ja" || lang == "zh" {
		return w
	}
	return " " + w
}
