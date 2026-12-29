package gateway_test

import (
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: KIFF's own read of a charge for a refund's case is its own call, decided as a case read, never a join of the agent's own identical lookup.
// Category: authority
// Attack: none; the agent's lookup of the charge, held for the owner with no operation id, took the case read's dedupe slot, so the case read joined that held call, was decided again under its proposal (expired, then refused for good), and every refund on that charge was refused before it was decided
// Refused: nothing; the case read is decided as a case read and the refund reaches its own decision
func TestACaseReadNeverJoinsTheAgentsHeldLookup(t *testing.T) {
	r := newRefundRig(t)
	r.api.mu.Lock()
	r.api.holdTools = map[string]bool{"get_charge": true}
	r.api.mu.Unlock()
	// The agent's own lookup of the charge, with no operation id: held.
	status, out := r.rpc(t, "agent-key", "tools/call", map[string]any{"name": "get_charge", "arguments": map[string]any{"charge": "ch_1"}})
	if status != http.StatusOK || out["result"] == nil {
		t.Fatalf("tools/call: %d %v", status, out)
	}
	meta, _ := out["result"].(map[string]any)["_meta"].(map[string]any)
	if call, _ := meta[gateway.MetaKey].(map[string]any); call["state"] != "held" {
		t.Fatalf("the agent's own lookup wasn't held: %v", out["result"])
	}
	// Its hold's time passes with no answer: apps/api refuses that
	// proposal for good if it's decided again.
	r.api.mu.Lock()
	r.api.holdsEnded = "mandate_owner_expired"
	r.api.mu.Unlock()
	got := r.call(t, "agent-key", caseCall(20, "ticket-7", "op-1"))
	if strings.Contains(got.text, "couldn't read the charge") || strings.Contains(got.text, "couldn't build this refund's case") {
		t.Fatalf("the refund was refused before it was decided: %+v", got)
	}
	if r.proc.refundWrites() != 1 {
		t.Fatalf("%d refunds sent, want 1", r.proc.refundWrites())
	}
}
