package handlers

import (
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

// When a taf works is signed: a draft's completion may say it (completeDraft's starts), its version holds it, and its person
// reads it as a line above their yes, wherever they give it. KIFF decides no call by it, and says so in the data (checked_by).

// errStartsUnworded refuses hours beside Cards KIFF has no lines for: its person would sign what they can't read whole.
const errStartsUnworded = "KIFF can't say yet what these Cards do, so nobody could read what they'd approve with these hours. Submit it again once the account's tools can be read"

// startsRefusal is why s can't stand on a draft, or nil. A timetable with no time to come, or in a zone nobody knows, is
// refused, and never drawn as less than it is.
func startsRefusal(s *agentdrafts.Starts, now time.Time) *rulesRefusal {
	if s == nil {
		return nil
	}
	refuse := func(why string) *rulesRefusal {
		return refuseRules(http.StatusBadRequest, "starts_unread", why)
	}
	if err := agentdrafts.CheckStarts(*s); err != nil {
		return refuse(err.Error())
	}
	if zone, ok := tenant.ParseTimeZone(s.TimeZone); !s.None && (!ok || zone != s.TimeZone) {
		return refuse("starts.time_zone is the name of a time zone, as Europe/Paris")
	}
	if startsWords(*s, wordsIn("en"), now) == "" {
		return refuse("starts names no time that comes: once is a day and an hour, as 2027-01-14T09:00, and cron is five fields, as 0 9 * * 1-5")
	}
	return nil
}

// startsWords is when a taf works, in w's words: its timetable with its place, then its first run, each a sentence of its own,
// and each said to be the assistant's idea where it was. "" when one of them can't be said.
func startsWords(s agentdrafts.Starts, w *words.Words, now time.Time) string {
	if s.None {
		return w.NoHours()
	}
	var said []string
	add := func(line string, suggested bool) bool {
		if line == "" {
			return false
		}
		if suggested {
			line = w.Suggested(line)
		}
		said = append(said, line)
		return true
	}
	if s.Once != "" || s.Cron != "" {
		zone, err := time.LoadLocation(s.TimeZone)
		if err != nil {
			return ""
		}
		line := w.Timetable(s.Once, s.Cron, zone, now)
		if line != "" {
			line += " · " + w.ZoneTime(zone)
		}
		if !add(line, s.Suggested) {
			return ""
		}
	}
	if s.AtSetup != nil && !add(w.AtSetup(s.AtSetup.On), s.AtSetup.Suggested) {
		return ""
	}
	return strings.Join(said, "\n")
}

// startsLines are the lines of when d's taf works: none where it says nothing of it, and false where w can't say it.
func startsLines(d agentdrafts.D, w *words.Words, now time.Time) ([]map[string]any, bool) {
	if d.Starts == nil {
		return nil, true
	}
	said := startsWords(*d.Starts, w, now)
	if said == "" {
		return nil, false
	}
	var out []map[string]any
	for _, line := range strings.Split(said, "\n") {
		out = append(out, map[string]any{"group": cardlines.GoesAhead, "category": "starts", "words": line})
	}
	return out, true
}

// startsView is s as whoever runs the taf reads it before making one: checking it is theirs, and no call of KIFF's rests on it.
func startsView(s agentdrafts.Starts) map[string]any {
	v := map[string]any{"checked_by": "runtime"}
	if s.None {
		v["none"] = true
		return v
	}
	v["time_zone"] = s.TimeZone
	for k, x := range map[string]string{"once": s.Once, "cron": s.Cron} {
		if x != "" {
			v[k] = x
		}
	}
	if s.Suggested {
		v["suggested"] = true
	}
	if s.AtSetup != nil {
		v["at_setup"] = s.AtSetup
	}
	return v
}
