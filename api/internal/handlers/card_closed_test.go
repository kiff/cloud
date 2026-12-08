package handlers

import (
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// A grant's tool reads as closed exactly when the decision would refuse its
// class (mandate.Evaluate on K4): a gated class no opening names and the
// universal classes' carry-over doesn't open.
func TestAGrantIsClosedExactlyWhenK4RefusesItsClass(t *testing.T) {
	since := time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC)
	before, after := since.Add(-time.Hour), since.Add(time.Hour)
	irr := tooloutcome.ToolClass{Class: mandate.ClassIrreversible}
	irrUnknown := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true}
	for _, c := range []struct {
		name    string
		tc      tooloutcome.ToolClass
		opens   []mandate.Opening
		revised time.Time
		since   time.Time
		want    string
	}{
		{"a write is never closed", tooloutcome.ToolClass{Class: "write"}, nil, after, since, ""},
		{"a read is never closed", tooloutcome.ToolClass{Class: "read"}, nil, after, since, ""},
		{"irreversible, nothing opened", irr, nil, after, since, mandate.ClassIrreversible},
		{"delete, nothing opened", tooloutcome.ToolClass{Class: mandate.ClassDelete}, nil, after, since, mandate.ClassDelete},
		{"money, nothing opened", tooloutcome.ToolClass{Class: mandate.ClassMoney}, nil, after, since, mandate.ClassMoney},
		{"irreversible, opened", irr, []mandate.Opening{{Class: mandate.ClassIrreversible}}, after, since, ""},
		{"irreversible, opened for one value", irr, []mandate.Opening{{Class: mandate.ClassIrreversible, Argument: "status", Value: "finalize"}}, after, since, ""},
		{"money, another class opened", tooloutcome.ToolClass{Class: mandate.ClassMoney}, []mandate.Opening{{Class: mandate.ClassIrreversible}}, after, since, mandate.ClassMoney},
		{"unknown, Card signed before the switch: carried over", irrUnknown, nil, before, since, ""},
		{"unknown, Card revised after the switch", irrUnknown, nil, after, since, mandate.ClassIrreversible},
		{"unknown, no switch time", irrUnknown, nil, before, time.Time{}, mandate.ClassIrreversible},
		{"reviewed irreversible, Card before the switch: no carry-over", irr, nil, before, since, mandate.ClassIrreversible},
	} {
		g := mandate.Grant{Action: "act", Opens: c.opens}
		m := mandate.Mandate{ID: "m", RevisedAt: c.revised, Grants: []mandate.Grant{g}}
		if got := closedClass(m, g, c.tc, c.since); got != c.want {
			t.Errorf("%s: closedClass = %q, want %q", c.name, got, c.want)
		}
		// The decision agrees: a closed class is refused, any other isn't.
		req := mandate.Request{Action: "act", Class: c.tc.Class, K4: true}
		if c.tc.Unknown {
			req.ClassBy, req.UniversalSince = mandate.ClassByUnknown, c.since
		}
		refused := mandate.GatedClass(req.Class) && !mandate.Opened(m, req) && !mandate.CarriedOver(m, req)
		if c.opens != nil && c.opens[0].Argument != "" {
			// An opening for one value: the call that names it runs.
			req.ClassArgs = map[string]string{c.opens[0].Argument: c.opens[0].Value}
			refused = !mandate.Opened(m, req)
		}
		if refused != (c.want != "") {
			t.Errorf("%s: the decision refuses = %v, the Card read closed = %q", c.name, refused, c.want)
		}
	}
}

// Each grant view gets its own tool's closed class, by its action; a tool
// with no recorded class gets none.
func TestWithClosedMarksEachGrantByItsTool(t *testing.T) {
	m := mandate.Mandate{ID: "m", RevisedAt: time.Now(), Grants: []mandate.Grant{
		{Action: "send"}, {Action: "list"}, {Action: "unrecorded"}, {Action: "pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}},
	}}
	classes := map[string]tooloutcome.ToolClass{
		"send": {Class: mandate.ClassIrreversible}, "list": {Class: "read"}, "pay": {Class: mandate.ClassMoney},
	}
	views := grantsView(m.Grants)
	withClosed(views, m, classes, time.Time{})
	for i, want := range [][]string{{mandate.ClassIrreversible}, nil, nil, nil} {
		got, _ := views[i]["closed"].([]string)
		if !slices.Equal(got, want) {
			t.Errorf("grant %s: closed = %v, want %v", m.Grants[i].Action, got, want)
		}
	}
}

// KIFF_K4_UNIVERSAL reads the same for the Card read as for the decision.
func TestK4UniversalTimesReadsEachAccountsSwitch(t *testing.T) {
	got := k4UniversalTimes([]string{" t_a@2026-11-28T16:00:00Z ", "t_b@not-a-time", "@2026-11-28T16:00:00Z", "no-at", ""})
	if len(got) != 1 || !got["t_a"].Equal(time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC)) {
		t.Errorf("k4UniversalTimes = %v", got)
	}
	h := &MandatesHandler{}
	WithMandatesK4Universal("t_a@2026-11-28T17:00:00+01:00")(h)
	if !h.k4Universal["t_a"].Equal(time.Date(2026, 11, 28, 16, 0, 0, 0, time.UTC)) {
		t.Errorf("WithMandatesK4Universal = %v", h.k4Universal)
	}
}
