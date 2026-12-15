package gateway_test

import (
	"strings"
	"testing"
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
}
