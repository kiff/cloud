package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a tool only some of whose calls reach or let in somebody is said to ask for those, and to go ahead with the others only where they do
// Category: authority
// Attack: an event's guests, or a file in a shared folder, are drawn as a plain change that goes ahead; or a Card that stops every call says some run
// Refused: the calls that send the argument keep the tool's own gate, and a count of 0 stops them all
func TestAToolHeldForAnArgumentSaysWhichCallsAsk(t *testing.T) {
	t.Parallel()
	const irreversible = "irreversible"
	open := []map[string]any{{"class": irreversible}}
	count := func(n int) []map[string]any {
		return []map[string]any{{"quantity": "count", "limit": n, "window": "calendar_day"}}
	}
	none := []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}} // KIFF's own ceiling, no count of the person's
	for name, c := range map[string]struct {
		tool         tooloutcome.ToolClass
		opens        []map[string]any
		counts       []map[string]any
		home         string
		out, changes string
	}{
		"asks for a guest, adds the rest":        {tooloutcome.ToolClass{Class: irreversible, Known: true, Sheds: true, HandsOutRead: true}, open, none, "owner", "asks_first", "goes_ahead"},
		"and where its answer has a link":        {tooloutcome.ToolClass{Class: irreversible, Known: true, Sheds: true, HandsOut: true, HandsOutRead: true}, open, none, "owner", "asks_first", "goes_ahead"},
		"its fact is on every call":              {tooloutcome.ToolClass{Class: irreversible, Known: true, HandsOutRead: true}, open, none, "owner", "", "asks_first"},
		"a count of the person's own answers it": {tooloutcome.ToolClass{Class: irreversible, Known: true, Sheds: true, HandsOutRead: true}, open, count(10), "owner", "", "goes_ahead"},
		"a count of 0 stops every call":          {tooloutcome.ToolClass{Class: irreversible, Known: true, Sheds: true, HandsOutRead: true}, open, count(0), "owner", "", "asks_first"},
		"and refuses them all with no way home":  {tooloutcome.ToolClass{Class: irreversible, Known: true, Sheds: true, HandsOutRead: true}, open, count(0), "refuse", "", "cant"},
	} {
		r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"update_note": c.tool}))
		grant := map[string]any{"action": "update_note"}
		if c.opens != nil {
			grant["opens"] = c.opens
		}
		card := map[string]any{"id": "rae-event", "subject": "rae", "domain": "gateway", "grants": []map[string]any{grant}, "aggregates": c.counts}
		if c.home != "" {
			card["on_exceed"] = c.home
		}
		code, out := r.submit(admin(), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card}})
		if groups, _ := groupsOf(t, out); groups["data_out"] != c.out || groups["change"] != c.changes {
			t.Errorf("%s: %d %v, want data out %q, changes %q: %v", name, code, groups, c.out, c.changes, out["error"])
		}
	}
}
