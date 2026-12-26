package contract

import (
	"encoding/json"
	"strings"
	"testing"
)

// Invariant: a recipient lookup is taken only for a send, from another read on the same connection, with every name
// and path one KIFF can read; never in verify mode, where KIFF can't make the read.
// Category: authority
// Attack: a lookup on a read, on the send itself, with a path KIFF can't follow, or on a verify tool, so the check
// that binds who a send reaches is never made and the opening still answers the send
// Refused: CheckSettled refuses each with its own reason
func TestARecipientLookupIsTakenOnlyAsKIFFCanReadIt(t *testing.T) {
	good := func() RecipientLookup {
		return RecipientLookup{RecipientArg: "to", Tool: "listMessages", Argument: "with", Fixed: map[string]string{"folder": "inbox"},
			Items: "messages", From: "from", Received: "received_at", Authenticated: "authenticated"}
	}
	reg := func(l RecipientLookup) *Registration {
		return &Registration{Name: "sendMessage", RecipientLookup: &l}
	}
	if _, msg := CheckSettled(reg(good()), ModeSealed); msg != "" {
		t.Fatalf("the mail's lookup: %s", msg)
	}
	for name, c := range map[string]struct {
		edit func(*RecipientLookup, *Registration)
		mode string
		want string
	}{
		"on a read":                    {func(_ *RecipientLookup, r *Registration) { r.ReadOnly = true }, ModeSealed, "a read reaches no one"},
		"the send itself":              {func(l *RecipientLookup, _ *Registration) { l.Tool = "sendMessage" }, ModeSealed, "another of the account's tools"},
		"no recipient argument":        {func(l *RecipientLookup, _ *Registration) { l.RecipientArg = "" }, ModeSealed, "recipient_argument"},
		"no read argument":             {func(l *RecipientLookup, _ *Registration) { l.Argument = "" }, ModeSealed, "takes the address"},
		"a fixed value on the address": {func(l *RecipientLookup, _ *Registration) { l.Fixed = map[string]string{"with": "a@x.example"} }, ModeSealed, "fixed"},
		"no received path":             {func(l *RecipientLookup, _ *Registration) { l.Received = "" }, ModeSealed, "received"},
		"no verdict path":              {func(l *RecipientLookup, _ *Registration) { l.Authenticated = "" }, ModeSealed, "authenticated"},
		"in verify mode":               {func(*RecipientLookup, *Registration) {}, ModeVerify, "verify mode"},
	} {
		l := good()
		r := reg(l)
		c.edit(r.RecipientLookup, r)
		if _, msg := CheckSettled(r, c.mode); !strings.Contains(msg, c.want) {
			t.Errorf("%s: %q, want it to say %q", name, msg, c.want)
		}
	}
}

// Invariant: a recipient lookup is taken only when every argument of the send that may reach someone is its one
// recipient or one of its others, by the send's own schema.
// Category: authority
// Attack: a send that also takes cc, bcc or a list of emails connects with a lookup on to alone, so someone who wrote
// in goes under to and anyone else beside them
// Refused: CheckRecipientArgs names the argument that's missing from others
func TestARecipientLookupNamesEveryArgumentThatReachesSomeone(t *testing.T) {
	schema := json.RawMessage(`{"type":"object","properties":{"mailbox":{"type":"string"},"to":{"type":"string"},"subject":{"type":"string"},"body":{"type":"string"},
		"cc":{"type":"array","items":{"type":"string"}},"reply_to":{"type":"string"},"notify":{"type":"string","format":"email"},"extraRecipients":{"type":"array"}}}`)
	l := RecipientLookup{RecipientArg: "to", Others: []string{"cc", "reply_to", "notify", "extraRecipients"}}
	if msg := CheckRecipientArgs(schema, l); msg != "" {
		t.Fatalf("every address named: %s", msg)
	}
	for _, missing := range []string{"cc", "reply_to", "notify", "extraRecipients"} {
		m := l
		m.Others = nil
		for _, o := range l.Others {
			if o != missing {
				m.Others = append(m.Others, o)
			}
		}
		if msg := CheckRecipientArgs(schema, m); !strings.Contains(msg, "must name "+missing) {
			t.Errorf("%s left out: %q", missing, msg)
		}
	}
	if msg := CheckRecipientArgs(schema, RecipientLookup{RecipientArg: "cc", Others: []string{"to", "reply_to", "notify", "extraRecipients"}}); !strings.Contains(msg, "string arguments") {
		t.Errorf("a list as the one recipient: %q", msg)
	}
	if msg := CheckRecipientArgs(schema, RecipientLookup{RecipientArg: "recipient"}); !strings.Contains(msg, "string arguments") {
		t.Errorf("a recipient the send doesn't take: %q", msg)
	}
	if (RecipientLookup{RecipientArg: "to", Tool: "list", Argument: "with", Items: "a", From: "b", Received: "c", Authenticated: "d", Others: []string{"to"}}).Valid(LookupTool{Name: "send"}) == "" {
		t.Error("the recipient named again among the others")
	}
}

// Invariant: the whole registration check (Check) refuses a recipient lookup on a send with an address argument it
// doesn't name, as every caller runs it.
// Category: authority
// Attack: a connect that runs Check, not the connect handler's own steps, takes a lookup on to while bcc is free
// Refused: Check answers 400 naming bcc; named in others, it passes
func TestCheckRefusesALookupThatLeavesAnAddressUnnamed(t *testing.T) {
	tool := Tool{Name: "sendMessage", InputSchema: json.RawMessage(`{"type":"object","properties":{"to":{"type":"string"},"bcc":{"type":"string"},"body":{"type":"string"},"op":{"type":"string"}}}`)}
	reg := func(others ...string) Registration {
		return Registration{Name: "send_mail", URL: "https://mail.example.com/mcp", Tool: "sendMessage", IdempotencyArg: "op",
			RecipientLookup: &RecipientLookup{RecipientArg: "to", Others: others, Tool: "listMessages", Argument: "with",
				Items: "data", From: "from", Received: "received_at", Authenticated: "authenticated"}}
	}
	if status, msg := Check(reg(), tool, nil); status != 400 || !strings.Contains(msg, "must name bcc") {
		t.Errorf("bcc left unnamed: %d %q", status, msg)
	}
	if status, msg := Check(reg("bcc"), tool, nil); status != 0 {
		t.Errorf("bcc named: %d %q", status, msg)
	}
}
