package gateway_test

import (
	"github.com/kiff/cloud/gateway/internal/invocation"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: a refund is decided on its own Card even where the Card asks the owner before each lookup.
// Category: authority
// Attack: none; the desk's own Cards (the lookups ask each call, the refund has its own limits) refused every refund before deciding it
// Refused: nothing; KIFF's own read of the charge for the refund's case isn't held for the owner, so the refund reaches its own decision
func TestARefundIsDecidedWhenTheLookupsAskEachCall(t *testing.T) {
	r := newRefundRig(t)
	r.api.mu.Lock()
	r.api.holdTools = map[string]bool{"get_account": true, "get_charge": true, "list_refunds": true}
	r.api.mu.Unlock()
	got := r.call(t, "agent-key", caseCall(20, "ticket-7", "op-1"))
	if strings.Contains(got.text, "couldn't read the charge") || strings.Contains(got.text, "couldn't build this refund's case") {
		t.Fatalf("the refund was refused before it was decided: %+v", got)
	}
	if r.proc.refundWrites() != 1 {
		t.Fatalf("%d refunds sent, want 1 (the refund's own Card allows 20)", r.proc.refundWrites())
	}
	// Only KIFF's own reads carried the mark: the refund itself didn't.
	r.api.mu.Lock()
	defer r.api.mu.Unlock()
	marked := 0
	for _, p := range r.api.params {
		if p[gateway.CaseReadParam] == true {
			marked++
			if _, ok := p["amount_eur"]; ok {
				t.Fatalf("the refund itself was marked a case read: %v", p)
			}
		}
	}
	if marked == 0 {
		t.Fatal("no case read carried the mark")
	}
}

// Invariant: the agent's own call of a lookup is never marked as KIFF's case read, so a Card that asks each call still holds it.
// Category: authority
// Attack: the agent calls the same charge read the refund's case uses, hoping it passes as KIFF's own read
// Refused: its call carries no case-read mark and is held for the owner
func TestTheAgentsOwnLookupIsNeverACaseRead(t *testing.T) {
	r := newRefundRig(t)
	r.api.mu.Lock()
	r.api.holdTools = map[string]bool{"get_charge": true}
	r.api.mu.Unlock()
	status, out := r.rpc(t, "agent-key", "tools/call", map[string]any{"name": "get_charge",
		"arguments": map[string]any{"charge": "ch_1", gateway.OperationArg: "op-read"}})
	if status != http.StatusOK || out["result"] == nil {
		t.Fatalf("tools/call: %d %v", status, out)
	}
	meta, _ := out["result"].(map[string]any)["_meta"].(map[string]any)
	call, _ := meta[gateway.MetaKey].(map[string]any)
	if call["state"] != "held" {
		t.Fatalf("the agent's own lookup wasn't held: %v", out["result"])
	}
	r.api.mu.Lock()
	defer r.api.mu.Unlock()
	for _, p := range r.api.params {
		if p[gateway.CaseReadParam] != nil {
			t.Fatalf("the agent's own lookup carried the case-read mark: %v", p)
		}
	}
}

// Invariant: a refund refused on what its charge read found tells the agent none of it when that read went unasked.
// Category: privacy
// Attack: with the lookups asking each call, the agent tries refunds of stepped amounts on any charge id to learn what is left, its currency, or a dispute, without the owner ever being asked
// Refused: the refusal names no amount, currency or dispute; with the lookups not asking, the agent is told what is left as before
func TestAnUnaskedCaseReadTellsTheAgentNoChargeFacts(t *testing.T) {
	r := newRefundRig(t)
	r.proc.dashboard("ch_1", 9500)
	r.api.mu.Lock()
	r.api.holdTools = map[string]bool{"get_account": true, "get_charge": true, "list_refunds": true}
	r.api.mu.Unlock()
	got := r.call(t, "agent-key", caseCall(600, "ticket-7", "op-1"))
	if !got.isError || r.proc.refundWrites() != 0 {
		t.Fatalf("over the remainder: %+v, writes %d", got, r.proc.refundWrites())
	}
	for _, leak := range []string{"500", "left", "eur", "dispute", "minor units"} {
		if strings.Contains(strings.ToLower(got.text), leak) {
			t.Fatalf("the refusal told the agent %q: %s", leak, got.text)
		}
	}
	// The lookups don't ask: the agent may read the charge itself, so it is told what is left.
	open := newRefundRig(t)
	open.proc.dashboard("ch_1", 9500)
	if got := open.call(t, "agent-key", caseCall(600, "ticket-7", "op-1")); !strings.Contains(got.text, "has 500 left") {
		t.Fatalf("with the lookups not asking: %+v", got)
	}
}

// Invariant: the account's watch reads its charges as a case read does, so a Card that asks before each lookup doesn't leave a lost refund unsettled.
// Category: authority
// Attack: none; with the lookups asking each call, the watch's reads were held, and a refund whose answer was lost stayed unknown
// Refused: nothing; the watch reads the charge, finds the lost refund by its marker, and nothing is sent again
func TestTheWatchReadsWhenTheLookupsAskEachCall(t *testing.T) {
	r := newRefundRig(t)
	r.api.mu.Lock()
	r.api.holdTools = map[string]bool{"get_account": true, "get_charge": true, "list_refunds": true}
	r.api.mu.Unlock()
	r.proc.lose = true
	if got := r.call(t, "agent-key", caseCall(200, "ticket-7", "op-1")); !strings.Contains(got.text, "response was lost") {
		t.Fatalf("lost: %+v", got)
	}
	if r.state(t, "op-1") != string(invocation.StateForwarded) {
		t.Fatalf("the lost call is %s: the watch's read didn't find it", r.state(t, "op-1"))
	}
	if r.proc.refundWrites() != 1 {
		t.Fatalf("%d refund writes", r.proc.refundWrites())
	}
}
