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

// Invariant: KIFF reads who a send reaches only through a read-only tool on the send's own connection, never hands
// that read the send's recipient under its own name, and an argument only the lookup's others names leaves the send
// unbound on the real path.
// Category: authority
// Attack: the lookup names a write or another server's tool as its read, the read takes the send's "to" as a filter
// of its own, or a copy list the address check doesn't know by name carries a stranger
// Refused: each leaves the send unbound (wrote_at empty), and the read KIFF makes never carries "to"
func TestTheRecipientReadIsKIFFsOwnOnTheSameConnection(t *testing.T) {
	inbox, _ := json.Marshal(map[string]any{"data": []map[string]any{
		{"from": "ana@example.com", "to": "owner@shop.example", "received_at": "2026-12-21T09:00:00Z", "authenticated": true}}})
	call := func(send, list gateway.Tool, args map[string]any) (string, []map[string]any) {
		t.Helper()
		r := newRig(t)
		r.gw.Catalog = catalog{send, list}
		r.tool.answer = mcp.TextResult(string(inbox), false)
		c := r.callNamed(t, "sendMessage", args)
		key, _ := c["invocation"].(string)
		r.tool.mu.Lock()
		defer r.tool.mu.Unlock()
		var reads []map[string]any
		for i, tool := range r.tool.tools {
			if tool == "listMessages" {
				reads = append(reads, r.tool.calls[i])
			}
		}
		got, _ := r.api.params[key][gateway.RecipientWroteAtParam].(string)
		return got, reads
	}
	args := func(extra map[string]any) map[string]any {
		a := map[string]any{"mailbox": "support", "to": "ana@example.com", "subject": "Re: your order", "body": "Thanks", gateway.OperationArg: "op-1"}
		for k, v := range extra {
			a[k] = v
		}
		return a
	}
	if got, _ := call(mailSend, mailList, args(nil)); got != "2026-12-21T09:00:00Z" {
		t.Fatalf("the plain case: %q", got)
	}
	write := mailList
	write.ReadOnly = false
	if got, _ := call(mailSend, write, args(nil)); got != "" {
		t.Errorf("a write as the read: %q", got)
	}
	elsewhere := mailList
	elsewhere.UpstreamURL = "http://other.test/mcp"
	if got, _ := call(mailSend, elsewhere, args(nil)); got != "" {
		t.Errorf("a read on another server: %q", got)
	}
	// The read declares "to" too: KIFF never hands it the send's recipient under that name.
	filtering := mailList
	filtering.InputSchema = json.RawMessage(`{"type":"object","properties":{"mailbox":{"type":"string"},"folder":{"type":"string"},"with":{"type":"string"},"to":{"type":"string"}},"required":["mailbox"]}`)
	if _, reads := call(mailSend, filtering, args(nil)); len(reads) != 1 || reads[0]["to"] != nil || reads[0]["with"] != "ana@example.com" {
		t.Errorf("the read KIFF made: %v", reads)
	}
	// A copy list only the lookup's others names.
	copying := mailSend
	copying.InputSchema = json.RawMessage(`{"type":"object","properties":{"mailbox":{"type":"string"},"to":{"type":"string"},"subject":{"type":"string"},"body":{"type":"string"},"copy_list":{"type":"array"}},"required":["mailbox","to","subject","body"]}`)
	l := *mailSend.RecipientLookup
	l.Others = []string{"copy_list"}
	copying.RecipientLookup = &l
	if got, _ := call(copying, mailList, args(map[string]any{"copy_list": []any{"eve@example.com"}})); got != "" {
		t.Errorf("a stranger on the copy list: %q", got)
	}
}

// Invariant: a held send polled with tasks/get is decided again with who it reaches read again, never without it.
// Category: authority
// Attack: a send to a stranger is held; the agent polls tasks/get, and the re-decision carries no recipient check, so
// the Card's opening answers it as bound
// Refused: the poll's decision carries the recipient check, read from the mailbox again
func TestAPolledHeldSendIsDecidedWithItsRecipient(t *testing.T) {
	r := newRig(t)
	r.gw.Catalog = catalog{mailSend, mailList}
	r.api.holdTools = map[string]bool{"sendMessage": true}
	inbox, _ := json.Marshal(map[string]any{"data": []map[string]any{}})
	r.tool.answer = mcp.TextResult(string(inbox), false)
	res, e := r.modern(t, "chat-key", "tools/call", map[string]any{"name": "sendMessage", "task": map[string]any{"ttl": 60000},
		"arguments": map[string]any{"mailbox": "support", "to": "eve@example.com", "subject": "Hello", "body": "Hi", gateway.OperationArg: "op-held"}})
	if e != nil {
		t.Fatalf("tools/call: %v", e)
	}
	task, _ := res["task"].(map[string]any)
	id, _ := task["taskId"].(string)
	if id == "" {
		t.Fatalf("no task: %v", res)
	}
	for key := range r.api.params {
		delete(r.api.params[key], gateway.RecipientCheckedParam)
	}
	r.taskGet(t, "chat-key", id)
	polled := 0
	for _, p := range r.api.params {
		if p[gateway.RecipientCheckedParam] == true {
			polled++
		}
	}
	if polled == 0 {
		t.Fatalf("the poll's decision carried no recipient check: %v", r.api.params)
	}
}
