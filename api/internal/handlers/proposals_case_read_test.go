package handlers

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: a refund case's own read is a fact only KIFF's gateway may state: it is read only from a call whose body KIFF verified as the gateway's own, and taken out of every proposal.
// Category: authority
// Attack: an agent sends kiff_case_read on its own key, to the gateway's domain unsigned or to any other domain, so a Card that asks before each lookup lets its read through unasked
// Refused: the mark is taken out and read as false; only a signed gateway call carries it to the decision
func TestACaseReadIsReadOnlyFromTheGatewaysSignedCall(t *testing.T) {
	prop := func() kiffproposal.ActionProposal {
		return kiffproposal.ActionProposal{ID: "p1", ActionName: "get_charge", ActorID: "agt_1",
			Parameters: map[string]any{GatewayCaseReadParam: true, "charge": "ch_1"}}
	}
	for name, c := range map[string]struct {
		ctx  context.Context
		spec domain.Spec
		want bool
	}{
		"the gateway's domain, signed":   {withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}, true},
		"the gateway's domain, unsigned": {context.Background(), domain.Spec{Domain: gatewayDomain}, false},
		"another domain, signed":         {withGatewaySigned(context.Background()), domain.Spec{Domain: "billing"}, false},
		"another domain, unsigned":       {context.Background(), domain.Spec{Domain: "billing"}, false},
	} {
		got, out := takeClass(c.ctx, c.spec, prop())
		if got.caseRead != c.want {
			t.Errorf("%s: read as a case read %v, want %v", name, got.caseRead, c.want)
		}
		if _, left := out.Parameters[GatewayCaseReadParam]; left {
			t.Errorf("%s: the mark stayed in the proposal's parameters", name)
		}
		if out.Parameters["charge"] != "ch_1" {
			t.Errorf("%s: the call's own parameters changed: %v", name, out.Parameters)
		}
	}
}
