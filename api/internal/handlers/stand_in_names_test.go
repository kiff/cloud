package handlers

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a tool is told from another of its name by its app, and never by a name that was made for it
// Category: words
// Attack: two calendars' tools are both titled "Add an event"; each reads "Add an event · connector 32c70aaf5f0b…", on the card its
// person signs and in large letters over the call that waits, so nobody can say which calendar it is
// Refused: each reads by its app; a call of one signed that way before reads without it, by the vendor's own name where two would read the same
func TestATwinOfAnotherAppIsToldApartByItsApp(t *testing.T) {
	t.Parallel()
	const mine, theirs = "connector_32c70aaf5f0b4e6d8c1a2b3c4d5e6f70_ab12", "connector_aa11bb22cc33dd44ee55ff6600112233_cd34"
	class := func(app, name string) tooloutcome.ToolClass {
		return tooloutcome.ToolClass{Class: "change", Known: true, App: app, AppName: name}
	}
	tools := jobTools{classedTools{mine: class("googlecalendar", "Google Calendar"), theirs: class("outlook", "Outlook")}, fakeTitles{mine: "Add an event", theirs: "Add an event"}}
	r := newDraftRigOn(t, namedGateway{stubDomainSource{yaml: linesYAML}}, WithMandatesToolTitles(tools))
	names, err := r.h.namesRead(httptest.NewRequest(http.MethodGet, "/", nil), "t1", map[string]string{mine: mine, theirs: theirs}, tools.classedTools)
	if err != nil || names[mine] != "Add an event · Google Calendar" || names[theirs] != "Add an event · Outlook" {
		t.Errorf("read by %v, %v", names, err)
	}
	delete(tools.classedTools, theirs) // the app of one isn't known: the other's is said, and no code stands in for it
	if names, err := r.h.namesRead(httptest.NewRequest(http.MethodGet, "/", nil), "t1", map[string]string{mine: mine, theirs: theirs}, tools.classedTools); err != nil || names[mine] != "Add an event · Google Calendar" || names[theirs] != "Add an event" {
		t.Errorf("one of no known app: %v, %v", names, err)
	}
	// Two of an app nobody can name aren't told apart by a code: the draft says so.
	if names, err := r.h.namesRead(httptest.NewRequest(http.MethodGet, "/", nil), "t1", map[string]string{mine: mine, theirs: theirs}, nil); err == nil {
		t.Errorf("signed by %v", names)
	}

	signed := func(more string) agentdrafts.NamesByAgent {
		return agentdrafts.NamesByAgent{"rae": {mine: "Add an event · connector 32c70aaf5f0b4e6d8c1a2b3c4d5e6f70 ab12", theirs: more}}
	}
	vendors := map[string]string{mine: "GOOGLECALENDAR_CREATE_EVENT"}
	for more, want := range map[string]string{
		"Read a mail": "Add an event",
		"Add an event · connector aa11bb22cc33dd44ee55ff6600112233 cd34": "Add an event · googlecalendar create event",
	} {
		v := map[string]any{}
		titleHeld(v, mandate.Exception{Subject: "rae", Action: mine}, signed(more), nil, vendors)
		if got := v["title"]; got != signedTitle(want) {
			t.Errorf("beside %q: %q, want %q", more, got, want)
		}
		if out := withHeldWords(v, mandate.Exception{ID: "x", Subject: "rae", Action: mine}, "", wordsIn(langEN)); strings.Contains(mustJSON(t, out), "connector") {
			t.Errorf("beside %q the call that waits still says it: %v", more, out)
		}
	}
	// A title that a person's own app gives is theirs, whatever word it has.
	v := map[string]any{}
	titleHeld(v, mandate.Exception{Subject: "rae", Action: "a"}, agentdrafts.NamesByAgent{"rae": {"a": "Call · connector 7"}}, nil, nil)
	if v["title"] != signedTitle("Call · connector 7") {
		t.Errorf("cut: %v", v["title"])
	}
}
