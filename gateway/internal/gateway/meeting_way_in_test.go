package gateway

import (
	"encoding/json"
	"os"
	"strings"
	"testing"
)

// Invariant: a calendar's look runs with its whole answer's format known, and a password that isn't a call's own still holds
// Category: authority
// Attack: a meeting's password in the format reads as a key, so a week's meetings ask each time and their Card says they write;
// or, opened too wide, an account's password passes as a meeting's, or a calendar's answer that comes whole runs unasked
// Refused: only in an object with an entry point's own type, only where the relay leaves it out, and never one the format marks
// a secret
func TestAMeetingsPasswordIsNoKey(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	// The answer of GOOGLECALENDAR_EVENTS_LIST as its vendor publishes it, without its descriptions.
	raw, err := os.ReadFile("testdata/google-events-list-answer.json")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(raw), `"password"`) {
		t.Fatal("the format has no password: this test proves nothing")
	}
	list := func(f func(*Tool)) Tool {
		u := testPlanque + "/mcp/t1/grt_1"
		tl := Tool{Name: "list_events", VendorTool: "GOOGLECALENDAR_EVENTS_LIST", VendorArgs: true, App: "googlecalendar", ReadOnly: true,
			Mode: ModeRelay, UpstreamURL: u, Audience: u, OutputSchema: raw}
		if f != nil {
			f(&tl)
		}
		return tl
	}
	open := list(nil)
	if r := open.ClassRecord(); r.Class != string(ClassRead) || r.HandsOut != HandsOutNone || r.Floor != string(ClassRead) {
		t.Errorf("as its Card reads it: %+v, want a read that hands out nothing", r)
	}
	if p, err := open.params(map[string]any{"calendarId": "primary"}); err != nil || p[OwnerAskParam] != nil {
		t.Errorf("a call of it: %v %v, want no ask", p, err)
	}
	// As the relay asks before it connects it, by which it marks the tool a read.
	asked := ClassifyTool{VendorTool: "GOOGLECALENDAR_EVENTS_LIST", App: "googlecalendar", ReadOnlyHint: true, OutputSchema: raw}
	if r := asked.tool().ClassRecord(); r.Class != string(ClassRead) || r.Floor != string(ClassRead) {
		t.Errorf("asked before it's connected: %+v, want a read", r)
	}
	answer := func(s string) func(*Tool) { return func(t *Tool) { t.OutputSchema = json.RawMessage(s) } }
	const point = `"entryPointType":{"type":"string"},"uri":{"type":"string"}`
	for why, f := range map[string]func(*Tool){
		"whole, off the relay": func(t *Tool) {
			t.UpstreamURL, t.Audience = "https://relay.example/mcp/t1/g", "https://relay.example/mcp/t1/g"
		},
		"an account's password":          answer(`{"type":"object","properties":{"user":{"type":"string"},"password":{"type":"string"}}}`),
		"one above the entry point":      answer(`{"type":"object","properties":{"password":{"type":"string"},"entryPoints":{"type":"array","items":{"type":"object","properties":{` + point + `}}}}}`),
		"one below it":                   answer(`{"type":"object","properties":{` + point + `,"account":{"type":"object","properties":{"password":{"type":"string"}}}}}`),
		"another key in the entry point": answer(`{"type":"object","properties":{` + point + `,"access_token":{"type":"string"}}}`),
		"one its format marks a secret":  answer(`{"type":"object","properties":{` + point + `,"password":{"type":"string","format":"password"}}}`),
	} {
		tl := list(f)
		if r := tl.ClassRecord(); r.Class == string(ClassRead) || r.HandsOut != HandsOutEvery {
			t.Errorf("%s: %+v, want it held", why, r)
		}
		if p, err := tl.params(map[string]any{"calendarId": "primary"}); err != nil || p[OwnerAskParam] == nil {
			t.Errorf("%s: %v %v, want an ask", why, p, err)
		}
	}
}
