package handlers

import (
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// closedClass is the class K4 refuses on g's tool under m, or "" when
// nothing is refused for its class: the class the gateway recorded for the
// tool is gated (irreversible, delete, money) and no opening of g names that
// class, as the decision reads it (mandate.Opened). An agent reads it on its Card, so it never reads a tool
// as granted when KIFF refuses each of its calls. A tool with no recorded
// class says nothing: its class is only known call by call.
//
// An opening for one value of one argument counts as an opening here: the
// Card's grants show it, and the calls it names are not refused.
func closedClass(g mandate.Grant, tc tooloutcome.ToolClass) string {
	if !mandate.GatedClass(tc.Class) {
		return ""
	}
	for _, o := range g.Opens {
		if o.Class == tc.Class {
			return ""
		}
	}
	return tc.Class
}

// withClosed adds to each grant view of m (grantsView, in the same order)
// the class K4 refuses on its tool until the owner opens it ("closed").
func withClosed(views []map[string]any, m mandate.Mandate, classes map[string]tooloutcome.ToolClass) {
	for i, g := range m.Grants {
		if i >= len(views) {
			return
		}
		tc, ok := classes[g.Action]
		if !ok {
			continue
		}
		if c := closedClass(g, tc); c != "" {
			views[i]["closed"] = []string{c}
		}
	}
}
