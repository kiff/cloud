package gateway

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/kiff/cloud/gateway/internal/mcp"
)

// Invariant: a send's recipient binds only as one plain address, and only to a message the mailbox received from it,
// at the mailbox's own time, that its mail provider vouched for.
// Category: authority
// Attack: a list or a display name hiding a second address in the send's to; a message the taf itself sent to the
// address; a From the provider didn't authenticate; a received time KIFF can't read; the address in another case
// Refused: plainAddress refuses all but one plain address, and wroteIn counts only an authenticated message from it
func TestARecipientBindsOnlyToSomeoneWhoWroteInAuthenticated(t *testing.T) {
	for _, v := range []any{"ana@example.com", "ana.b+tag@shop.example"} {
		if _, ok := plainAddress(v); !ok {
			t.Errorf("%v: not read as one address", v)
		}
	}
	for _, v := range []any{"", " ana@example.com", "Ana <ana@example.com>", `"Alice <a@x.example>" , b@y.example`,
		"ana@example.com, eve@example.com", "ana@example.com;eve@example.com", "ana", 42, nil, []any{"ana@example.com"}} {
		if _, ok := plainAddress(v); ok {
			t.Errorf("%v: read as one plain address", v)
		}
	}
	if !sameAddress("ana@Example.COM", "ana@example.com") || sameAddress("Ana@example.com", "ana@example.com") {
		t.Error("the domain must compare in any case, the local part exactly")
	}

	l := RecipientLookup{RecipientArg: "to", Tool: "listMessages", Argument: "with", Items: "data", From: "from",
		Received: "received_at", Authenticated: "authenticated"}
	at := func(s string) time.Time { v, _ := time.Parse(time.RFC3339, s); return v }
	answer := func(msgs ...map[string]any) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"data": msgs})
		return mcp.TextResult(string(b), false)
	}
	ana := func(received string, authenticated any) map[string]any {
		return map[string]any{"from": "ana@example.com", "to": "owner@shop.example", "received_at": received, "authenticated": authenticated}
	}
	for name, c := range map[string]struct {
		raw  json.RawMessage
		want time.Time
	}{
		"wrote in, vouched for":           {answer(ana("2026-12-21T09:00:00Z", true)), at("2026-12-21T09:00:00Z")},
		"the latest of two":               {answer(ana("2026-12-20T09:00:00Z", true), ana("2026-12-21T08:00:00Z", true)), at("2026-12-21T08:00:00Z")},
		"the domain in another case":      {answer(map[string]any{"from": "ana@EXAMPLE.COM", "received_at": "2026-12-21T09:00:00Z", "authenticated": true}), at("2026-12-21T09:00:00Z")},
		"not vouched for":                 {answer(ana("2026-12-21T09:00:00Z", false)), time.Time{}},
		"a verdict that isn't true":       {answer(ana("2026-12-21T09:00:00Z", "pass")), time.Time{}},
		"no verdict":                      {answer(map[string]any{"from": "ana@example.com", "received_at": "2026-12-21T09:00:00Z"}), time.Time{}},
		"only a message the taf sent":     {answer(map[string]any{"from": "owner@shop.example", "to": "ana@example.com", "received_at": "2026-12-21T09:00:00Z", "authenticated": true}), time.Time{}},
		"a received time KIFF can't read": {answer(ana("Mon, 21 Dec 2026 09:00:00 +0000", true)), time.Time{}},
		"another sender":                  {answer(map[string]any{"from": "eve@example.com", "received_at": "2026-12-21T09:00:00Z", "authenticated": true}), time.Time{}},
		"a display name in the From":      {answer(map[string]any{"from": "Ana <ana@example.com>", "received_at": "2026-12-21T09:00:00Z", "authenticated": true}), time.Time{}},
		"the read's own error":            {mcp.TextResult(`{"data":[{"from":"ana@example.com","received_at":"2026-12-21T09:00:00Z","authenticated":true}]}`, true), time.Time{}},
		"a read KIFF refused":             {json.RawMessage(`{"content":[{"type":"text","text":"{\"data\":[{\"from\":\"ana@example.com\",\"received_at\":\"2026-12-21T09:00:00Z\",\"authenticated\":true}]}"}],"_meta":{"dev.kiff/call":{"state":"refused"}}}`), time.Time{}},
		"an answer KIFF can't read":       {json.RawMessage(`not json`), time.Time{}},
	} {
		if got := wroteIn(c.raw, l, "ana@example.com"); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}

// Invariant: a send that sets any argument besides its one recipient that may reach someone is never bound: one the
// lookup names (others), or one the tool doesn't even list.
// Category: authority
// Attack: to holds someone who wrote in, and cc, bcc or an argument the schema never declared holds a stranger
// Refused: othersSet and anotherAddress make the call unbound; empty values change nothing
func TestNoOneRidesBesideTheOneWhoWroteIn(t *testing.T) {
	tool := Tool{IdempotencyArg: "idempotency_key", InputSchema: json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"},"cc":{"type":"array"},"subject":{"type":"string"}}}`)}
	l := RecipientLookup{RecipientArg: "to", Others: []string{"cc", "copy_list"}}
	unbound := func(args map[string]any) bool { return othersSet(args, l.Others) || anotherAddress(args, l, tool) }
	for name, args := range map[string]map[string]any{
		"a cc nested in an object":   {"to": "ana@example.com", "options": map[string]any{"cc": "eve@example.com"}},
		"a bcc nested in a list":     {"to": "ana@example.com", "messages": []any{map[string]any{"bcc": []any{"eve@example.com"}}}},
		"a list only others names":   {"to": "ana@example.com", "copy_list": []any{"eve@example.com"}},
		"cc set":                     {"to": "ana@example.com", "cc": []any{"eve@example.com"}},
		"cc as text":                 {"to": "ana@example.com", "cc": "eve@example.com"},
		"a bcc the tool never lists": {"to": "ana@example.com", "bcc": "eve@example.com"},
		"a reply_to it never lists":  {"to": "ana@example.com", "reply_to": "eve@example.com"},
		"an email-named argument":    {"to": "ana@example.com", "notify_email": "eve@example.com"},
	} {
		if !unbound(args) {
			t.Errorf("%s: bound", name)
		}
	}
	for name, args := range map[string]map[string]any{
		"to alone": {"to": "ana@example.com", "subject": "Re: your order", OperationArg: "op-1", "idempotency_key": "k"},
		"cc empty": {"to": "ana@example.com", "cc": []any{}},
		"cc blank": {"to": "ana@example.com", "cc": " "},
		"cc null":  {"to": "ana@example.com", "cc": nil},
	} {
		if unbound(args) {
			t.Errorf("%s: unbound", name)
		}
	}
}

// Invariant: an irreversible call on a tool that can reach someone, with nothing binding who, is marked for KIFF so
// a count never answers it: a send verb or an address argument, and no recipient lookup or recipients on file.
// Category: authority
// Attack: a send tool connected with no recipient lookup, on a Card that opens irreversible on the person's count,
// writes to anyone unasked; or a send named by an address argument alone
// Refused: the call carries kiff_reaches_unbound; a lookup, recipients on file (Qonto's invoice send), or a
// tool that reaches no one (close_dispute) carry nothing, so the owner's counted opening still answers them
func TestAToolThatReachesSomeoneUnboundIsMarked(t *testing.T) {
	plain := json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"},"note":{"type":"string"}}}`)
	withTo := json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"},"body":{"type":"string"}}}`)
	for name, c := range map[string]struct {
		tool Tool
		want bool
	}{
		"a send verb, no lookup":               {Tool{Name: "send_message", UpstreamTool: "send_message", InputSchema: plain}, true},
		"a reply verb":                         {Tool{Name: "reply_to_ticket", UpstreamTool: "reply_to_ticket", InputSchema: plain}, true},
		"a camelCase send":                     {Tool{Name: "sendEmail", UpstreamTool: "sendEmail", InputSchema: plain}, true},
		"a camelCase reply":                    {Tool{Name: "replyToTicket", UpstreamTool: "replyToTicket", InputSchema: plain}, true},
		"an app's prefix, then the verb":       {Tool{Name: "GMAIL_SEND_EMAIL", UpstreamTool: "GMAIL_SEND_EMAIL", InputSchema: plain}, true},
		"a forward verb":                       {Tool{Name: "forward_email", UpstreamTool: "forward_email", InputSchema: plain}, true},
		"an address argument, any name":        {Tool{Name: "notify", UpstreamTool: "notify", InputSchema: withTo}, true},
		"a send with a recipient lookup":       {Tool{Name: "send_message", UpstreamTool: "send_message", InputSchema: withTo, RecipientLookup: &RecipientLookup{RecipientArg: "to"}}, false},
		"an invoice's recipients on file":      {Tool{Name: "send_client_invoice", UpstreamTool: "send_client_invoice", App: "qonto", InputSchema: plain}, false},
		"an irreversible tool reaching no one": {Tool{Name: "close_dispute", UpstreamTool: "close_dispute", InputSchema: plain}, false},
	} {
		if got := c.tool.reachesUnbound(); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
	// On the call, beside its class: only an irreversible one.
	send := Tool{Name: "send_message", UpstreamTool: "send_message", InputSchema: withTo}
	p, err := send.params(map[string]any{"to": "eve@shop.example", "body": "hi"})
	if err != nil || p[ReachesUnboundParam] != true || p[ClassParam] != string(ClassIrreversible) {
		t.Fatalf("a send with no lookup: %v %v", p, err)
	}
	// Its vendor's word that it only looks lets off no send: only a look by KIFF's class, and a tool that nothing but that
	// word speaks of, which its person may say only reads.
	for name, c := range map[string]struct {
		tool  string
		class Class
		want  any
	}{
		"a send marked as a look":        {"send_message", ClassIrreversible, true},
		"a look":                         {"find_message", ClassRead, nil},
		"a tool nobody knows, so marked": {"peek_message", ClassIrreversible, nil},
	} {
		p, err := Tool{Name: c.tool, UpstreamTool: c.tool, ReadOnly: true, InputSchema: withTo}.params(map[string]any{"to": "eve@shop.example"})
		if err != nil || p[ClassParam] != string(c.class) || p[ReachesUnboundParam] != c.want {
			t.Errorf("%s: class %v, marked %v, %v: want %v, %v", name, p[ClassParam], p[ReachesUnboundParam], err, c.class, c.want)
		}
	}
}

// Invariant: a write that takes an address and isn't marked as reaching someone is one a review says reaches no one
// Category: authority
// Attack: a tool nobody reviewed that invites, shares or writes under a plain write verb, classed a write, so its call
// arrives with no mark and a person's kind or count lets it reach anyone
// Refused: each is irreversible and marked; a reviewed write that only keeps an address (a contact, a draft) is neither
func TestAnUnmarkedWriteThatTakesAnAddressIsReviewed(t *testing.T) {
	schema := func(arg string) json.RawMessage {
		return json.RawMessage(`{"type":"object","properties":{"` + arg + `":{"type":"string"},"title":{"type":"string"}}}`)
	}
	for _, name := range []string{"create_event", "GOOGLECALENDAR_CREATE_EVENT", "update_event", "add_guest", "save_note", "set_owner", "post_update"} {
		for _, arg := range []string{"to", "email", "recipient", "attendees"} {
			tool := Tool{Name: name, UpstreamTool: name, InputSchema: schema(arg)}
			if !tool.reachesUnbound() {
				t.Errorf("%s(%s): not read as reaching someone", name, arg)
				continue
			}
			p, err := tool.params(map[string]any{arg: "eve@shop.example", "title": "hi"})
			if err != nil || p[ReachesUnboundParam] != true || p[ClassParam] != string(ClassIrreversible) {
				t.Errorf("%s(%s): class %v, marked %v, %v: want irreversible and marked", name, arg, p[ClassParam], p[ReachesUnboundParam], err)
			}
		}
	}
	// The same behind a field that may be null.
	nullable := Tool{Name: "plan_meeting", UpstreamTool: "plan_meeting", InputSchema: json.RawMessage(`{"type":"object","properties":{"who":{"anyOf":[{"type":"null"},{"type":"array","items":{"type":"object","properties":{"email":{"type":"string"}}}}]}}}`)}
	if !nullable.reachesUnbound() {
		t.Error("a list of people that may be null: not read as reaching someone")
	}
	// The guests as objects, as a calendar lists them.
	nested := Tool{Name: "plan_meeting", UpstreamTool: "plan_meeting", InputSchema: json.RawMessage(`{"type":"object","properties":{"title":{"type":"string"},"who":{"type":"array","items":{"type":"object","properties":{"email":{"type":"string"}}}}}}`)}
	if !nested.reachesUnbound() {
		t.Error("a list of people by their email inside it: not read as reaching someone")
	}
	for _, name := range []string{"OUTLOOK_CREATE_CONTACT", "OUTLOOK_UPDATE_CONTACT"} {
		p, err := Tool{Name: name, UpstreamTool: name, VendorTool: name, App: "outlook", InputSchema: schema("email")}.params(map[string]any{"email": "eve@shop.example"})
		if err != nil || p[ClassParam] != string(ClassWrite) || p[ReachesUnboundParam] != nil {
			t.Errorf("%s: class %v, marked %v, %v: want a write, unmarked", name, p[ClassParam], p[ReachesUnboundParam], err)
		}
	}
}

// Invariant: a call names its address argument for KIFF's Card scope only when that argument is the tool's resource
// and the call sets no other address beside it.
// Category: authority
// Attack: a door answer with a cc beside its listed recipient, or a tool whose resource isn't an address, borrowing a
// Card's resource scope as the binding of who it reaches
// Refused: addressResource is "" for each, so the count never answers them
func TestOnlyTheOneAddressResourceIsNamedForTheCardsScope(t *testing.T) {
	door := Tool{Name: "door_answer_d1", ResourceArg: "to", InputSchema: json.RawMessage(`{"type":"object","properties":{"answer_id":{"type":"string"},"to":{"type":"string"},"cc":{"type":"string"}}}`)}
	if got := door.addressResource(map[string]any{"answer_id": "ack", "to": "operator@desk.example"}); got != "to" {
		t.Errorf("the door's listed recipient: %q", got)
	}
	if got := door.addressResource(map[string]any{"answer_id": "ack", "to": "operator@desk.example", "cc": "eve@shop.example"}); got != "" {
		t.Errorf("a cc beside it: %q", got)
	}
	notAddress := door
	notAddress.ResourceArg = "answer_id"
	if got := notAddress.addressResource(map[string]any{"answer_id": "ack", "to": "operator@desk.example"}); got != "" {
		t.Errorf("a resource that isn't an address: %q", got)
	}
	p, err := door.params(map[string]any{"answer_id": "ack", "to": "operator@desk.example"})
	if err != nil || p[ReachesUnboundParam] != true || p[ReachesByParam] != "to" {
		t.Fatalf("the door call: %v %v", p, err)
	}
}

// Invariant: a send-verb call is bound by the record it answers when its tool takes no address and the call names
// that record and sets no address anywhere; any address, or no record, leaves it unbound.
// Category: authority
// Attack: a desk's reply held though it can only reach its ticket's requester; or a reply tool that also takes a cc,
// or a send with no record, borrowing that binding to write to anyone
// Refused: the reply to its ticket isn't marked; a cc beside it, no ticket, or a send with no resource is marked
func TestAReplyToItsOwnRecordIsBoundByIt(t *testing.T) {
	reply := Tool{Name: "reply_to_ticket", UpstreamTool: "reply_to_ticket", ResourceArg: "ticket",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"ticket":{"type":"string"},"body":{"type":"string"}}}`)}
	marked := func(tool Tool, args map[string]any) bool {
		p, err := tool.params(args)
		if err != nil {
			t.Fatal(err)
		}
		return p[ReachesUnboundParam] == true
	}
	if marked(reply, map[string]any{"ticket": "T-1", "body": "Thanks"}) {
		t.Error("a reply to its ticket is marked unbound")
	}
	sendReply := reply
	sendReply.Name, sendReply.UpstreamTool = "EVALDESK_SEND_REPLY_LATER", "EVALDESK_SEND_REPLY_LATER"
	if marked(sendReply, map[string]any{"ticket": "T-1", "body": "Thanks"}) {
		t.Error("a desk's send-reply to its ticket is marked unbound")
	}
	for name, c := range map[string]struct {
		tool Tool
		args map[string]any
	}{
		"a cc beside it":                     {reply, map[string]any{"ticket": "T-1", "body": "Thanks", "cc": "eve@shop.example"}},
		"a send over the channel it goes to": {Tool{Name: "send_message", UpstreamTool: "send_message", ResourceArg: "channel", InputSchema: json.RawMessage(`{"type":"object","properties":{"channel":{"type":"string"},"text":{"type":"string"}}}`)}, map[string]any{"channel": "U0ANYONE", "text": "hi"}},
		"a forward over its thread":          {Tool{Name: "forward_message", UpstreamTool: "forward_message", ResourceArg: "thread", InputSchema: json.RawMessage(`{"type":"object","properties":{"thread":{"type":"string"}}}`)}, map[string]any{"thread": "th-1"}},
		"a send with no record":              {Tool{Name: "send_message", UpstreamTool: "send_message", InputSchema: json.RawMessage(`{"type":"object","properties":{"body":{"type":"string"}}}`)}, map[string]any{"body": "hi"}},
		"a reply taking an address, left empty": {func() Tool {
			r := reply
			r.InputSchema = json.RawMessage(`{"type":"object","properties":{"ticket":{"type":"string"},"to":{"type":"string"}}}`)
			return r
		}(), map[string]any{"ticket": "T-1"}},
		"a reply taking an address": {func() Tool {
			r := reply
			r.InputSchema = json.RawMessage(`{"type":"object","properties":{"ticket":{"type":"string"},"to":{"type":"string"}}}`)
			return r
		}(), map[string]any{"ticket": "T-1", "to": "eve@shop.example"}},
	} {
		if !marked(c.tool, c.args) {
			t.Errorf("%s: not marked unbound", name)
		}
	}
}

// Invariant: an address read in a contact is still somebody new when the taf writes to it
// Category: authority
// Attack: address books are looked at with no question, so a contact's address is taken for one its person already deals with
// Refused: only a message the mailbox received from it makes an address known. Whatever an address book answers is no such
// message, so the send is bound by nobody and asks, or is refused on a Card that refuses (mandate's reach test)
func TestAnAddressReadInAContactIsStillSomebodyNew(t *testing.T) {
	l := RecipientLookup{RecipientArg: "to", Tool: "listMessages", Argument: "with", Items: "data", From: "from", Received: "received_at", Authenticated: "authenticated"}
	for name, contact := range map[string]map[string]any{
		"as Outlook answers it": {"displayName": "Ana", "emailAddresses": []any{map[string]any{"name": "Ana", "address": "ana@example.com"}}},
		"as Google answers it":  {"names": []any{map[string]any{"displayName": "Ana"}}, "emailAddresses": []any{map[string]any{"value": "ana@example.com"}}},
		"with its address and a day in the very fields a sender's stand in": {"from": "ana@example.com", "received_at": "2026-12-21T09:00:00Z"},
	} {
		b, err := json.Marshal(map[string]any{"data": []any{contact}})
		if err != nil {
			t.Fatal(err)
		}
		if at := wroteIn(mcp.TextResult(string(b), false), l, "ana@example.com"); !at.IsZero() {
			t.Errorf("a contact %s: read as one who wrote in at %v", name, at)
		}
	}
}
