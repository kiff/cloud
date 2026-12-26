package words

import (
	_ "embed"
	"encoding/json"
)

// Coach's tools as a person reads them on a job's card: the one line, and each tool's name and what it does. The tools' are
// the words tafs has for the same tools, so a person reads one name for one thing. A language is here whole or not at all: in
// one that isn't, the card doesn't offer them, since nobody signs a line in a language they didn't choose.
//
//go:embed coachtools.json
var coachToolsJSON []byte

// CoachToolWords are one language's.
type CoachToolWords struct {
	Line string `json:"line"`
	// Each is what stands over the list of them, each with its limit, where an app folds it. "" in a language that hasn't it yet:
	// the app's own word stands there then.
	Each  string                      `json:"each,omitempty"`
	Tools map[string]CoachToolReading `json:"tools"`
}

// CoachToolReading is a tool's name, and what it does.
type CoachToolReading struct {
	Name string `json:"name"`
	Does string `json:"does"`
}

var coachTools = func() map[Lang]CoachToolWords {
	var m map[Lang]CoachToolWords
	if err := json.Unmarshal(coachToolsJSON, &m); err != nil {
		panic("words: coachtools.json: " + err.Error())
	}
	return m
}()

// CoachTools are w's words for Coach's tools, false in a language that has none.
func (w *Words) CoachTools() (CoachToolWords, bool) {
	for l, c := range coachTools {
		if (l == EN || catalogs[EN] != Of(l)) && Of(l) == w {
			return c, true
		}
	}
	return CoachToolWords{}, false
}
