package handlers

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: which argument a money call carries its amount under is a fact only KIFF's gateway states: it is read only from a call whose body KIFF verified as the gateway's own, taken out of every proposal, and put on the decided request
// Category: authority
// Attack: an agent names a side number (a fee of €1) as the amount, on its own key, so a Card capping that number runs a €900 refund on its own
// Refused: the name is taken out and read as none unless the gateway signed the call; with none, no sum bounds the money and it asks
func TestTheAmountArgumentIsReadOnlyFromTheGatewaysSignedCall(t *testing.T) {
	prop := func() kiffproposal.ActionProposal {
		return kiffproposal.ActionProposal{ID: "p1", ActionName: "refund", ActorID: "agt_1",
			Parameters: map[string]any{GatewayAmountArgParam: "amount_cents", GatewayClassParam: mandate.ClassMoney, "amount_cents": 400}}
	}
	for name, c := range map[string]struct {
		ctx  context.Context
		spec domain.Spec
		want string
	}{
		"the gateway's domain, signed":   {withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}, "amount_cents"},
		"the gateway's domain, unsigned": {context.Background(), domain.Spec{Domain: gatewayDomain}, ""},
		"another domain, signed":         {withGatewaySigned(context.Background()), domain.Spec{Domain: "billing"}, ""},
	} {
		got, out := takeClass(c.ctx, c.spec, prop())
		if got.amountArg != c.want {
			t.Errorf("%s: amount argument %q, want %q", name, got.amountArg, c.want)
		}
		if _, left := out.Parameters[GatewayAmountArgParam]; left {
			t.Errorf("%s: the name stayed in the proposal's parameters", name)
		}
		if out.Parameters["amount_cents"] != 400 {
			t.Errorf("%s: the call's own parameters changed: %v", name, out.Parameters)
		}
		req := mandate.Request{}
		(&ProposalsHandler{}).classInto(withClass(context.Background(), got), "t1", &req)
		if req.AmountArg != c.want {
			t.Errorf("%s: decided with amount argument %q, want %q", name, req.AmountArg, c.want)
		}
	}
}
