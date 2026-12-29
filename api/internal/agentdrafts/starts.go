package agentdrafts

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
)

// Starts is when a draft's taf works: part of the version its person signs (VersionStarting), so nobody gives it other hours on
// that yes. KIFF keeps no timetable, starts nothing and decides no call by it: whoever runs the taf reads it from the draft that
// was signed, and makes no taf with another.
type Starts struct {
	// Once is a day and an hour on TimeZone's own clock, "2027-01-14T09:00"; Cron a timetable in five fields. At most one.
	Once string `json:"once,omitempty"`
	Cron string `json:"cron,omitempty"`
	// TimeZone is where those hours are.
	TimeZone string `json:"time_zone"`
	// Suggested is that they were the assistant's idea, and not its person's.
	Suggested bool `json:"suggested,omitempty"`
	// AtSetup is a first run as soon as the taf is set up.
	AtSetup *AtSetup `json:"at_setup,omitempty"`
}

// AtSetup is that first run.
type AtSetup struct {
	// On is what it works on, in the assistant's words, which KIFF quotes: held to what a job may hold (CheckJob).
	On        string `json:"on"`
	Suggested bool   `json:"suggested,omitempty"`
}

// MaxCron is the longest timetable, in bytes.
const MaxCron = 200

// CheckStarts is why s can't stand on what a person signs, or nil. That its hours can be said is its caller's to check.
func CheckStarts(s Starts) error {
	switch {
	case s.Once != "" && s.Cron != "":
		return errors.New("starts has once or cron, not both")
	case s.Once == "" && s.Cron == "" && s.AtSetup == nil:
		return errors.New("starts says when the taf works: once, cron or at_setup; leave it out where there's nothing to say")
	case len(s.Cron) > MaxCron || strings.Join(strings.Fields(s.Cron), " ") != s.Cron:
		return errors.New("starts.cron is five fields with one space between them")
	case s.Suggested && s.Once == "" && s.Cron == "":
		return errors.New("starts.suggested is of once or cron: a first run has its own")
	case s.AtSetup == nil:
		return nil
	case s.Once != "":
		return errors.New("a taf that works once has no at_setup beside it")
	case s.AtSetup.On == "":
		return errors.New("starts.at_setup.on is what the first run works on")
	}
	if err := CheckJob(s.AtSetup.On); err != nil {
		return errors.New("starts.at_setup.on: " + strings.TrimPrefix(err.Error(), "job "))
	}
	return nil
}

// VersionStarting is version for a draft that says when its taf works, so its person signs that too.
func VersionStarting(version string, s Starts) string {
	h := sha256.New()
	put := func(p string) {
		h.Write([]byte(p))
		h.Write([]byte{0})
	}
	yes := map[bool]string{true: "suggested"}
	for _, p := range []string{version, "starts.v1", s.Once, s.Cron, s.TimeZone, yes[s.Suggested]} {
		put(p)
	}
	if s.AtSetup != nil {
		put("at_setup")
		put(s.AtSetup.On)
		put(yes[s.AtSetup.Suggested])
	}
	return hex.EncodeToString(h.Sum(nil))
}
