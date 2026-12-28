package words

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// What a step on a page says to whoever is asked, when its press may place an order: with the page's total, {0}, or that the page
// shows none.
//
//go:embed may_order.json
var mayOrderJSON []byte

var mayOrder = func() map[Lang]map[string]string {
	m := map[Lang]map[string]string{}
	if err := json.Unmarshal(mayOrderJSON, &m); err != nil {
		panic("words: may_order.json: " + err.Error())
	}
	return m
}()

// MayOrder says that a step may place an order for total, as the page shows it; for "", that it shows none.
func (w *Words) MayOrder(total string) string {
	if total == "" {
		return mayOrder[w.lang]["no_total"]
	}
	return strings.ReplaceAll(mayOrder[w.lang]["total"], "{0}", total)
}
