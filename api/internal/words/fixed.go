package words

import (
	_ "embed"
	"encoding/json"
)

// What a held call's connection sets in what's sent, as whoever is asked about the call reads it. By language.
//
//go:embed fixed.json
var fixedJSON []byte

var fixedWords = func() map[Lang]map[string]string {
	m := map[Lang]map[string]string{}
	if err := json.Unmarshal(fixedJSON, &m); err != nil {
		panic("words: fixed.json: " + err.Error())
	}
	return m
}()

func (w *Words) fixed(key string) string {
	if line := fixedWords[w.lang][key]; line != "" {
		return line
	}
	return fixedWords[EN][key]
}

// FixedByConnection heads the values that a call's connection fixed, each on its own line below.
func (w *Words) FixedByConnection() string { return w.fixed("heading") }

// FixedUnsaid says that a call's connection sets values which the call was asked without.
func (w *Words) FixedUnsaid() string { return w.fixed("unsaid") }
