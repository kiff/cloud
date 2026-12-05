package handlers

import (
	"context"
	"errors"
	"net/http"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
	kiffruntime "github.com/kiff/kiff/pkg/kiff/runtime"
)

// noRuntimes resolves no tenant: the refusal is answered before any runtime
// is needed, and its record is skipped when none can be had.
type noRuntimes struct{}

var errNoRuntime = errors.New("no runtime in this test")

func (noRuntimes) For(context.Context, string) (*kiffruntime.Runtime, error) {
	return nil, errNoRuntime
}
func (noRuntimes) ForDomain(context.Context, string, string) (*kiffruntime.Runtime, error) {
	return nil, errNoRuntime
}
func (noRuntimes) SpecForDomain(context.Context, string, string) (domain.Spec, error) {
	return domain.Spec{}, errNoRuntime
}
func (noRuntimes) DomainIDFor(context.Context, string, string) (string, error) {
	return "", errNoRuntime
}

// Invariant: a call in the gateway's domain is decided only under the mark
// its verified signature sets. The handlers check the signature first today;
// a path that ever reaches the decision without that check fails closed.
// Category: authority
// Attack: a later route or refactor reaches evaluate or the trial for a gateway-domain call without the signature check, carrying class, unit and ask parameters the agent wrote
// Refused: evaluate answers invalid gateway_signature and the trial 403 gateway_signature, before any parameter is read or anything is drawn
func TestAGatewayCallWithoutTheSignaturesMarkIsRefusedNotDecided(t *testing.T) {
	h := &ProposalsHandler{tenants: noRuntimes{}}
	id := auth.Identity{Tenant: "t1", AgentID: "agt_1"}
	prop := kiffproposal.ActionProposal{ID: "p1", ActionName: "web_read", ActorID: "agt_1", Parameters: map[string]any{
		GatewayClassParam: "irreversible", GatewayClassReviewedParam: true, GatewayUnitParam: "EUR",
	}}
	resp := h.evaluate(context.Background(), id, prop, "", false, nil, domain.Spec{Domain: gatewayDomain})
	if resp.Outcome != string(outcomeInvalid) || len(resp.Reasons) != 1 || resp.Reasons[0] != reasonGatewayUnsigned || resp.Permit != "" {
		t.Fatalf("an unmarked gateway call was decided: %+v", resp)
	}
	out, status := h.decideTrial(context.Background(), id, gatewayTrialRequest{ActionName: "web_read", Draft: gatewayTrialLive, Run: "run-1",
		Parameters: map[string]any{GatewayClassParam: "write"}})
	if m, _ := out.(map[string]any); status != http.StatusForbidden || m["error"] != reasonGatewayUnsigned {
		t.Fatalf("an unmarked trial: %d %v", status, out)
	}
	if !unsignedGatewayCall(context.Background(), domain.Spec{Domain: gatewayDomain}) ||
		unsignedGatewayCall(withGatewaySigned(context.Background()), domain.Spec{Domain: gatewayDomain}) ||
		unsignedGatewayCall(context.Background(), domain.Spec{Domain: "billing"}) {
		t.Fatal("unsignedGatewayCall: only a gateway-domain call without the mark")
	}
}
