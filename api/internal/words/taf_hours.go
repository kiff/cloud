package words

import (
	_ "embed"
	"encoding/json"
	"maps"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
)

// When a taf works, in the sentences tafs cloud says it in, so the card reads the same wherever it's drawn. taf_hours.json is
// generated from tafs cloud's words (scripts/taf_hours.mjs); taf_hours_own.json holds what those don't say: the next times of a
// timetable no sentence says whole, a taf with no hour, and the languages KIFF alone writes in.
//
//go:embed taf_hours.json
var tafHoursJSON []byte

//go:embed taf_hours_own.json
var tafHoursOwnJSON []byte

// tafHours is one language's sentences: {t} is a time of day, {d} a day of the month, {days} the days of a week, {day} a date.
type tafHours struct {
	Daily    string `json:"daily"`
	Weekdays string `json:"weekdays"`
	Weekly   string `json:"weekly"`
	Monthly  string `json:"monthly"`
	Once     string `json:"once"`
	AtSetup  string `json:"at_setup"`
	// Day are Sunday to Saturday inside a sentence, First as one opens it, and EveryDay in the sentences of Every; the last
	// two only where they're written another way.
	Day      []string `json:"day"`
	First    []string `json:"first"`
	EveryDay []string `json:"every_day"`
	// List joins two, each before the last, and the last; ListTimes does it for times, where that's another way.
	List      []string `json:"list"`
	ListTimes []string `json:"list_times"`
	// Times is several times of every day, and what stands between them.
	Times []string `json:"times"`
	// Every is how often, by its minutes.
	Every       map[string]string `json:"every"`
	Between     string            `json:"between"`
	EveryDays   string            `json:"every_days"`
	BetweenDays string            `json:"between_days"`
	// Digits are the language's own, for a date, and YearFrom what its years count from, where they're others.
	Digits   string   `json:"digits"`
	YearFrom int      `json:"year_from"`
	Date     []string `json:"date"`
	DateYear []string `json:"date_year"`
	// Next is the next three times, {1}, {2} and {3}, of a timetable that no sentence above says whole.
	Next string `json:"next"`
	// None is that it has no hour.
	None string `json:"none"`
}

var allTafHours = sync.OnceValue(func() map[Lang]tafHours {
	read := func(name string, raw []byte) map[Lang]map[string]json.RawMessage {
		var m map[Lang]map[string]json.RawMessage
		if err := json.Unmarshal(raw, &m); err != nil {
			panic("words: " + name + ": " + err.Error())
		}
		return m
	}
	all := read("taf_hours.json", tafHoursJSON)
	for lang, own := range read("taf_hours_own.json", tafHoursOwnJSON) {
		if all[lang] == nil {
			all[lang] = map[string]json.RawMessage{}
		}
		maps.Copy(all[lang], own)
	}
	out := map[Lang]tafHours{}
	for lang, m := range all {
		raw, _ := json.Marshal(m)
		var h tafHours
		if err := json.Unmarshal(raw, &h); err != nil {
			panic("words: a taf's hours in " + string(lang) + ": " + err.Error())
		}
		out[lang] = h
	}
	return out
})

// tafHours are w's sentences, English's whole where it has none: a line is never in two languages.
func (w *Words) tafHours() tafHours {
	if h, ok := allTafHours()[w.lang]; ok && h.Daily != "" && h.Next != "" && h.None != "" {
		return h
	}
	return allTafHours()[EN]
}

func (h tafHours) join(list, xs []string) string {
	n := len(xs)
	switch n {
	case 0:
		return ""
	case 1:
		return xs[0]
	case 2:
		return xs[0] + list[0] + xs[1]
	}
	return strings.Join(xs[:n-1], list[1]) + list[2] + xs[n-1]
}

func (h tafHours) times(ts []string) string {
	if h.ListTimes != nil {
		return h.join(h.ListTimes, ts)
	}
	return h.join(h.List, ts)
}

// put is a sentence with each {name} in it, named one after the other with its value. A value is never read for a name.
func put(sentence string, pairs ...string) string {
	return strings.NewReplacer(pairs...).Replace(sentence)
}

// date is a day as people write it, with its year where that isn't now's.
func (h tafHours) date(day, now time.Time) string {
	digits := func(n int) string {
		s := strconv.Itoa(n)
		if h.Digits == "" {
			return s
		}
		own, out := []rune(h.Digits), ""
		for _, r := range s {
			out += string(own[r-'0'])
		}
		return out
	}
	form := h.Date
	if day.Year() != now.Year() {
		form = h.DateYear
	}
	return put(form[day.Month()-1], "{d}", digits(day.Day()), "{y}", digits(day.Year()+h.YearFrom))
}

// workdays are Monday to Friday.
var workdays = []int{1, 2, 3, 4, 5}

// Timetable is when a taf works, in a sentence: once, at a day and an hour on its own clock ("2027-01-14T09:00"), or by a cron.
// A cron that no sentence says whole says its next three times after now. "" for one that's neither, or that never comes. The
// zone is its caller's to say.
func (w *Words) Timetable(once, cron string, zone *time.Location, now time.Time) string {
	h := w.tafHours()
	now = now.In(zone)
	if once != "" {
		at, err := time.ParseInLocation("2006-01-02T15:04", once, zone)
		if err != nil || cron != "" || at.Format("2006-01-02T15:04") != once { // an hour the clocks skip never comes
			return ""
		}
		return put(h.Once, "{day}", h.date(at, now), "{t}", at.Format("15:04"))
	}
	c, ok := parseCron(cron)
	if !ok {
		return ""
	}
	if said := h.cron(c); said != "" {
		return said
	}
	var next []string
	for at := now; len(next) < 3; {
		if at = c.next(at); at.IsZero() {
			return ""
		}
		next = append(next, h.date(at, now)+" "+at.Format("15:04"))
	}
	return put(h.Next, "{1}", next[0], "{2}", next[1], "{3}", next[2])
}

// cron is c's sentence, "" where none says exactly its times.
func (h tafHours) cron(c cron) string {
	if len(c.months) != 12 {
		return ""
	}
	hm := func(hour, minute int) string { return two(hour) + ":" + two(minute) }
	everyDay, work := len(c.weekdays) == 7, slices.Equal(c.weekdays, workdays)
	if len(c.days) != 31 {
		if len(c.days) != 1 || !everyDay || len(c.minutes) != 1 || len(c.hours) != 1 {
			return ""
		}
		return put(h.Monthly, "{d}", strconv.Itoa(c.days[0]), "{t}", hm(c.hours[0], c.minutes[0]))
	}
	if said := h.every(c, everyDay); said != "" {
		return said
	}
	if len(c.minutes) != 1 || len(c.hours) > 12 {
		return ""
	}
	at := make([]string, len(c.hours))
	for i, hour := range c.hours {
		at[i] = hm(hour, c.minutes[0])
	}
	switch {
	case everyDay && len(at) == 1:
		return put(h.Daily, "{t}", at[0])
	case everyDay:
		return put(h.Times[0], "{times}", strings.Join(at, h.Times[1]))
	case work:
		return put(h.Weekdays, "{t}", h.times(at))
	}
	return put(h.Weekly, "{days}", h.week(c.weekdays, h.First, h.Day), "{t}", h.times(at))
}

// every is c as one that comes back all day, or all of some hours on end, as often; "" where it isn't.
func (h tafHours) every(c cron, everyDay bool) string {
	first, last := c.hours[0], c.hours[len(c.hours)-1]
	minutes, allDay := 0, false
	switch step, ok := evenly(c.minutes, 60); {
	case ok && len(c.minutes) > 1: // several times an hour, in hours on end
		if last-first+1 != len(c.hours) {
			return ""
		}
		minutes, allDay = step, len(c.hours) == 24
	case len(c.minutes) != 1 || c.minutes[0] != 0 || len(c.hours) < 2:
		return ""
	default: // on the hour
		if step, ok := evenly(c.hours, 24); ok {
			minutes, allDay = step*60, true
		} else if last-first+1 == len(c.hours) && len(c.hours) > 2 {
			minutes = 60
		}
	}
	often := h.Every[strconv.Itoa(minutes)]
	if often == "" {
		return ""
	}
	names := h.EveryDay
	if names == nil {
		names = h.Day
	}
	form := map[[2]bool]string{{true, true}: "{every}", {true, false}: h.EveryDays, {false, true}: h.Between, {false, false}: h.BetweenDays}[[2]bool{allDay, everyDay}]
	return put(form, "{every}", often, "{from}", two(first)+":00", "{to}", two(last+1)+":00", "{days}", h.week(c.weekdays, names, names))
}

func (h tafHours) week(days []int, first, rest []string) string {
	if first == nil {
		first = rest
	}
	names := make([]string, len(days))
	for i, d := range days {
		names[i] = rest[d]
		if i == 0 {
			names[i] = first[d]
		}
	}
	return h.join(h.List, names)
}

func two(n int) string {
	if n < 10 {
		return "0" + strconv.Itoa(n)
	}
	return strconv.Itoa(n)
}

// evenly is how far apart at are, from 0, when they come round a whole evenly.
func evenly(at []int, whole int) (step int, ok bool) {
	if len(at) == 0 || whole%len(at) != 0 {
		return 0, false
	}
	step = whole / len(at)
	for i, v := range at {
		if v != i*step {
			return 0, false
		}
	}
	return step, true
}

// NoHours is that a taf works at no hour of its own: something starts it.
func (w *Words) NoHours() string { return w.tafHours().None }

// AtSetup is that a taf works once as soon as it's set up, and on what. on is somebody else's text, and is quoted; "" where
// there's nothing to read in it.
func (w *Words) AtSetup(on string) string {
	quote := w.between(on)
	if quote == "" {
		return ""
	}
	return put(w.tafHours().AtSetup, "{on}", quote)
}
