package gateway_test

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

var (
	mailSend = gateway.Tool{Name: "sendMessage", Description: "Send a message now, to its recipient",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"mailbox":{"type":"string"},"to":{"type":"string"},"subject":{"type":"string"},"body":{"type":"string"}},"required":["mailbox","to","subject","body"]}`),
		UpstreamURL: "http://tool.test/mcp", UpstreamTool: "sendMessage", IdempotencyArg: "idempotency_key",
		RecipientLookup: &gateway.RecipientLookup{RecipientArg: "to", Tool: "listMessages", Argument: "with", Fixed: map[string]string{"folder": "inbox"},
			Items: "data", From: "from", Received: "received_at", Authenticated: "authenticated"}}
	mailList = gateway.Tool{Name: "listMessages", Description: "List a mailbox's messages", ReadOnly: true,
		InputSchema: json.RawMessage(`{"type":"object","properties":{"mailbox":{"type":"string"},"folder":{"type":"string"},"with":{"type":"string"}},"required":["mailbox"]}`),
		UpstreamURL: "http://tool.test/mcp", UpstreamTool: "listMessages"}
)

// Invariant: a send whose tool names a recipient lookup tells KIFF, read at the call by KIFF itself, when its one
// recipient last wrote in, and nothing the agent sends stands in for it.
// Category: authority
// Attack: the taf sends to a stranger, to a list, or to someone it only wrote to, or sets the recipient read's
// parameters itself, so the person's "send them yourself" opens a send to anyone
// Refused: KIFF reads the mailbox's inbox for the one address, and only an authenticated message from it sets the time;
// the agent's own kiff_ values never reach the decision
func TestASendTellsKIFFWhenItsRecipientWroteIn(t *testing.T) {
	r := newRig(t)
	r.gw.Catalog = catalog{mailSend, mailList}
	inbox, _ := json.Marshal(map[string]any{"data": []map[string]any{
		{"from": "ana@example.com", "to": "owner@shop.example", "received_at": "2026-12-21T09:00:00Z", "authenticated": true},
		{"from": "eve@example.com", "to": "owner@shop.example", "received_at": "2026-12-21T09:05:00Z", "authenticated": false},
		{"from": "owner@shop.example", "to": "ben@example.com", "received_at": "2026-12-21T09:10:00Z", "authenticated": true},
	}})
	r.tool.answer = mcp.TextResult(string(inbox), false)
	send := func(to, op string) map[string]any {
		return map[string]any{"mailbox": "support", "to": to, "subject": "Re: your order", "body": "Thanks", gateway.OperationArg: op}
	}
	for to, want := range map[string]string{
		"ana@example.com":                  "2026-12-21T09:00:00Z",
		"eve@example.com":                  "",
		"ben@example.com":                  "",
		"Ana <ana@example.com>":            "",
		"ana@example.com, eve@example.com": "",
	} {
		call := r.callNamed(t, "sendMessage", send(to, "op-"+to))
		key, _ := call["invocation"].(string)
		p := r.api.params[key]
		if p[gateway.RecipientCheckedParam] != true || p[gateway.RecipientWroteAtParam] != want {
			t.Errorf("to %q: KIFF decided on checked=%v wrote_at=%v, want %q", to, p[gateway.RecipientCheckedParam], p[gateway.RecipientWroteAtParam], want)
		}
	}
	// Someone who wrote in under to, and a stranger beside them: never bound.
	beside := send("ana@example.com", "op-beside")
	beside["bcc"] = "eve@example.com"
	_, bout := r.rpc(t, "agent-key", "tools/call", map[string]any{"name": "sendMessage", "arguments": beside})
	bres, _ := bout["result"].(map[string]any)
	bmeta, _ := bres["_meta"].(map[string]any)
	if c, _ := bmeta[gateway.MetaKey].(map[string]any); c != nil {
		if key, _ := c["invocation"].(string); key != "" && r.api.params[key][gateway.RecipientWroteAtParam] != "" {
			t.Errorf("to bound with a bcc beside it: KIFF decided on %v", r.api.params[key])
		}
	}
	// The read is KIFF's: the inbox, for the one address, in the send's own mailbox.
	r.tool.mu.Lock()
	var reads []map[string]any
	for i, tool := range r.tool.tools {
		if tool == "listMessages" {
			reads = append(reads, r.tool.calls[i])
		}
	}
	r.tool.mu.Unlock()
	if len(reads) != 3 {
		t.Fatalf("%d recipient reads, want 3 (none for a list, a display name or a stranger beside)", len(reads))
	}
	for _, a := range reads {
		if a["folder"] != "inbox" || a["mailbox"] != "support" || a["to"] != nil {
			t.Errorf("the read KIFF made: %v", a)
		}
	}
	// The agent's own kiff_ values never reach KIFF's decision.
	forged := send("eve@example.com", "op-forged")
	forged[gateway.RecipientWroteAtParam] = "2026-12-21T09:05:00Z"
	_, out := r.rpc(t, "agent-key", "tools/call", map[string]any{"name": "sendMessage", "arguments": forged})
	res, _ := out["result"].(map[string]any)
	meta, _ := res["_meta"].(map[string]any)
	call, _ := meta[gateway.MetaKey].(map[string]any)
	if key, _ := call["invocation"].(string); key != "" && r.api.params[key][gateway.RecipientWroteAtParam] != "" {
		t.Errorf("the agent's wrote_at reached KIFF: %v", r.api.params[key])
	}
}
