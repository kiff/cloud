package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	kiffadapter "github.com/kiff/kiff/pkg/kiff/adapter"
)

// Invariant: through KIFF's decide and its trial route, as the gateway sends them, a write its run asked KIFF to hold (kiff_owner_ask run_record) whose tool also asks each call (kiff_owner_ask_tool) is refused on a Card set to stop and holds nothing, as it would be without the hold; the same write with the hold alone comes home; on a Card that comes home, both are held.
// Category: authority
// Attack: a runtime sets KIFF-Hold on a write whose tool asks its owner each call, so that on a Card its owner set to stop the call is held for a yes instead of refused
// Refused: decide answers a refusal and holds no exception; the trial answers refused
func TestProposals_ARunsHoldBesideTheToolsAskIsRefusedOnAStopCard(t *testing.T) {
	t.Parallel()
	r := newTrialRig(t)
	amount := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount"}
	for agent, onExceed := range map[string]string{"stop-agent": mandate.OnExceedRefuse, "home-agent": mandate.OnExceedOwner} {
		if err := r.store.Issue(context.Background(), mandate.Mandate{
			ID: "card-" + agent, TenantID: r.tnt, Subject: agent, Domain: "gateway", OnExceed: onExceed,
			Grants:     []mandate.Grant{{Action: "refund_payment", PerAction: []mandate.PerActionLimit{{Quantity: amount, Max: 5000}}}},
			Aggregates: []mandate.Aggregate{{Quantity: amount, Limit: 10000, Window: mandate.WindowCalendarDay}},
			ValidFrom:  time.Now().Add(-time.Hour),
		}, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	params := func(toolAsk string) map[string]any {
		p := map[string]any{"amount": 1000, handlers.GatewayOwnerAskParam: words.OwnerAskRunRecord}
		if toolAsk != "" {
			p[handlers.GatewayOwnerAskToolParam] = toolAsk
		}
		return p
	}
	decide := func(agent, id string, p map[string]any) string {
		t.Helper()
		resolved, err := r.rt.For(context.Background(), r.tnt)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = resolved.IngestRaw(context.Background(), kiffadapter.RawInput{ID: "evt-" + id, Adapter: "cloud", Type: "TOOL_CALL_REQUESTED",
			Source: "kiff-gateway", ReceivedAt: time.Now().UTC(), EntityID: id, EntityType: "ToolCall", ActorID: agent, Payload: map[string]any{}})
		rec := drivePost(t, r.serve(gatewayKey(agent, "")), "/v1/proposals/decide", map[string]any{
			"id": id, "entity_id": id, "entity_type": "ToolCall", "action_name": "refund_payment", "actor_id": agent, "parameters": p,
		})
		if rec.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", id, rec.Code, rec.Body)
		}
		var got struct {
			Outcome string `json:"outcome"`
		}
		_ = json.Unmarshal(rec.Body.Bytes(), &got)
		return got.Outcome
	}
	held := func(id string) bool {
		t.Helper()
		_, found, err := r.store.GetException(context.Background(), r.tnt, id)
		if err != nil {
			t.Fatal(err)
		}
		return found
	}
	try := func(agent string, p map[string]any) string {
		t.Helper()
		code, a := r.try(t, gatewayKey(agent, ""), map[string]any{"action_name": "refund_payment", "parameters": p, "draft": "live", "run": "run-1"})
		if code != http.StatusOK {
			t.Fatalf("the trial: %d %+v", code, a)
		}
		return a.Decision
	}

	// On the Card set to stop: the tool's own ask beside the hold refuses.
	if got := decide("stop-agent", "tc-stop-ask", params(words.OwnerAskEachCall)); got == "allowed" || got == string(mandate.OutcomeOwnerRequired) || held("tc-stop-ask") {
		t.Fatalf("the hold beside the tool's ask on a stop Card: %s, held %v", got, held("tc-stop-ask"))
	}
	if got := try("stop-agent", params(words.OwnerAskEachCall)); got != "refused" {
		t.Fatalf("the trial of the hold beside the tool's ask on a stop Card: %s", got)
	}
	// The hold alone comes home there.
	if got := decide("stop-agent", "tc-stop-hold", params("")); got != string(mandate.OutcomeOwnerRequired) || !held("tc-stop-hold") {
		t.Fatalf("the hold alone on a stop Card: %s, held %v", got, held("tc-stop-hold"))
	}
	if got := try("stop-agent", params("")); got != "held" {
		t.Fatalf("the trial of the hold alone on a stop Card: %s", got)
	}
	// On a Card that comes home, both are held.
	for id, toolAsk := range map[string]string{"tc-home-ask": words.OwnerAskEachCall, "tc-home-hold": ""} {
		if got := decide("home-agent", id, params(toolAsk)); got != string(mandate.OutcomeOwnerRequired) || !held(id) {
			t.Fatalf("%s on a Card that comes home: %s, held %v", id, got, held(id))
		}
		if got := try("home-agent", params(toolAsk)); got != "held" {
			t.Fatalf("the trial of %s on a Card that comes home: %s", id, got)
		}
	}
}
