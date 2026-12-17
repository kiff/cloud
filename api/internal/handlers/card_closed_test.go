package handlers

import (
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// A grant's tool reads as closed exactly when the decision would refuse its
// class (mandate.Evaluate on K4): a gated class no opening names. Nothing is
// carried over: a tool "unknown is closed" made irreversible is closed on
// every Card until one opens it, however long ago the Card was signed.
func TestAGrantIsClosedExactlyWhenK4RefusesItsClass(t *testing.T) {
	irr := tooloutcome.ToolClass{Class: mandate.ClassIrreversible}
	irrUnknown := tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true}
	for _, c := range []struct {
		name  string
		tc    tooloutcome.ToolClass
		opens []mandate.Opening
		want  string
	}{
		{"a write is never closed", tooloutcome.ToolClass{Class: "write"}, nil, ""},
		{"a read is never closed", tooloutcome.ToolClass{Class: "read"}, nil, ""},
		{"irreversible, nothing opened", irr, nil, mandate.ClassIrreversible},
		{"delete, nothing opened", tooloutcome.ToolClass{Class: mandate.ClassDelete}, nil, mandate.ClassDelete},
		{"money, nothing opened", tooloutcome.ToolClass{Class: mandate.ClassMoney}, nil, mandate.ClassMoney},
		{"irreversible, opened", irr, []mandate.Opening{{Class: mandate.ClassIrreversible}}, ""},
		{"irreversible, opened for one value", irr, []mandate.Opening{{Class: mandate.ClassIrreversible, Argument: "status", Value: "finalize"}}, ""},
		{"money, another class opened", tooloutcome.ToolClass{Class: mandate.ClassMoney}, []mandate.Opening{{Class: mandate.ClassIrreversible}}, mandate.ClassMoney},
		{"unknown, nothing opened", irrUnknown, nil, mandate.ClassIrreversible},
		{"unknown, opened", irrUnknown, []mandate.Opening{{Class: mandate.ClassIrreversible}}, ""},
	} {
		g := mandate.Grant{Action: "act", Opens: c.opens}
		m := mandate.Mandate{ID: "m", Grants: []mandate.Grant{g}}
		if got := closedClass(g, c.tc); got != c.want {
			t.Errorf("%s: closedClass = %q, want %q", c.name, got, c.want)
		}
		// The decision agrees: a closed class is refused, any other isn't.
		req := mandate.Request{Action: "act", Class: c.tc.Class, K4: true}
		if c.opens != nil && c.opens[0].Argument != "" {
			// An opening for one value: the call that names it runs.
			req.ClassArgs = map[string]string{c.opens[0].Argument: c.opens[0].Value}
		}
		refused := mandate.GatedClass(req.Class) && !mandate.Opened(m, req)
		if refused != (c.want != "") {
			t.Errorf("%s: the decision refuses = %v, the Card read closed = %q", c.name, refused, c.want)
		}
	}
}

// Each grant view gets its own tool's closed class, by its action; a tool
// with no recorded class gets none.
func TestWithClosedMarksEachGrantByItsTool(t *testing.T) {
	m := mandate.Mandate{ID: "m", Grants: []mandate.Grant{
		{Action: "send"}, {Action: "list"}, {Action: "unrecorded"}, {Action: "pay", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}},
	}}
	classes := map[string]tooloutcome.ToolClass{
		"send": {Class: mandate.ClassIrreversible}, "list": {Class: "read"}, "pay": {Class: mandate.ClassMoney},
	}
	views := grantsView(m.Grants)
	withClosed(views, m, classes)
	for i, want := range [][]string{{mandate.ClassIrreversible}, nil, nil, nil} {
		got, _ := views[i]["closed"].([]string)
		if !slices.Equal(got, want) {
			t.Errorf("grant %s: closed = %v, want %v", m.Grants[i].Action, got, want)
		}
	}
}
