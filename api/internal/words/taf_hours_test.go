package words

import (
	"slices"
	"strings"
	"testing"
	"time"
)

// Invariant: when a taf works is said whole, in one language, and never as less than it is
// Category: words
// Attack: every shape a timetable comes in, written in more than one way; one that no sentence says whole; one that never comes; an
// hour the clocks skip; a language with no sentences of its own
// Refused: "on a schedule", a sentence that leaves a day or an hour out, and a line in two languages
func TestATimetableIsSaidWhole(t *testing.T) {
	paris, err := time.LoadLocation("Europe/Paris")
	if err != nil {
		t.Fatal(err)
	}
	now := time.Date(2026, 12, 29, 5, 0, 0, 0, paris)
	en := Of(EN)
	for _, c := range []struct{ once, cron, want string }{
		{"2027-01-14T09:00", "", "Once, on 14 January 2027 at 09:00"},
		{"2026-12-31T18:30", "", "Once, on 31 December at 18:30"},
		{"2027-03-28T02:30", "", ""}, // the clocks skip it there
		{"tomorrow", "", ""},
		{"2027-01-14T09:00", "0 9 * * *", ""},
		{"", "0 9 * * *", "Every day at 09:00"},
		{"", "0 9,15 * * *", "Every day at 09:00, 15:00"},
		{"", "0 9 * * 1-5", "Weekdays at 09:00"},
		{"", "0 9 * * 1,2,3,4,5", "Weekdays at 09:00"},
		{"", "30 9,17 * * 1-5", "Weekdays at 09:30 and 17:30"},
		{"", "0 16 * * 5", "Friday at 16:00"},
		{"", "0 16 * * 7", "Sunday at 16:00"},
		{"", "0 8 * * 1,3,6", "Monday, Wednesday, and Saturday at 08:00"},
		{"", "0 9 1 * *", "On day 1 of each month at 09:00"},
		{"", "*/15 * * * *", "Every 15 minutes"},
		{"", "0,30 * * * *", "Every 30 minutes"},
		{"", "0 * * * *", "Every hour"},
		{"", "0 */4 * * 1-5", "Every 4 hours on Monday, Tuesday, Wednesday, Thursday, and Friday"},
		{"", "*/15 9-17 * * *", "Every 15 minutes from 09:00 to 18:00"},
		{"", "0 9-17 * * 1", "Every hour from 09:00 to 18:00 on Monday"},
		// What no sentence says exactly has its next three times: these fire unevenly, or not in every month.
		{"", "*/25 * * * *", "On a timetable of its own. The next times are 29 December 05:25, 29 December 05:50 and 29 December 06:00."},
		{"", "0 */5 * * *", "Every day at 00:00, 05:00, 10:00, 15:00, 20:00"},
		{"", "0 9 1 1,7 *", "On a timetable of its own. The next times are 1 January 2027 09:00, 1 July 2027 09:00 and 1 January 2028 09:00."},
		{"", "0 9 1,15 * *", "On a timetable of its own. The next times are 1 January 2027 09:00, 15 January 2027 09:00 and 1 February 2027 09:00."},
		{"", "5,10 9 * * 1", "On a timetable of its own. The next times are 4 January 2027 09:05, 4 January 2027 09:10 and 11 January 2027 09:05."},
		{"", "0 9 30 2 *", ""}, // never comes
		{"", "0 9 1 * 1", ""},  // kiff/agents takes no such one
		{"", "0 9 * * FRI", ""},
		{"", "0 24 * * *", ""},
		{"", "0 9 * *", ""},
		{"", "", ""},
	} {
		if got := en.Timetable(c.once, c.cron, paris, now); got != c.want {
			t.Errorf("%q %q: %q, want %q", c.once, c.cron, got, c.want)
		}
	}
	if got := en.AtSetup("this week's payments"); got != "Once as soon as it's set up: \"this week's payments\"" {
		t.Errorf("a first run: %q", got)
	}
}

// Invariant: each language has every sentence of it, with every place in it for what it says
// Category: words
// Attack: a language written in part, or a sentence that lost the place of its hour
// Refused: a card that leaves out the day, the hour, or what the first run works on
func TestEachLanguageSaysATimetableWhole(t *testing.T) {
	english := Of(EN)
	for lang := range zoneCities() { // every language KIFF writes in
		w := Of(lang)
		h := w.tafHours()
		if lang != EN && (h.None == english.NoHours() || w.CardNotReady() == english.CardNotReady()) {
			t.Errorf("%s says a taf's hours, or that a card isn't ready, in English", lang)
		}
		for _, place := range []string{"{1}", "{2}", "{3}"} {
			if strings.Count(h.Next, place) != 1 {
				t.Errorf("%s: %q has no one %s", lang, h.Next, place)
			}
		}
		for what, c := range map[string]struct {
			said  string
			holds []string
		}{"daily": {h.Daily, []string{"{t}"}}, "weekdays": {h.Weekdays, []string{"{t}"}}, "weekly": {h.Weekly, []string{"{days}", "{t}"}},
			"monthly": {h.Monthly, []string{"{d}", "{t}"}}, "once": {h.Once, []string{"{day}", "{t}"}}, "at_setup": {h.AtSetup, []string{"{on}"}},
			"between": {h.Between, []string{"{every}", "{from}", "{to}"}}, "every_days": {h.EveryDays, []string{"{every}", "{days}"}},
			"between_days": {h.BetweenDays, []string{"{every}", "{from}", "{to}", "{days}"}}} {
			for _, place := range c.holds {
				if strings.Count(c.said, place) != 1 {
					t.Errorf("%s, %s: %q has no one %s", lang, what, c.said, place)
				}
			}
		}
		if len(h.Day) != 7 || h.First != nil && len(h.First) != 7 || h.EveryDay != nil && len(h.EveryDay) != 7 || len(h.List) != 3 || len(h.Times) != 2 ||
			len(h.Every) != 12 || len(h.Date) != 12 || len(h.DateYear) != 12 || h.Digits != "" && len([]rune(h.Digits)) != 10 {
			t.Errorf("%s isn't whole", lang)
		}
		if slices.Contains(h.Day, "") {
			t.Errorf("%s has a day with no name", lang)
		}
	}
}
