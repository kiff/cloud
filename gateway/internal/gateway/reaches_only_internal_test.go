package gateway

import (
	"encoding/json"
	"slices"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a send goes by its person's count only where their approval names everybody it goes to, its relay says the very same, and
// the call itself sends nothing but the message's words. Anything else can reach somebody nobody named, and is marked so
// Category: authority
// Attack: a relay says "only you" of an approval that said "can reach people outside"; the call adds a recipient the tool doesn't
// list; a server somebody runs says it of itself; a draft's id, an app whose fields nobody read, or a field KIFF fixes for another reason
// Refused: each is marked as reaching anybody, on the call and on the tool's record, so the Card's line asks as the call does
func TestASendIsHeldToWhoItsPersonSigned(t *testing.T) {
	const me, eve = "me@shop.example", "eve@else.example"
	schema := func(names ...string) json.RawMessage {
		props := map[string]any{"idem": map[string]any{"type": "string"}}
		for _, n := range names {
			props[n] = map[string]any{"type": "string"}
		}
		b, _ := json.Marshal(map[string]any{"type": "object", "properties": props})
		return b
	}
	rev := int64(3)
	tool := func(change func(*Tool)) Tool {
		t := Tool{Name: "mail_me_a1b2", UpstreamTool: "mail_me_a1b2", App: "outlook", VendorTool: "OUTLOOK_SEND_EMAIL", Mode: ModeRelay, IdempotencyArg: "idem", InputSchema: schema("subject", "body"),
			ReachesOnly: []string{me}, SignedOnly: []string{me}, ProfileRevision: &rev}
		change(&t)
		return t
	}
	words := map[string]any{"subject": "New contacts", "body": "Two.", "idem": "k"}
	and := func(name string, v any) map[string]any {
		out := map[string]any{name: v}
		for k, x := range words {
			out[k] = x
		}
		return out
	}
	const anyone, only, nobody = "anyone", "only", "none"
	for name, c := range map[string]struct {
		tool   Tool
		args   map[string]any
		marked bool
		record string
	}{
		"signed, and nothing but its words": {tool(func(*Tool) {}), words, false, only},
		"the same, in another order": {tool(func(t *Tool) {
			t.ReachesOnly, t.SignedOnly = []string{me, "ana@shop.example"}, []string{"ana@" + "SHOP.example", me}
		}), words, false, only},
		"not approved yet":                        {tool(func(t *Tool) { t.ProfileRevision, t.SignedOnly = nil, nil }), words, true, only},
		"approved as one that reaches anybody":    {tool(func(t *Tool) { t.SignedOnly = nil }), words, true, anyone},
		"approved for somebody else":              {tool(func(t *Tool) { t.SignedOnly = []string{eve} }), words, true, anyone},
		"approved for one of two":                 {tool(func(t *Tool) { t.ReachesOnly = []string{me, eve} }), words, true, anyone},
		"approved, and its relay says none":       {tool(func(t *Tool) { t.ReachesOnly = nil }), words, true, anyone},
		"a recipient the taf sets":                {tool(func(t *Tool) { t.InputSchema = schema("subject", "body", "to") }), and("to", eve), true, anyone},
		"a copy the taf may set":                  {tool(func(t *Tool) { t.InputSchema = schema("subject", "body", "cc_emails") }), words, true, anyone},
		"a recipient it doesn't list":             {tool(func(*Tool) {}), and("to", eve), true, only},
		"a copy it doesn't list":                  {tool(func(*Tool) {}), and("cc_emails", []any{eve}), true, only},
		"a field nobody read":                     {tool(func(*Tool) {}), and("reply_to", eve), true, only},
		"another mailbox, no address in its name": {tool(func(*Tool) {}), and("user_id", "boss"), true, only},
		"a thread, by its id":                     {tool(func(*Tool) {}), and("thread_id", "t1"), true, only},
		"an address inside its file":              {tool(func(t *Tool) { t.InputSchema = schema("subject", "body", "attachment") }), and("attachment", map[string]any{"name": "a", "cc": eve}), true, only},
		"a field that KIFF holds fixed":           {tool(func(t *Tool) { t.FixedArgs = json.RawMessage(`{"cc_emails":"eve@else.example"}`) }), words, true, anyone},
		"a server somebody runs":                  {tool(func(t *Tool) { t.Mode = ModeVerify }), words, true, anyone},
		"a draft sent by its id":                  {tool(func(t *Tool) { t.VendorTool, t.InputSchema = "OUTLOOK_SEND_DRAFT", schema("message_id") }), map[string]any{"message_id": "AAk"}, true, anyone},
		"an app nobody read":                      {tool(func(t *Tool) { t.App, t.VendorTool, t.InputSchema = "slack", "SLACK_SEND_MESSAGE", schema("text") }), map[string]any{"text": "hi"}, true, anyone},
		"a name with the address":                 {tool(func(t *Tool) { t.ReachesOnly, t.SignedOnly = []string{"Me <" + me + ">"}, []string{"Me <" + me + ">"} }), words, true, anyone},
		"a tool that reaches nobody": {tool(func(t *Tool) {
			t.App, t.VendorTool, t.InputSchema, t.ReachesOnly, t.SignedOnly = "", "close_dispute", schema("id"), nil, nil
		}), map[string]any{"id": "d1"}, false, nobody},
	} {
		p, err := c.tool.params(c.args)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := p[ReachesUnboundParam] == true; got != c.marked || p[ClassParam] != string(ClassIrreversible) {
			t.Errorf("%s: marked %v, class %v; want %v", name, got, p[ClassParam], c.marked)
		}
		// Who gets it is said to KIFF, so a held mail names them, exactly where the call is held to them.
		said, isSaid := p[contract.ParamReachesOnly].([]string)
		if want := !c.marked && c.record == only; isSaid != want || want && !slices.Equal(said, c.tool.SignedOnly) {
			t.Errorf("%s: KIFF is told it goes to %v", name, p[contract.ParamReachesOnly])
		}
		var is Reaches
		if err := json.Unmarshal(c.tool.ClassRecord().Reaches, &is); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		got := nobody
		switch {
		case is.Anyone:
			got = anyone
		case slices.Equal(is.Only, c.tool.ReachesOnly) && len(is.Only) > 0:
			got = only
		}
		if got != c.record {
			t.Errorf("%s: its record says %s (%+v), want %s", name, got, is, c.record)
		}
	}
	// The profile's own word, by operation: a send alone.
	profile := []byte(`{"operations":[{"tool":"a","kind":"write","effect":"sends","resource":{"noun":"message","only":["me@shop.example"]}},{"tool":"b","kind":"write","effect":"none_until_approved","resource":{"noun":"message","only":["me@shop.example"]}},{"tool":"c","kind":"write","effect":"sends","resource":{"noun":"message"}}]}`)
	for op, want := range map[string]int{"a": 1, "b": 0, "c": 0, "d": 0} {
		if f, err := profileOp(profile, op); err != nil || len(f.Only) != want {
			t.Errorf("operation %s: %v %v", op, f.Only, err)
		}
	}
}

// A Card may list who a tool goes to by its one address argument: with another beside it, listing one says nothing of the rest.
func TestOnlyOneAddressArgumentIsNamedOnTheRecord(t *testing.T) {
	for props, want := range map[string]string{`"to":{"type":"string"},"body":{"type":"string"}`: "to", `"to":{"type":"string"},"cc":{"type":"array"}`: ""} {
		var is Reaches
		tool := Tool{Name: "send_message", UpstreamTool: "send_message", ResourceArg: "to", InputSchema: json.RawMessage(`{"type":"object","properties":{` + props + `}}`)}
		if err := json.Unmarshal(tool.ClassRecord().Reaches, &is); err != nil || !is.Anyone || is.By != want {
			t.Errorf("%s: %+v %v, want by %q", props, is, err, want)
		}
	}
}

// Invariant: a tool that sends is recorded as one, whatever its class, so the Card's line says what it does; the record decides no call
// Category: truth of what's signed
// Attack: somebody signs "Add or change something in Outlook: goes ahead", and mail leaves in their name
// Refused: KIFF's record says that it sends, and to whom where that's settled; a draft and a change that asks nobody are no send
func TestAMailsRecordSaysThatItSends(t *testing.T) {
	words := json.RawMessage(`{"type":"object","properties":{"subject":{"type":"string"},"body":{"type":"string"}}}`)
	to := json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"},"body":{"type":"string"}}}`)
	mail := func(app, vendor string, schema json.RawMessage, only ...string) Tool {
		return Tool{Name: "mail", UpstreamTool: "mail", App: app, VendorTool: vendor, Mode: ModeRelay, InputSchema: schema, ReachesOnly: only}
	}
	// To one address as well, and its answer carries what lets somebody in: that stays on the record, whoever the mail goes to.
	letsIn := mail("outlook", "OUTLOOK_SEND_EMAIL", words, "me@shop.example")
	letsIn.OutputSchema = json.RawMessage(`{"type":"object","properties":{"access_token":{"type":"string"}}}`)
	// One more argument than a mail's own words, which a rule says can hand out: it's no mail that says words alone.
	takesMore := json.RawMessage(`{"type":"object","properties":{"subject":{"type":"string"},"body":{"type":"string"},"select":{"type":"string"}}}`)
	for name, c := range map[string]struct {
		tool     Tool
		sends    bool
		only     int
		handsOut string
	}{
		"a mail to one address":  {mail("outlook", "OUTLOOK_SEND_EMAIL", words, "me@shop.example"), true, 1, HandsOutNone},
		"one that lets in":       {letsIn, true, 1, HandsOutEvery},
		"one that takes more":    {mail("outlook", "OUTLOOK_SEND_EMAIL", takesMore, "me@shop.example"), true, 0, HandsOutSome},
		"a mail to anybody":      {mail("outlook", "OUTLOOK_SEND_EMAIL", to), true, 0, HandsOutSome},
		"a reply":                {mail("gmail", "GMAIL_REPLY_TO_THREAD", to), true, 0, ""},
		"a message in a channel": {mail("slack", "SLACK_SEND_MESSAGE", words), true, 0, ""},
		"a draft of a mail":      {mail("outlook", "OUTLOOK_CREATE_DRAFT", to), false, 0, ""},
		"an event":               {mail("googlecalendar", "GOOGLECALENDAR_CREATE_EVENT", to), false, 0, ""},
		"a delete":               {mail("outlook", "OUTLOOK_DELETE_MESSAGE", words), false, 0, ""},
	} {
		r := c.tool.ClassRecord()
		var who Reaches
		if err := json.Unmarshal(r.Reaches, &who); err != nil {
			t.Fatal(err)
		}
		if who.Sends != c.sends || len(who.Only) != c.only || c.handsOut != "" && r.HandsOut != c.handsOut {
			t.Errorf("%s: %s, %s; want sends %v, %d addresses, %s", name, r.Reaches, r.HandsOut, c.sends, c.only, c.handsOut)
		}
	}
}

// Invariant: a mail that takes its own words alone, to the addresses its person signed, hands out nothing by any of them, so its card says so; a call that sends
// more asks all the same
// Category: truth of what's signed
// Attack: a rule comes to name an argument of a mail's as one that hands out access, and the card goes on saying nothing of it; or a call sends an argument that the
// tool doesn't list
// Refused: no rule of any app names one; and the gateway marks that call, whatever the record says
func TestNoWordOfAMailsOwnHandsOut(t *testing.T) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || len(handsOutRules) == 0 {
		t.Fatalf("no rules read: %v", tablesErr)
	}
	for _, tool := range []string{"GMAIL_SEND_EMAIL", "GMAIL_REPLY_TO_THREAD", "OUTLOOK_SEND_EMAIL"} {
		for app, rules := range handsOutRules {
			for _, r := range rules {
				for _, a := range r.Arguments {
					if contract.MailSaysOnly(tool, []string{a}) {
						t.Errorf("%s's rule names %s, which %s takes as its own words: its record can't say none", app, a, tool)
					}
				}
			}
		}
	}
	m := Tool{Name: "mail", UpstreamTool: "mail", App: "outlook", VendorTool: "OUTLOOK_SEND_EMAIL", Mode: ModeRelay, ReachesOnly: []string{"me@shop.example"},
		InputSchema: json.RawMessage(`{"type":"object","properties":{"subject":{"type":"string"},"body":{"type":"string"}}}`)}
	if m.HandsOutCalls() != HandsOutNone || !m.handsOutOnCall(map[string]any{"body": "x", "select": "downloadUrl"}) || m.handsOutOnCall(map[string]any{"body": "x"}) {
		t.Errorf("a mail to one address: record %s", m.HandsOutCalls())
	}
}
