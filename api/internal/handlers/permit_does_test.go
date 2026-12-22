package handlers_test

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"maps"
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
// Attack: a taf's own call says it's a look, or a change, to have the relay treat its answer so; a look nobody reviewed, decided as
// strictly as a change, is told as one
// Refused: only a call the gateway signed says what it does; a look is told as a look however strictly it was decided
func TestThePermitSaysWhatTheCallIs(t *testing.T) {
	is := testIssuer(t)
	is.Targets = relayTargets{}
	r := newSentTrialRig(t, handlers.WithProposalsPermits(is), handlers.WithProposalsLocker(&memLocker{}))
	agent := gatewayKey("refund-agent", "")
	detail := func(op string, class map[string]any) map[string]any {
		t.Helper()
		resolved, err := r.rt.For(t.Context(), r.tnt)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = resolved.IngestRaw(t.Context(), kiffadapter.RawInput{ID: "evt-" + op, Adapter: "cloud", Type: "TOOL_CALL_REQUESTED",
			Source: "kiff-gateway", ReceivedAt: time.Now().UTC(), EntityID: op, EntityType: "ToolCall", ActorID: agent.AgentID, Payload: map[string]any{}})
		params := map[string]any{"amount": 500}
		maps.Copy(params, class)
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
	for name, c := range map[string]struct {
		class map[string]any
		want  any
	}{
		"a read":   {map[string]any{handlers.GatewayClassParam: "read", handlers.GatewayClassFloorParam: "read"}, contract.DoesLook},
		"a write":  {map[string]any{handlers.GatewayClassParam: "write", handlers.GatewayClassFloorParam: "write"}, contract.DoesChange},
		"no class": {nil, nil},
	} {
		d := detail("op-"+strings.ReplaceAll(name, " ", "-"), c.class)
		if d[contract.PermitDoes] != c.want {
			t.Errorf("%s: does %v, want %v", name, d[contract.PermitDoes], c.want)
		}
	}
}
