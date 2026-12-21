package handlers

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: who a send reaches, and when they wrote in, is a fact only KIFF's gateway states: read only from a call
// whose body KIFF verified as the gateway's own, taken out of every proposal's parameters, and a time KIFF can't
// read is "never wrote in".
// Category: authority
// Attack: an agent sends kiff_recipient_wrote_at itself, on its own key, so a Card that opens sends only to people
// who wrote in lets it send to anyone
// Refused: unsigned, the decision reads no recipient check at all; signed, an unreadable time reads as none
func TestARecipientsWroteInTimeIsReadOnlyFromTheGatewaysSignedCall(t *testing.T) {
	prop := func(wrote string) kiffproposal.ActionProposal {
		return kiffproposal.ActionProposal{ID: "p1", ActionName: "sendMessage", ActorID: "agt_1",
			Parameters: map[string]any{GatewayClassParam: mandate.ClassIrreversible, GatewayRecipientCheckedParam: true,
				GatewayRecipientWroteAtParam: wrote, GatewayReachesUnboundParam: true, "to": "ana@example.com"}}
	}
	at := time.Date(2026, 12, 21, 9, 0, 0, 0, time.UTC)
	for name, c := range map[string]struct {
		ctx         context.Context
		spec        domain.Spec
		wrote       string
		wantChecked bool
		want        time.Time
	}{
		"the gateway's domain, signed":   {withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}, "2026-12-21T09:00:00Z", true, at},
		"signed, never wrote in":         {withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}, "", true, time.Time{}},
		"signed, a time KIFF can't read": {withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}, "Monday", true, time.Time{}},
		"the gateway's domain, unsigned": {context.Background(), domain.Spec{Domain: gatewayDomain}, "2026-12-21T09:00:00Z", false, time.Time{}},
		"another domain, signed":         {withGatewaySigned(context.Background()), domain.Spec{Domain: "billing"}, "2026-12-21T09:00:00Z", false, time.Time{}},
	} {
		got, out := takeClass(c.ctx, c.spec, prop(c.wrote))
		for _, p := range []string{GatewayRecipientCheckedParam, GatewayRecipientWroteAtParam, GatewayReachesUnboundParam} {
			if _, left := out.Parameters[p]; left {
				t.Errorf("%s: %s stayed in the proposal's parameters", name, p)
			}
		}
		if out.Parameters["to"] != "ana@example.com" {
			t.Errorf("%s: the call's own parameters changed: %v", name, out.Parameters)
		}
		req := mandate.Request{}
		(&ProposalsHandler{}).classInto(withClass(context.Background(), got), "t1", &req)
		if req.ReachesUnbound != c.wantChecked {
			t.Errorf("%s: decided with reaches_unbound=%v, want %v", name, req.ReachesUnbound, c.wantChecked)
		}
		if req.RecipientChecked != c.wantChecked || !req.RecipientWroteAt.Equal(c.want) {
			t.Errorf("%s: decided with checked=%v wrote_at=%v, want %v %v", name, req.RecipientChecked, req.RecipientWroteAt, c.wantChecked, c.want)
		}
	}
}
