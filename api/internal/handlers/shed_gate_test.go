package handlers

import (
	"encoding/json"
	"net/http"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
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

// Invariant: a Card's page says of a tool's plain calls what KIFF does with them on that Card: they ask where it was signed before KIFF could tell
// Category: truth
// Attack: "goes ahead" on a page whose Card holds each booking, or "asks" on one signed since
// Refused: the page and the decision read the same date
func TestAPageSaysThatPlainCallsAskWhereItsCardIsOlder(t *testing.T) {
	told := time.Date(2026, 12, 29, 19, 0, 0, 0, time.UTC)
	for name, tc := range map[string]tooloutcome.ToolClass{"some of its calls": {Class: "irreversible", Known: true, Sheds: true, HandsOutRead: true}, "all of them": {Class: "write", Known: true, HandsOutRead: true}} {
		tc.PlainSince = told
		for when, c := range map[string]struct {
			signed time.Time
			asks   bool
		}{"before": {told.Add(-time.Hour), true}, "since": {told.Add(time.Hour), false}, "not yet": {time.Time{}, false}} {
			g := mandate.Grant{Action: "add_event", Opens: []mandate.Opening{{Class: "irreversible"}}}
			m := mandate.Mandate{ID: "c", Subject: "rae", Domain: "gateway", OnExceed: mandate.OnExceedOwner, SignedAt: c.signed, Aggregates: []mandate.Aggregate{mandate.KIFFGuard()}, Grants: []mandate.Grant{g}}
			v := gateOf(m, g, tc)
			if all := v.gate == gateAsks && v.why == ""; all != c.asks {
				t.Errorf("%s, signed %s: %+v", name, when, v)
			}
		}
	}
}

// Invariant: a person's lines name the app each is about, as its relay calls it, and call a delete a delete
// Category: words
// Attack: a parent signs "change something: goes ahead", and can't tell that it's their calendar, or that something else is deleted
// Refused: an app nobody named is named by nobody: the line then speaks of its kind alone
func TestADraftsLinesNameTheApp(t *testing.T) {
	t.Parallel()
	var served []map[string]any
	draw := func(event tooloutcome.ToolClass) []string {
		r := newDraftRigOn(t, stubDomainSource{yaml: linesYAML}, WithMandatesToolTitles(classedTools{"update_note": event,
			"mystery_tool": {Class: "read", Known: true, HandsOutRead: true, AppName: "Outlook"}}))
		rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{
			map[string]any{"id": "rae-dates", "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": "update_note", "opens": []map[string]any{{"class": event.Class}}}},
				"aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}},
			map[string]any{"id": "rae-mail", "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": "mystery_tool"}},
				"aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}}})
		var out map[string]any
		if _ = json.Unmarshal(rr.Body.Bytes(), &out); rr.Code != http.StatusOK || out["category_lines"] == nil {
			t.Fatalf("%d %v", rr.Code, out)
		}
		var said []string
		served = nil
		for _, l := range out["category_lines"].([]any) {
			served = append(served, l.(map[string]any))
			said = append(said, l.(map[string]any)["words"].(string))
		}
		return said
	}
	date := tooloutcome.ToolClass{Class: "irreversible", Known: true, Sheds: true, HandsOut: true, HandsOutRead: true, AppName: "Google Calendar"}
	if got := draw(date); !slices.Equal(got[:3], []string{"Read in Outlook: goes ahead", "Add or change something in Google Calendar: goes ahead",
		"Share something, or invite someone or let them in, with Google Calendar: asks you first"}) {
		t.Errorf("a date: %q", got)
	}
	bin := tooloutcome.ToolClass{Class: "delete", Known: true, HandsOutRead: true, AppName: "Google Calendar"}
	if got := draw(bin); got[1] != "Delete something in Google Calendar: goes ahead" {
		t.Errorf("a delete the person opened and counted: %q", got)
	}
	if l := served[1]; l["act"] != "delete" || l["category"] != "change" || !reflect.DeepEqual(l["apps"], []any{"Google Calendar"}) {
		t.Errorf("a delete as an app reads it: %v", l)
	}
	date.AppName = ""
	if got := draw(date); got[1] != "Change something: goes ahead" {
		t.Errorf("an app nobody named: %q", got)
	}
}
