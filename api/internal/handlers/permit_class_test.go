package handlers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"strings"
	"testing"
	"time"

	kiffadapter "github.com/kiff/kiff/pkg/kiff/adapter"

	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/contract"
)

// relayTargets has the gateway's refund_payment on a relay.
type relayTargets struct{ permit.Targets }

func (relayTargets) Get(_ context.Context, _, dom, action string) (permit.Target, bool, error) {
	return permit.Target{Domain: dom, Audience: "https://relay.example", Tool: "refund", AmountArg: "amount"}, dom == "gateway" && action == "refund_payment", nil
}

// Invariant: the permit says what KIFF decided the call is, on the gateway's word alone
// Category: authority
// Attack: a taf's own call says it's a look, or a change, to have the relay treat its answer so; a call with no class is said to
// have one
// Refused: only a call the gateway signed carries a class, as it was decided; without one the claim is absent
func TestThePermitSaysWhatTheCallIs(t *testing.T) {
	is := testIssuer(t)
	is.Targets = relayTargets{}
	r := newSentTrialRig(t, handlers.WithProposalsPermits(is), handlers.WithProposalsLocker(&memLocker{}))
	agent := gatewayKey("refund-agent", "")
	detail := func(op string, class any) map[string]any {
		t.Helper()
		resolved, err := r.rt.For(t.Context(), r.tnt)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = resolved.IngestRaw(t.Context(), kiffadapter.RawInput{ID: "evt-" + op, Adapter: "cloud", Type: "TOOL_CALL_REQUESTED",
			Source: "kiff-gateway", ReceivedAt: time.Now().UTC(), EntityID: op, EntityType: "ToolCall", ActorID: agent.AgentID, Payload: map[string]any{}})
		params := map[string]any{"amount": 500}
		if class != nil {
			params[handlers.GatewayClassParam] = class
		}
		rec := drivePost(t, r.serve(agent), "/v1/proposals/decide", map[string]any{"id": op, "entity_id": op, "entity_type": "ToolCall",
			"action_name": "refund_payment", "actor_id": agent.AgentID, "parameters": params,
			"permit": map[string]any{"audience": "https://relay.example", "tool": "refund", "arguments": map[string]any{"amount": 500}}})
		var out struct{ Permit string }
		_ = json.Unmarshal(rec.Body.Bytes(), &out)
		parts := strings.Split(out.Permit, ".")
		if len(parts) != 3 {
			t.Fatalf("%s: no permit: %d %s", op, rec.Code, rec.Body)
		}
		raw, _ := base64.RawURLEncoding.DecodeString(parts[1])
		var c struct {
			Details []map[string]any `json:"authorization_details"`
		}
		if err := json.Unmarshal(raw, &c); err != nil || len(c.Details) != 1 {
			t.Fatalf("%s: %s", op, raw)
		}
		return c.Details[0]
	}
	for _, class := range []string{contract.ClassRead, contract.ClassWrite} {
		d := detail("op-"+class, class)
		if d[contract.PermitClass] != class || d[contract.PermitApproval] != nil {
			t.Errorf("%s: class %v, approval %v", class, d[contract.PermitClass], d[contract.PermitApproval])
		}
	}
	if d := detail("op-none", nil); d[contract.PermitClass] != nil {
		t.Errorf("a call with no class got one: %v", d)
	}
}
