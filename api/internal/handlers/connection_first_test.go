package handlers_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/contract"
	kiffadapter "github.com/kiff/kiff/pkg/kiff/adapter"
)

// Invariant: a call that would wait for a person says so first and makes nothing; the word its connection gave then allows nothing
// Category: authority
// Attack: the first decision holds the call or tells its owner; a Card made stricter before the second is passed over; the word is
// sent on a call that goes ahead, on one that waits already, or with a code nobody knows
// Refused: each: nothing is held by the first, the second goes by the Card of that moment, and a call whose connection took none is
// never sent and never put to anybody
func TestACallThatWouldWaitSaysSoBeforeItDoes(t *testing.T) {
	r := newSentTrialRig(t)
	id := gatewayKey("refund-agent", "")
	decide := func(call string, amount int, more map[string]any) decided {
		t.Helper()
		resolved, err := r.rt.For(t.Context(), r.tnt)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = resolved.IngestRaw(t.Context(), kiffadapter.RawInput{ID: "evt-" + call, Adapter: "cloud", Type: "TOOL_CALL_REQUESTED",
			Source: "kiff-gateway", ReceivedAt: time.Now().UTC(), EntityID: call, EntityType: "ToolCall", ActorID: id.AgentID, Payload: map[string]any{}})
		body := map[string]any{"id": call, "entity_id": call, "entity_type": "ToolCall", "action_name": "refund_payment",
			"actor_id": id.AgentID, "parameters": map[string]any{"amount": amount}}
		for k, v := range more {
			body[k] = v
		}
		rec := drivePost(t, r.serve(id), "/v1/proposals/decide", body)
		var d decided
		if err := json.Unmarshal(rec.Body.Bytes(), &d); err != nil {
			t.Fatalf("%s: %s", call, rec.Body)
		}
		return d
	}
	held := func() int {
		t.Helper()
		all, err := r.store.Exceptions(t.Context(), r.tnt, "")
		if err != nil {
			t.Fatal(err)
		}
		return len(all)
	}
	first := map[string]any{"connection_first": true}

	// Its Card lets go of 50.00 a call.
	if d := decide("call-fits", 100, first); d.Outcome != "allowed" {
		t.Fatalf("one that goes ahead: %+v", d)
	}
	for range 2 { // asked twice, it still makes nothing
		if d := decide("call-asks", 6000, first); d.Outcome != contract.OutcomeConnectionFirst || len(d.Reasons) != 0 || held() != 0 {
			t.Fatalf("one that would wait: %+v, %d held", d, held())
		}
	}
	if d := decide("call-asks", 6000, nil); d.Outcome != "owner_required" || held() != 1 {
		t.Fatalf("decided for real: %+v, %d held", d, held())
	}
	if d := decide("call-asks", 6000, first); d.Outcome != "owner_required" || held() != 1 {
		t.Errorf("one that waits already: %+v, %d held", d, held())
	}

	// Its connection said that it takes none: not sent, whatever its Card says, and nobody is asked.
	for code, reason := range map[string]string{contract.CodeSignedOut: "connection_signed_out", "something_new": "connection_refused"} {
		for call, amount := range map[string]int{"call-out-asks-" + code: 6000, "call-out-fits-" + code: 100} {
			d := decide(call, amount, map[string]any{"connection_refused": code})
			if d.Outcome != "blocked" || !slices.Equal(d.Reasons, []string{reason}) || held() != 1 {
				t.Errorf("%s: %+v, %d held", call, d, held())
			}
			if d := decide(call, amount, nil); d.Outcome == "allowed" || held() != 1 {
				t.Errorf("%s, asked again under its own id: %+v, %d held", call, d, held())
			}
		}
	}

	// Its Card is made stricter in between: past it, a call is refused now.
	if d := decide("call-between", 7000, first); d.Outcome != contract.OutcomeConnectionFirst {
		t.Fatalf("before the change: %+v", d)
	}
	if err := r.store.Issue(t.Context(), mandate.Mandate{ID: "card-stricter", TenantID: r.tnt, Subject: "refund-agent", Domain: "gateway", OnExceed: mandate.OnExceedRefuse,
		Grants:    []mandate.Grant{{Action: "refund_payment", PerAction: []mandate.PerActionLimit{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}, Max: 5000}}}},
		ValidFrom: time.Now().Add(-time.Hour)}, "owner"); err != nil {
		t.Fatal(err)
	}
	if d := decide("call-between", 7000, nil); d.Outcome != "blocked" || held() != 1 {
		t.Errorf("by the Card of that moment: %+v, %d held", d, held())
	}
}
