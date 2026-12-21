package contract

import (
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
