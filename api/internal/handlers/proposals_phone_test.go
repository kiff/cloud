package handlers_test

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
	cloudruntime "github.com/kiff/cloud/api/internal/runtime"
	"github.com/kiff/cloud/api/internal/tenant"
)

// A phone line's claim, as tafs cloud's relay registers it (design §0b): its
// amount is the line's month in credits, a KIFF quantity, never a currency.
const phoneDomain = `domain: gateway
entity: ToolCall
events: [TOOL_CALL_REQUESTED]
states: [requested]
transitions:
  - on: TOOL_CALL_REQUESTED
    from: ""
    to: requested
actions:
  - name: phone_number_claim
    allowed_states: [requested]
    required_parameters: [credits, number]
    parameters:
      - name: credits
        type: int
        min: 0
        unit: CREDITS
      - name: number
        type: string
        min_length: 1
        max_length: 32
    required_permissions: [tools.phone_number_claim]
    risk: high
    approval: never
    executor: cloud.proxy
permissions:
  roles:
    gateway_agent: [tools.phone_number_claim]
`

func phoneSetup(t *testing.T) http.Handler {
	t.Helper()
	ctx := context.Background()
	tenantStore := tenant.NewMemoryStore()
	tnt := tenant.Tenant{ID: tenant.NewID(), Slug: "tenant-phone", Status: tenant.StatusActive}
	if err := tenantStore.Create(ctx, tnt); err != nil {
		t.Fatal(err)
	}
	src := domain.NewMemorySource()
	if err := src.Save(ctx, tnt.ID, []byte(phoneDomain)); err != nil {
		t.Fatal(err)
	}
	rt := cloudruntime.New(cloudruntime.NewMemoryResolver(tenantStore, src, executors.DefaultRegistry()))
	h := handlers.NewProposalsHandler(rt, gatewaySigned())
	inner := http.NewServeMux()
	h.Register(inner)
	return withFakeIdentity(inner, auth.Identity{Tenant: tnt.ID, Subject: "subj", Roles: []string{"gateway_agent"}})
}

// Invariant: a claim in another unit than the Card counts (a currency where the Card counts credits) is blocked and
// counted nowhere, never summed as if the numbers matched
// Category: money
// Attack: a claim's call carries EUR (or an unchecked unit) so its 2000 reads against a Card's limit in another unit
// Refused: amount_unit_mismatch, or amount_unit_unverified, blocked
func TestProposals_APhoneClaimInAnotherUnitThanCreditsIsBlocked(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct{ unit, reason string }{
		{"eur", "amount_unit_mismatch"},
		{"usd", "amount_unit_mismatch"},
		{handlers.UnitUnverified, "amount_unit_unverified"},
	} {
		srv := phoneSetup(t)
		rec := drivePost(t, srv, "/v1/proposals/decide", map[string]any{
			"id": "pc-" + tc.unit, "entity_id": "pc-" + tc.unit, "entity_type": "ToolCall", "action_name": "phone_number_claim", "actor_id": "agent",
			"parameters": map[string]any{"credits": 2000, "number": "+576015550000", handlers.GatewayUnitParam: tc.unit},
		})
		assertOutcome(t, rec, http.StatusOK, "blocked", []string{tc.reason})
	}
	// In credits, the Card's own unit, it's decided as any call is.
	srv := phoneSetup(t)
	rec := drivePost(t, srv, "/v1/proposals/decide", map[string]any{
		"id": "pc-credits", "entity_id": "pc-credits", "entity_type": "ToolCall", "action_name": "phone_number_claim", "actor_id": "agent",
		"parameters": map[string]any{"credits": 2000, "number": "+576015550000", handlers.GatewayUnitParam: "credits"},
	})
	if strings.Contains(rec.Body.String(), "amount_unit") {
		t.Fatalf("credits: %s", rec.Body)
	}
}
