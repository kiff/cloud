package handlers

import (
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// k4UniversalTimes reads KIFF_K4_UNIVERSAL's entries, each "tenant@<RFC 3339
// switch time>", into each account's switch time to K4's universal classes.
// An entry with no account or a time that doesn't read is left out: that
// account carries nothing over (mandate.CarriedOver).
func k4UniversalTimes(entries []string) map[string]time.Time {
	var out map[string]time.Time
	for _, e := range entries {
		id, at, ok := strings.Cut(strings.TrimSpace(e), "@")
		if !ok || strings.TrimSpace(id) == "" {
			continue
		}
		t, err := time.Parse(time.RFC3339, strings.TrimSpace(at))
		if err != nil {
			continue
		}
		if out == nil {
			out = map[string]time.Time{}
		}
		out[strings.TrimSpace(id)] = t.UTC()
	}
	return out
}

// WithMandatesK4Universal gives an agent's Card read the same switch times
// the decision reads (WithProposalsK4Universal), so a grant the universal
// classes' carry-over opens isn't shown as closed.
func WithMandatesK4Universal(entries ...string) MandatesOption {
	return func(h *MandatesHandler) { h.k4Universal = k4UniversalTimes(entries) }
}

// closedClass is the class K4 refuses on g's tool under m, or "" when
// nothing is refused for its class: the class the gateway recorded for the
// tool is gated (irreversible, delete, money), no opening of g names that
// class, and the universal classes' carry-over doesn't open it either (the
// same rule as mandate.CarriedOver: a tool raised to irreversible by
// "unknown is closed" alone, on a Card whose terms were signed before the
// account's switch). An agent reads it on its Card, so it never reads a tool
// as granted when KIFF refuses each of its calls. A tool with no recorded
// class says nothing: its class is only known call by call.
//
// An opening for one value of one argument counts as an opening here: the
// Card's grants show it, and the calls it names are not refused.
func closedClass(m mandate.Mandate, g mandate.Grant, tc tooloutcome.ToolClass, since time.Time) string {
	if !mandate.GatedClass(tc.Class) {
		return ""
	}
	for _, o := range g.Opens {
		if o.Class == tc.Class {
			return ""
		}
	}
	if tc.Class == mandate.ClassIrreversible && tc.Unknown && !since.IsZero() &&
		!m.RevisedAt.IsZero() && m.RevisedAt.Before(since) {
		return ""
	}
	return tc.Class
}

// withClosed adds to each grant view of m (grantsView, in the same order)
// the class K4 refuses on its tool until the owner opens it ("closed").
func withClosed(views []map[string]any, m mandate.Mandate, classes map[string]tooloutcome.ToolClass, since time.Time) {
	for i, g := range m.Grants {
		if i >= len(views) {
			return
		}
		tc, ok := classes[g.Action]
		if !ok {
			continue
		}
		if c := closedClass(m, g, tc, since); c != "" {
			views[i]["closed"] = []string{c}
		}
	}
}
