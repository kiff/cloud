package words

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// What stands over an agent's Cards in force: that nothing asks its person first, that its apps are only read, and what's left of a
// limit now. By language. A limit's rest has no noun: the limit's own line says what it counts.
//
//go:embed band.json
var bandJSON []byte

var band = func() map[Lang]map[string]string {
	m := map[Lang]map[string]string{}
	if err := json.Unmarshal(bandJSON, &m); err != nil {
		panic("words: band.json: " + err.Error())
	}
	return m
}()

func (w *Words) bandLine(key string) string {
	if said, own := band[w.lang]; own {
		return said[key]
	}
	return band[EN][key]
}

// AsksNone is that nothing the agent does asks its person first; with ceiling, but for KIFF's own stop, said as its line says it.
func (w *Words) AsksNone(ceiling bool) string {
	if ceiling {
		return w.bandLine("asks_none_but_ceiling")
	}
	return w.bandLine("asks_none")
}

// OnlyReads is that the agent reads in its apps and does nothing else there.
func (w *Words) OnlyReads() string { return w.bandLine("only_reads") }

// BandUnread is why there are no lines to read, by KIFF's own name for the reason; "" for one it has no words for. None of them says
// that nothing asks, and only the one that asking again helps with says to try again.
func (w *Words) BandUnread(why string) string { return w.bandLine("unread_" + why) }

// leftOver is each window's own line (mandate.Window): the time that a rest is counted over is part of what it says.
var leftOver = map[string]string{"calendar_day": "left_day", "rolling_1h": "left_hour", "rolling_24h": "left_24h", "rolling_7d": "left_rolling", "lifetime": "left_ever"}

// LeftOf is what's left of a limit now, both already written as the language writes them; "" for a window KIFF has no words for.
func (w *Words) LeftOf(left, most, window string) string {
	key := leftOver[window]
	if key == "" {
		return ""
	}
	return strings.NewReplacer("{left}", left, "{most}", most).Replace(w.bandLine(key))
}
