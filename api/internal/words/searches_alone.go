package words

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// What a Card says of a search that goes by itself on a page (contract.StepSearch): on which site, with whose words, and that
// anything else there asks. By language.
//
//go:embed searches_alone.json
var searchesAloneJSON []byte

var searchesAlone = func() map[Lang]map[string]string {
	m := map[Lang]map[string]string{}
	if err := json.Unmarshal(searchesAloneJSON, &m); err != nil {
		panic("words: searches_alone.json: " + err.Error())
	}
	return m
}()

// SearchesAlone is the line for a site, "" for none. In a language with no words of its own it's English's.
func (w *Words) SearchesAlone(site string) string {
	said, own := searchesAlone[w.lang]
	if !own {
		said = searchesAlone[EN]
	}
	if site == "" || said["line"] == "" || said["rest"] == "" {
		return ""
	}
	return strings.Replace(said["line"], "%s", site, 1) + " · " + said["rest"]
}
