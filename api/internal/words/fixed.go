package words

import (
	_ "embed"
	"encoding/json"
	"strings"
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

// MadeWith heads the values that a record was made with, at a time, by the taf whose held call names it. It never says that they
// still are the record's: what's made can be changed after.
func (w *Words) MadeWith(at string) string {
	return strings.ReplaceAll(w.fixed("made_with"), "{date}", at)
}

// MadeUnsaid says that the taf made a record by its step, where the values it was made with can't be shown.
func (w *Words) MadeUnsaid(at, step string) string {
	return strings.NewReplacer("{date}", at, "{step}", step).Replace(w.fixed("made_unsaid"))
}

// MadeUnread says that what a record was made with couldn't be read, or told apart.
func (w *Words) MadeUnread() string { return w.fixed("made_unread") }

// Named says by which name a thing that a held call gives by its id was found in the app, when its taf read it. The name is the text of
// whoever can write in that app: it stands between quotes and keeps its own direction, and no word here says that it's right.
func (w *Words) Named(at, name string) string {
	return strings.NewReplacer("{date}", at, "{name}", "\u2068"+name+"\u2069").Replace(w.fixed("named"))
}

// NameUnread says that by which name such a thing stands in the app couldn't be told.
func (w *Words) NameUnread() string { return w.fixed("name_unread") }
