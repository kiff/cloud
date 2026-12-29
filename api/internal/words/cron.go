package words

import (
	"slices"
	"strconv"
	"strings"
	"time"
)

// cron is a five-field timetable by what each field fires at, in order. It's read as kiff/agents, which runs it, reads it
// (its schedule.ParseCron): values, ranges and steps, no names, 7 a Sunday too, and one of the two day fields "*".
type cron struct{ minutes, hours, days, months, weekdays []int }

func parseCron(expr string) (cron, bool) {
	f := strings.Fields(expr)
	if len(f) != 5 || f[2] != "*" && f[4] != "*" {
		return cron{}, false
	}
	var sets [5][]int
	for i, r := range [5][2]int{{0, 59}, {0, 23}, {1, 31}, {1, 12}, {0, 7}} {
		if sets[i] = cronField(f[i], r[0], r[1]); sets[i] == nil {
			return cron{}, false
		}
	}
	week := sets[4]
	if i := slices.Index(week, 7); i >= 0 {
		week = append([]int{0}, slices.DeleteFunc(week[:i], func(d int) bool { return d == 0 })...)
	}
	return cron{sets[0], sets[1], sets[2], sets[3], week}, true
}

// cronField is what one field fires at, or nil.
func cronField(s string, lo, hi int) []int {
	at := map[int]bool{}
	for _, part := range strings.Split(s, ",") {
		span, by, stepped := strings.Cut(part, "/")
		step, from, to := 1, lo, hi
		var err error
		if stepped {
			if step, err = strconv.Atoi(by); err != nil || step < 1 {
				return nil
			}
		}
		if a, b, ranged := strings.Cut(span, "-"); ranged {
			var errTo error
			from, err = strconv.Atoi(a)
			if to, errTo = strconv.Atoi(b); err != nil || errTo != nil || from > to {
				return nil
			}
		} else if span != "*" {
			if from, err = strconv.Atoi(span); err != nil {
				return nil
			}
			if !stepped { // "5" is 5 alone; "5/15" goes on from it
				to = from
			}
		}
		if from < lo || to > hi {
			return nil
		}
		for v := from; v <= to; v += step {
			at[v] = true
		}
	}
	var out []int
	for v := lo; v <= hi; v++ {
		if at[v] {
			out = append(out, v)
		}
	}
	return out
}

// next is c's first time after t, on t's own clock; zero for one that doesn't come in the next eight years, which hold any 29
// February. A time the clocks skip doesn't come.
func (c cron) next(t time.Time) time.Time {
	day := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, t.Location())
	for end := day.AddDate(8, 0, 1); day.Before(end); day = day.AddDate(0, 0, 1) {
		if !slices.Contains(c.months, int(day.Month())) || !slices.Contains(c.days, day.Day()) || !slices.Contains(c.weekdays, int(day.Weekday())) {
			continue
		}
		for _, h := range c.hours {
			for _, m := range c.minutes {
				if at := time.Date(day.Year(), day.Month(), day.Day(), h, m, 0, 0, t.Location()); at.Hour() == h && at.Minute() == m && at.After(t) {
					return at
				}
			}
		}
	}
	return time.Time{}
}
