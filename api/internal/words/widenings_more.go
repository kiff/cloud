package words

import (
	_ "embed"
	"encoding/json"
)

// The widening lines in KIFF's languages beyond the eight: each language's lines keyed by their English format, as
// widenings has them, and its words for each window. Read once, when KIFF starts.
//
//go:embed widenings_more.json
var wideningsMoreJSON []byte

func init() {
	var more map[Lang]struct {
		Lines   map[string]string     `json:"lines"`
		Windows map[WindowCode]string `json:"windows"`
	}
	if err := json.Unmarshal(wideningsMoreJSON, &more); err != nil {
		panic("words: widenings_more.json: " + err.Error())
	}
	for l, m := range more {
		if _, ok := widenings[l]; ok {
			panic("words: widenings_more.json: " + string(l) + " is worded in widenings.go already")
		}
		widenings[l] = m.Lines
		widenWindows[l] = m.Windows
	}
}
