package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"sync"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/permit"
	cloudruntime "github.com/kiff/cloud/api/internal/runtime"
	"github.com/kiff/cloud/api/internal/tenant"
)

// The phone door's §0b condition 7 (the owner's rule): KIFF holds the line's month in credits ({L}) from the
// balance before it sends phone_number_claim, and a balance that can't pay {L} claims nothing.

// fakeLines is the account's balance for lines: left credits, and the holds made.
type fakeLines struct {
	mu    sync.Mutex
	left  int64
	holds []string
}

func (f *fakeLines) CheckPhone(_ context.Context, _ string, credits int64) (string, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.left < credits {
		return "phone_credits", credits - f.left, nil
	}
	return "", 0, nil
}

func (f *fakeLines) HoldPhone(_ context.Context, _, _, _ string, credits int64) (string, string, int64, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.left < credits {
		return "", "phone_credits", credits - f.left, nil
	}
	f.left -= credits
	id := "ph_test_1"
	f.holds = append(f.holds, id)
	return id, "", 0, nil
}

type phoneTargets struct{ *permit.MemoryTargets }

var phoneTarget = permit.Target{Domain: "gateway", Action: "phone_number_claim", Tool: "phone_number_claim",
	Audience: "https://tafs.example.com/v1/phone/mcp", AmountArg: "credits"}

func (phoneTargets) Get(_ context.Context, _, _, action string) (permit.Target, bool, error) {
	if action != "phone_number_claim" {
		return permit.Target{}, false, nil
	}
	return phoneTarget, true, nil
}

func phoneHoldRig(t *testing.T, lines handlers.PhoneHolder) (http.Handler, *permit.Issuer) {
	t.Helper()
	ctx := context.Background()
	tenantStore := tenant.NewMemoryStore()
	tnt := tenant.Tenant{ID: tenant.NewID(), Slug: "tenant-phone-hold", Status: tenant.StatusActive}
	if err := tenantStore.Create(ctx, tnt); err != nil {
		t.Fatal(err)
	}
	src := domain.NewMemorySource()
	if err := src.Save(ctx, tnt.ID, []byte(phoneDomain)); err != nil {
		t.Fatal(err)
	}
	rt := cloudruntime.New(cloudruntime.NewMemoryResolver(tenantStore, src, executors.DefaultRegistry()))
	is := testIssuer(t)
	is.Targets = phoneTargets{permit.NewMemoryTargets()}
	opts := []handlers.ProposalsOption{handlers.WithProposalsMandates(&heldCards{}), handlers.WithProposalsLocker(&memLocker{}),
		handlers.WithProposalsPermits(is)}
	if lines != nil {
		opts = append(opts, handlers.WithProposalsPhoneHolds(lines))
	}
	inner := http.NewServeMux()
	handlers.NewProposalsHandler(rt, opts...).Register(inner)
	id := auth.Identity{Tenant: tnt.ID, Subject: "agent", Roles: []string{"gateway_agent"}}
	return withFakeIdentity(inner, id), is
}

func claimLine(t *testing.T, h http.Handler, op string) decideResult {
	t.Helper()
	args := `{"country":"CO","type":"local","number":"+576015550000","credits":2000}`
	body := map[string]any{
		"id": op, "entity_id": op, "entity_type": "ToolCall", "action_name": "phone_number_claim", "actor_id": "agent",
		"parameters": map[string]any{"credits": 2000, "number": "+576015550000", handlers.GatewayUnitParam: "credits"},
		"permit":     map[string]any{"arguments": json.RawMessage(args)},
	}
	rr := drivePost(t, h, "/v1/proposals/decide", body)
	var r decideResult
	if err := json.Unmarshal(rr.Body.Bytes(), &r); err != nil {
		t.Fatalf("decode %d %s", rr.Code, rr.Body.String())
	}
	return r
}

// Invariant: a balance that can't pay a line's month claims nothing: no permit, no hold, the shortfall said.
// Category: money
// Attack: claim a line on zero credits, or one credit short, with the Card's room and the person's yes
// Refused: blocked phone_credits, with no permit, so the relay is never sent the claim
func TestPhoneClaim_ABalanceShortOfTheLinesMonthClaimsNothing(t *testing.T) {
	t.Parallel()
	for _, left := range []int64{0, 1999} {
		lines := &fakeLines{left: left}
		h, _ := phoneHoldRig(t, lines)
		r := claimLine(t, h, "op-short")
		if r.Outcome != "blocked" || r.Permit != "" || len(r.Reasons) != 1 || r.Reasons[0] != "phone_credits" {
			t.Fatalf("left %d: %+v", left, r)
		}
		if len(lines.holds) != 0 {
			t.Fatalf("left %d: held %v", left, lines.holds)
		}
	}
}

// Invariant: an exact balance claims the line once: {L} is held before the permit is minted, and the permit names
// the hold, which the relay requires.
// Category: money
// Attack: a permit minted with nothing held, so the line is claimed before its month is paid
// Refused: nothing; one hold, and its id in the permit's authorization details
func TestPhoneClaim_AnExactBalanceHoldsTheMonthAndThePermitNamesTheHold(t *testing.T) {
	t.Parallel()
	lines := &fakeLines{left: 2000}
	h, is := phoneHoldRig(t, lines)
	r := claimLine(t, h, "op-exact")
	if r.Outcome != "allowed" || r.Permit == "" {
		t.Fatalf("decision: %+v", r)
	}
	c := permitClaims(t, r.Permit, is.Key.Public().Pub)
	if c.Details[0].Hold != "ph_test_1" || len(lines.holds) != 1 || lines.left != 0 {
		t.Fatalf("hold %q, holds %v, left %d", c.Details[0].Hold, lines.holds, lines.left)
	}
}

// Invariant: with no balance to hold a line's month against, no line is claimed.
// Category: money
// Attack: a deployment with phone lines connected but no meter behind the hold
// Refused: blocked phone_credits, no permit
func TestPhoneClaim_NoHoldsNoClaim(t *testing.T) {
	t.Parallel()
	h, _ := phoneHoldRig(t, nil)
	r := claimLine(t, h, "op-none")
	if r.Outcome != "blocked" || r.Permit != "" {
		t.Fatalf("decision: %+v", r)
	}
}
