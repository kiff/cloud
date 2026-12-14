package gateway_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// pinnedProc answers a charge read made through stripe_api_read pinned to
// GetChargesCharge, as planque's refunds connection makes it, with the
// processor's own charge.
type pinnedProc struct{ *processorTool }

func (p pinnedProc) CallTool(ctx context.Context, a, b, tool string, args json.RawMessage) (json.RawMessage, error) {
	if tool == "stripe_api_read" {
		var in map[string]any
		_ = json.Unmarshal(args, &in)
		if in["stripe_api_operation_id"] == "GetChargesCharge" {
			tool = "get_charge"
		}
	}
	return p.processorTool.CallTool(ctx, a, b, tool, args)
}

// Invariant: a refund case's own charge read asks no one for the receipt link its answer carries, since that answer stays in the gateway; the same read called by the agent still asks each call
// Category: authority
// Attack: the agent calls the pinned charge read itself to get each charge's receipt_url, a page that opens with no sign-in
// Refused: the agent's call goes to its owner on each call; the case's own reads, whose answer never reaches the agent, carry no ask, so a refund isn't held at its read
func TestARefundCasesPinnedChargeReadAsksNoOneButTheAgentsOwnCallDoes(t *testing.T) {
	r := newRefundRig(t)
	r.gw.Forward = pinnedProc{r.proc}
	charge := gateway.Tool{Name: "get_charge", App: "stripe", UpstreamURL: procURL, UpstreamTool: "stripe_api_read", ReadOnly: true, Universal: true,
		FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"GetChargesCharge"}`),
		InputSchema: json.RawMessage(`{"type":"object","properties":{"charge":{"type":"string"}}}`)}
	r.gw.Catalog = catalog{governedRefund, readTool("get_account"), charge, readTool("list_refunds")}
	if got := r.call(t, "agent-key", caseCall(200, "ticket-7", "op-1")); got.isError {
		t.Fatalf("the refund: %+v", got)
	}
	if r.proc.refundWrites() != 1 {
		t.Fatalf("%d refunds sent, want 1", r.proc.refundWrites())
	}
	rows, err := r.pool.Query(context.Background(), `SELECT key FROM gateway.invocations WHERE tool='get_charge'`)
	if err != nil {
		t.Fatal(err)
	}
	var reads []string
	for rows.Next() {
		var k string
		if err := rows.Scan(&k); err != nil {
			t.Fatal(err)
		}
		reads = append(reads, k)
	}
	rows.Close()
	if len(reads) == 0 {
		t.Fatal("the refund made no charge read: the case needs one")
	}
	r.api.mu.Lock()
	for _, k := range reads {
		p := r.api.params[k]
		if ask := p[gateway.OwnerAskParam]; ask != nil {
			t.Errorf("the case's charge read %s asks %v: its answer stays in the gateway", k, ask)
		}
	}
	r.api.mu.Unlock()
	// The agent's own call of the same read answers it the receipt link.
	call := r.callNamed(t, "get_charge", map[string]any{"charge": "ch_1"})
	key, _ := call["invocation"].(string)
	r.api.mu.Lock()
	ask := r.api.params[key][gateway.OwnerAskParam]
	r.api.mu.Unlock()
	if key == "" || ask != gateway.OwnerAskEachCall {
		t.Fatalf("the agent's own charge read (%q) asks %v, want %s", key, ask, gateway.OwnerAskEachCall)
	}
}
