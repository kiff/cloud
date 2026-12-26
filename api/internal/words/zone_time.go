package words

import (
	_ "embed"
	"encoding/json"
	"strings"
	"sync"
	"time"
)

// zoneCitiesJSON is each time zone's city as CLDR spells it, by language, only where that isn't the zone's own name. It is
// generated (scripts/zone_cities.js).
//
//go:embed zone_cities.json
var zoneCitiesJSON []byte

var zoneCities = sync.OnceValue(func() map[Lang]map[string]string {
	var m map[Lang]map[string]string
	if err := json.Unmarshal(zoneCitiesJSON, &m); err != nil {
		panic("words: zone_cities.json: " + err.Error())
	}
	return m
})

// ZoneTime names a time zone for the person: "Paris time" for Europe/Paris, its own name for one without a city ("UTC"),
// which nil is too.
func (w *Words) ZoneTime(loc *time.Location) string {
	name := "UTC"
	if loc != nil && loc.String() != "" && loc != time.Local {
		name = loc.String()
	}
	// A name keeps its own direction inside a right-to-left line, so it doesn't move the words around it.
	apart := func(s string) string { return s }
	switch w.lang {
	case "ar", "dv", "he", "ur":
		apart = func(s string) string { return "\u2068" + s + "\u2069" }
	}
	// Etc/GMT-2 is two hours ahead of UTC, not behind.
	if at := strings.TrimPrefix(name, "Etc/GMT"); at != name && len(at) > 1 {
		return apart("UTC" + strings.NewReplacer("-", "+", "+", "-").Replace(at))
	}
	i := strings.LastIndex(name, "/")
	if i < 0 || strings.HasPrefix(name, "Etc/") {
		return apart(strings.TrimPrefix(name, "Etc/"))
	}
	if city := zoneCities()[w.lang][name]; city != "" {
		return w.NewDeviceZone(apart(city))
	}
	return w.NewDeviceZone(apart(strings.ReplaceAll(name[i+1:], "_", " ")))
}
