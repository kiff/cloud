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
	for _, v := range []any{"ana@example.com", "ana.b+tag@sub.example.com"} {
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
		"the domain in another case":      {answer(map[string]any{"from": "ana@EXAMPLE.com", "received_at": "2026-12-21T09:00:00Z", "authenticated": true}), at("2026-12-21T09:00:00Z")},
		"not vouched for":                 {answer(ana("2026-12-21T09:00:00Z", false)), time.Time{}},
		"a verdict that isn't true":       {answer(ana("2026-12-21T09:00:00Z", "pass")), time.Time{}},
		"no verdict":                      {answer(map[string]any{"from": "ana@example.com", "received_at": "2026-12-21T09:00:00Z"}), time.Time{}},
		"only a message the taf sent":     {answer(map[string]any{"from": "owner@shop.example", "to": "ana@example.com", "received_at": "2026-12-21T09:00:00Z", "authenticated": true}), time.Time{}},
		"a received time KIFF can't read": {answer(ana("Mon, 21 Dec 2026 09:00:00 +0000", true)), time.Time{}},
		"another sender":                  {answer(map[string]any{"from": "eve@example.com", "received_at": "2026-12-21T09:00:00Z", "authenticated": true}), time.Time{}},
		"a display name in the From":      {answer(map[string]any{"from": "Ana <ana@example.com>", "received_at": "2026-12-21T09:00:00Z", "authenticated": true}), time.Time{}},
		"the read's own error":            {mcp.TextResult(`{"data":[{"from":"ana@example.com","received_at":"2026-12-21T09:00:00Z","authenticated":true}]}`, true), time.Time{}},
		"an answer KIFF can't read":       {json.RawMessage(`not json`), time.Time{}},
	} {
		if got := wroteIn(c.raw, l, "ana@example.com"); !got.Equal(c.want) {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
