package words

import (
	_ "embed"
	"encoding/json"
	"strconv"
	"strings"
)

// What a total begins with, as a change's person reads it under the total's own line, which says its window. By language.
//
//go:embed begins.json
var beginsJSON []byte

var begins = func() map[Lang]map[string]string {
	m := map[Lang]map[string]string{}
	if err := json.Unmarshal(beginsJSON, &m); err != nil {
		panic("words: begins.json: " + err.Error())
	}
	return m
}()

func (w *Words) begins(key string, args ...string) string {
	said, own := begins[w.lang]
	if !own {
		said = begins[EN]
	}
	line := said[key]
	for _, a := range args {
		line = strings.Replace(line, "%s", a, 1)
	}
	return line
}

// AlreadyCounted is what a total begins with, used of its limit, and what that makes of the next call: nothing where there's room
// (left), else that it asks, or is refused.
func (w *Words) AlreadyCounted(used, limit string, left, asks bool) string {
	return w.counted("", used, limit, left, asks)
}

// AlreadyBought is AlreadyCounted for a limit that counts purchases alone: past it the next purchase asks or is refused, and the taf's other
// calls go on.
func (w *Words) AlreadyBought(used, limit string, left, asks bool) string {
	return w.counted("_purchase", used, limit, left, asks)
}

func (w *Words) counted(of, used, limit string, left, asks bool) string {
	switch {
	case left:
		return w.begins("counted", used, limit)
	case asks:
		return w.begins("counted_asks"+of, used, limit)
	}
	return w.begins("counted_refused"+of, used, limit)
}

// CallsNotCounted is that n of a total's earlier calls aren't in it, since KIFF doesn't know their amount.
func (w *Words) CallsNotCounted(n int) string {
	return strings.Replace(w.begins("no_amount"), "%d", strconv.Itoa(n), 1)
}

// CountsFrom is that a total counts nothing from before at, KIFF's own words for a time.
func (w *Words) CountsFrom(at string) string { return w.begins("from", at) }

// CountsFromNow is that a limit with no time in it counts anew, and what the one before it had used.
func (w *Words) CountsFromNow(used string) string { return w.begins("from_now", used) }
