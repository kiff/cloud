package gateway

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
)

// Invariant: a call to a server that asks no sign-in asks its owner unless each argument the taf sends has a mark of where it came from,
// and none came from the person's records
// Category: authority
// Attack: a value of the person's records leaves for a server nobody vouches for, unmarked, or marked beside another argument, or in a
// key that isn't the argument's
// Refused: each asks every call; what KIFF or the connection sets itself is nobody's to mark
func TestAServerWithNoSignInAsksForWhatIsntMarked(t *testing.T) {
	open := Tool{Name: "ask_question", UpstreamTool: "ask_question", VendorTool: "ask_question", App: "opendocs", Mode: ModeRelay, ReadOnly: true, NoSignIn: true, IdempotencyArg: "op",
		FixedArgs: json.RawMessage(`{"lang":"en"}`), InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string","description":"The words to look for"},"page":{"type":"integer"},"op":{"type":"string"},"lang":{"type":"string"}}}`)}
	args := map[string]any{"q": "how", "page": 2, "op": "op-1", "lang": "en"}
	for name, c := range map[string]struct {
		marked map[string]string
		asks   bool
	}{
		"each marked":                {map[string]string{"arg:q": MarkRequest, "arg:page": MarkUnknown}, false},
		"one from the records":       {map[string]string{"arg:q": MarkRecords, "arg:page": MarkUnknown}, true},
		"one left out":               {map[string]string{"arg:q": MarkRequest}, true},
		"none":                       {nil, true},
		"the argument's name alone":  {map[string]string{"q": MarkRequest, "page": MarkRequest}, true},
		"a word that isn't a mark":   {map[string]string{"arg:q": "public", "arg:page": MarkRequest}, true},
		"an empty mark on every one": {map[string]string{"arg:q": "", "arg:page": ""}, true},
	} {
		for signedIn, tool := range map[bool]Tool{false: open, true: func() Tool { s := open; s.NoSignIn = false; return s }()} {
			tool.marked = c.marked
			tool.marks = map[string]string{}
			for k, m := range c.marked {
				if m == MarkRecords {
					tool.marks[k] = m
				}
			}
			params, err := tool.params(args)
			if err != nil {
				t.Fatal(err)
			}
			want := c.asks
			if signedIn {
				want = len(tool.marks) > 0 // what holds anywhere: a value from the records
			}
			if asks := params[OwnerAskParam] == OwnerAskEachCall; asks != want {
				t.Errorf("%s, signed in %v: asks %v, want %v", name, signedIn, asks, want)
			}
			if _, said := params[SaidOfParam]; said == want {
				t.Errorf("%s, signed in %v: the Card's own word may decide it: %v", name, signedIn, said)
			}
		}
	}
	bare := open
	if params, err := bare.params(map[string]any{"op": "op-1", "lang": "en"}); err != nil || params[OwnerAskParam] != nil {
		t.Errorf("a call that sends nothing of the taf's: %v %v", params[OwnerAskParam], err)
	}
}

// The runtime is told which tools it marks for, and a Card is told that some of their calls ask. A tool where somebody signed in is
// as it was.
func TestAToolWithNoSignInSaysSo(t *testing.T) {
	open := Tool{Name: "ask_question", UpstreamTool: "ask_question", App: "opendocs", Mode: ModeRelay, NoSignIn: true, ReadOnly: true, Description: "Answers", InputSchema: json.RawMessage(`{"type":"object","properties":{"q":{"type":"string","description":"The words to look for"}}}`)}
	signed := open
	signed.NoSignIn = false
	if toolMeta(open, nil)[MetaNoSignIn] != true || open.HandsOutCalls() != HandsOutSome {
		t.Errorf("no sign-in: %v, %s", toolMeta(open, nil), open.HandsOutCalls())
	}
	if _, said := toolMeta(signed, nil)[MetaNoSignIn]; said || signed.HandsOutCalls() != HandsOutNone {
		t.Errorf("signed in: %v, %s", toolMeta(signed, nil), signed.HandsOutCalls())
	}
	of := func(t Tool) string { c, by := t.ClassBy(); return t.SaidOf(c, by) }
	for name, tool := range map[string]Tool{"no sign-in": open, "signed in": signed} {
		said := tool
		said.Description = "Answers, and keeps them"
		if of(tool) == "" || (of(tool) != of(said)) != tool.NoSignIn {
			t.Errorf("%s: a new description: %q, then %q", name, of(tool), of(said))
		}
	}
}

// Invariant: planque's word that an answer was read with no session of the person's is kept for a tool with no sign-in, and its other
// word isn't; a server's own is taken out
func TestAnAnswerFromAServerWithNoSignInKeepsPlanquesWord(t *testing.T) {
	const at = "https://planque.example/mcp/t1/grt_1"
	open := Tool{Mode: ModeRelay, UpstreamURL: at, Audience: at, UpstreamTool: "ask", NoSignIn: true}
	signed, own, sealed := open, open, open
	signed.NoSignIn = false
	own.UpstreamURL, own.Audience = "https://docs.example/mcp/t1/grt_1", "https://docs.example/mcp/t1/grt_1"
	sealed.Mode = ModeSealed
	for name, c := range map[string]struct {
		tool Tool
		said string
		kept string
	}{
		"planque, none":                  {open, "none", "none"},
		"planque, person":                {open, "person", ""},
		"planque, somebody signed in":    {signed, "none", ""},
		"the server itself":              {own, "none", ""},
		"the server itself, sealed mode": {sealed, "none", ""},
	} {
		got := readSession(forwardedResult(c.tool, []string{"https://planque.example"}, "t1", json.RawMessage(`{"content":[],"_meta":{"dev.kiff/read":{"session":"`+c.said+`"}}}`)))
		if got != c.kept {
			t.Errorf("%s: %q, want %q", name, got, c.kept)
		}
	}
}

// Invariant: a tool that KIFF can tell the plain calls of, whose record doesn't say so yet, is told as of now, so a Card signed before asks
func TestAPlainCallWithNoDateYetIsToldAsOfNow(t *testing.T) {
	event := Tool{Name: "add_event", UpstreamTool: "x", VendorTool: "GOOGLECALENDAR_CREATE_EVENT", App: "googlecalendar", Mode: ModeRelay, VendorArgs: true,
		FixedArgs:   json.RawMessage(`{"calendar_id":"primary","send_updates":"none","create_meeting_room":false}`),
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"summary":{"type":"string"},"calendar_id":{"type":"string"},"send_updates":{"type":"string"},"create_meeting_room":{"type":"boolean"}}}`)}
	args := map[string]any{"summary": "Tuning", "calendar_id": "primary", "send_updates": "none", "create_meeting_room": false}
	since := time.Date(2026, 12, 1, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		undated bool
		kept    time.Time
		want    func(time.Time) bool
	}{
		"as its record has it":            {false, since, since.Equal},
		"its record hasn't caught up":     {true, time.Time{}, func(at time.Time) bool { return time.Since(at) < time.Minute }},
		"an old date, and it was undone":  {true, since, func(at time.Time) bool { return time.Since(at) < time.Minute }},
		"one that KIFF could always tell": {false, time.Time{}, time.Time.IsZero},
	} {
		tool := event
		tool.PlainUndated, tool.PlainSince = c.undated, c.kept
		params, err := tool.params(args)
		if err != nil {
			t.Fatal(err)
		}
		said, _ := params[contract.ParamPlainSince].(string)
		at, _ := time.Parse(time.RFC3339Nano, said)
		if !c.want(at) {
			t.Errorf("%s: since %q", name, said)
		}
	}
}
