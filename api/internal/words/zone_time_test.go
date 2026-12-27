package words

import (
	"strings"
	"testing"
	"time"
)

func TestAZonesPlaceIsNamedInTheReadersLanguage(t *testing.T) {
	zone := func(name string) *time.Location {
		t.Helper()
		loc, err := time.LoadLocation(name)
		if err != nil {
			t.Fatal(err)
		}
		return loc
	}
	for _, c := range []struct {
		lang Lang
		zone *time.Location
		want string
	}{
		{EN, zone("Europe/Paris"), "Paris time"},
		{EN, zone("America/New_York"), "New York time"},
		{EN, zone("America/Argentina/Buenos_Aires"), "Buenos Aires time"},
		{EN, time.UTC, "UTC"},
		{EN, nil, "UTC"},
		{EN, time.Local, "UTC"},
		{EN, zone("Etc/UTC"), "UTC"},
		{EN, zone("Etc/GMT-2"), "UTC+2"},
		{EN, zone("Etc/GMT+5"), "UTC-5"},
		{EN, zone("Etc/GMT"), "GMT"},
		{FR, zone("Europe/London"), "heure de Londres"},
		{PL, zone("Europe/Warsaw"), "czas lokalny: Warszawa"},
		{"ja", zone("Asia/Tokyo"), "東京時間"},
		{"ja", zone("Europe/Paris"), "パリ時間"},
		// The city stands alone where the language would decline it.
		{"lt", zone("Europe/Paris"), "laikas: Paryžius"},
		{"et", zone("Europe/Paris"), "aeg: Pariis"},
		{"ka", zone("Europe/Paris"), "დრო: პარიზი"},
		{"hy", zone("Europe/Paris"), "ժամանակ՝ Փարիզ"},
		{"el", zone("Europe/Paris"), "ώρα: Παρίσι"},
		{"sq", zone("Europe/London"), "ora: Londër"},
		{"hu", zone("Europe/Paris"), "idő: Párizs"},
		{"ro", zone("Europe/London"), "ora: Londra"},
		{"mn", zone("Europe/Paris"), "цаг: Парис"},
		{"ar", zone("Europe/Paris"), "توقيت \u2068باريس\u2069"},
	} {
		if got := Of(c.lang).ZoneTime(c.zone); got != c.want {
			t.Errorf("%s %v: %q, want %q", c.lang, c.zone, got, c.want)
		}
	}
}

// A language without a row would name its cities in English, and nobody would know.
func TestEveryLanguageHasItsZonesCities(t *testing.T) {
	langs := map[Lang]bool{}
	for l := range catalogs {
		langs[l] = true
	}
	for l := range variantBase {
		langs[l] = true
	}
	for l := range EmailMore {
		langs[Lang(l)] = true
	}
	for l := range langs {
		if _, ok := zoneCities()[l]; !ok {
			t.Errorf("%s: no row in zone_cities.json; run scripts/zone_cities.js with it", l)
			continue
		}
		if w := Of(l); (l == EN || w != catalogs[EN]) && w.zoneLang() != l {
			t.Errorf("%s: its words are taken for %q's", l, w.zoneLang())
		}
	}
	known := map[string]error{}
	for l, cities := range zoneCities() {
		for name, city := range cities {
			err, read := known[name]
			if !read {
				_, err = time.LoadLocation(name)
				known[name] = err
			}
			if err != nil || strings.TrimSpace(city) == "" || strings.ContainsAny(city, "\n<>*_`") {
				t.Errorf("%s: %s is %q (%v)", l, name, city, err)
			}
		}
	}
}
