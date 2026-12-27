package words

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// What a Card that buys by itself inside a total says first, where its owner gave no figure for one purchase: by language, and in each
// by the time the total is over.
//
//go:embed buys_in_total.json
var buysInTotalJSON []byte

var buysInTotal = func() map[Lang]map[string]string {
	m := map[Lang]map[string]string{}
	if err := json.Unmarshal(buysInTotalJSON, &m); err != nil {
		panic("words: buys_in_total.json: " + err.Error())
	}
	return m
}()

// BuysInTotal says that a Card buys by itself up to amount over window ("calendar_day", "rolling_7d", "rolling_30d"), with no limit for
// each purchase, or "" for a time or a language with no words for it.
func (w *Words) BuysInTotal(window, amount string) string {
	return strings.ReplaceAll(buysInTotal[w.lang][window], "{0}", amount)
}
