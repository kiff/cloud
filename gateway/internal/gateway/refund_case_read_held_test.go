package gateway_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/thune"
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

// asking is the refund rig with the lookups on a Card that asks before each call.
func asking(t *testing.T) *refundRig {
	t.Helper()
	r := newRefundRig(t)
	r.api.mu.Lock()
	r.api.holdTools = map[string]bool{"get_account": true, "get_charge": true, "list_refunds": true}
	r.api.mu.Unlock()
	return r
}

// stored are the reasons KIFF's record keeps for op's refund call: the owner's
// and support's only account of why it was refused.
func (r *refundRig) stored(t *testing.T, op string) []string {
	t.Helper()
	var reasons []string
	if err := r.pool.QueryRow(context.Background(), `SELECT reasons FROM gateway.invocations WHERE operation_id=$1 AND tool='issue_refund'`, op).Scan(&reasons); err != nil {
		t.Fatalf("no call %s: %v", op, err)
	}
	return reasons
}

// unasked fails when the refusal isn't the unasked one, or its words or
// its codes name a charge fact: the agent reads both.
func unasked(t *testing.T, what string, got result) {
	t.Helper()
	if !got.isError || !strings.Contains(got.text, "KIFF's check of the charge refused this refund") {
		t.Fatalf("%s: not the unasked refusal: %+v", what, got)
	}
	if reasons, _ := got.call["reasons"].([]any); len(reasons) != 1 || reasons[0] != gateway.ReasonCaseRefused {
		t.Fatalf("%s: the refusal's codes told the agent %v", what, got.call["reasons"])
	}
	if got.call["retry"] != "none" {
		t.Fatalf("%s: the retry hint %v", what, got.call["retry"])
	}
	for _, leak := range []string{"500", "left", "eur", "dispute", "changed", "another refund", "minor units", "nothing"} {
		if strings.Contains(strings.ToLower(got.text), leak) {
			t.Fatalf("%s: the refusal told the agent %q: %s", what, leak, got.text)
		}
	}
}

// Invariant: each case refusal that tells what the charge read found (over what's left, nothing left, a dispute, another currency, the charge changed while held) tells the agent none of it, in words or in codes, when that read went unasked; one that says nothing of the charge keeps its words.
// Category: privacy
// Attack: with the lookups asking each call, the agent learns a charge's remainder, a dispute, or another refund on it from KIFF's refusal of one probe each, without the owner ever being asked
// Refused: each refusal is the unasked words, with no charge fact; a request another call is handling is still told so
func TestEachChargeFactRefusalIsHiddenAfterAnUnaskedRead(t *testing.T) {
	nothing := asking(t)
	nothing.proc.dashboard("ch_1", 10000)
	unasked(t, "nothing left", nothing.call(t, "agent-key", caseCall(100, "ticket-7", "op-1")))

	dispute := asking(t)
	dispute.proc.disputed["ch_1"] = true
	unasked(t, "a dispute", dispute.call(t, "agent-key", caseCall(100, "ticket-7", "op-1")))

	over := asking(t)
	over.proc.dashboard("ch_1", 9500)
	unasked(t, "over what's left", over.call(t, "agent-key", caseCall(600, "ticket-7", "op-1")))
	// The agent's codes are hidden; KIFF's record keeps thune's after the neutral one.
	if got := over.stored(t, "op-1"); !slices.Equal(got, []string{gateway.ReasonCaseRefused, thune.ReasonOverRemainder}) {
		t.Fatalf("over what's left: the record keeps %v", got)
	}

	currency := asking(t)
	usd := governedRefund
	usd.AmountUnit = "USD"
	currency.gw.Catalog = catalog{usd, readTool("get_account"), readTool("get_charge"), readTool("list_refunds")}
	unasked(t, "another currency", currency.call(t, "agent-key", caseCall(100, "ticket-7", "op-1")))

	// A request another call is handling says nothing of the charge: its words stay.
	claimed := asking(t)
	if got := claimed.call(t, "agent-key", caseCall(200, "ticket-7", "op-1")); got.isError {
		t.Fatalf("first: %+v", got)
	}
	if got := claimed.call(t, "agent-key-2", caseCall(200, "ticket-7", "op-2")); !got.isError || !strings.Contains(got.text, "already handling this request") {
		t.Fatalf("a request another call is handling lost its words: %+v", got)
	}
}

// Invariant: an approved refund voided because its charge changed while it waited tells the agent nothing of the change when the retry's read went unasked.
// Category: privacy
// Attack: with the lookups asking each call, a held refund's approved retry reads the charge unasked and tells the agent another refund or a dispute appeared on it
// Refused: the void is the unasked words, with no charge fact, and nothing is sent
func TestAnApprovedRetryVoidedAfterAnUnaskedReadTellsNoChargeFacts(t *testing.T) {
	r := asking(t)
	r.proc.charges["ch_1"] = 500000
	if got := r.call(t, "agent-key", caseCall(5000, "ticket-7", "op-1")); r.state(t, "op-1") != string(invocation.StateHeld) {
		t.Fatalf("not held: %+v", got)
	}
	*r.now = r.now.Add(3 * time.Hour)
	r.proc.dashboard("ch_1", 1000)
	r.api.approveAll()
	unasked(t, "the approved retry, voided", r.call(t, "agent-key", caseCall(5000, "ticket-7", "op-1")))
	if got := r.stored(t, "op-1"); !slices.Equal(got, []string{gateway.ReasonCaseRefused, thune.ReasonFactsChanged}) {
		t.Fatalf("the approved retry, voided: the record keeps %v", got)
	}
	if r.proc.refundWrites() != 0 {
		t.Fatal("a voided approval was sent")
	}
	if a := r.adjustment(t, "op-1"); a.Execution != thune.ExecVoid {
		t.Fatalf("thune: %+v", a)
	}
}
