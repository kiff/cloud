package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/executors"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/permit"
	cloudruntime "github.com/kiff/cloud/api/internal/runtime"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/tooloutcome"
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

// phoneHoldDomain governs the claim by its month in credits alone, as the relay's permit binds it.
const phoneHoldDomain = `domain: gateway
entity: ToolCall
events: [TOOL_CALL_REQUESTED]
states: [requested]
transitions:
  - on: TOOL_CALL_REQUESTED
    from: ""
    to: requested
actions:
  - name: phone_number_claim
    required_parameters: [credits]
    parameters:
      - name: credits
        type: int
        min: 0
        unit: CREDITS
    required_permissions: [tools.phone_number_claim]
    risk: high
    approval: never
    executor: cloud.proxy
permissions:
  roles:
    gateway_agent: [tools.phone_number_claim]
`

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
	if err := src.Save(ctx, tnt.ID, []byte(phoneHoldDomain)); err != nil {
		t.Fatal(err)
	}
	rt := cloudruntime.New(cloudruntime.NewMemoryResolver(tenantStore, src, executors.DefaultRegistry()))
	is := testIssuer(t)
	is.Targets = phoneTargets{permit.NewMemoryTargets()}
	opts := []handlers.ProposalsOption{handlers.WithProposalsMandates(&heldCards{}), handlers.WithProposalsLocker(&memLocker{}),
		handlers.WithProposalsPermits(is), gatewaySigned()}
	if lines != nil {
		opts = append(opts, handlers.WithProposalsPhoneHolds(lines))
	}
	inner := http.NewServeMux()
	handlers.NewProposalsHandler(rt, opts...).Register(inner)
	id := auth.Identity{Tenant: tnt.ID, Subject: "agent", Roles: []string{"gateway_agent"}}
	return withFakeIdentity(inner, id), is
}

func claimLine(t *testing.T, h http.Handler, op string) phoneDecision {
	t.Helper()
	return claimLineFor(t, h, op, "CO", "local", 2000)
}

func claimLineFor(t *testing.T, h http.Handler, op, country, kind string, credits int64) phoneDecision {
	t.Helper()
	args := fmt.Sprintf(`{"country":%q,"type":%q,"number":"+5760155500","credits":%d}`, country, kind, credits)
	body := map[string]any{
		"id": op, "entity_id": op, "entity_type": "ToolCall", "action_name": "phone_number_claim", "actor_id": "agent",
		"parameters": map[string]any{"credits": credits, handlers.GatewayUnitParam: "credits"},
		"permit":     map[string]any{"arguments": json.RawMessage(args)},
	}
	rr := drivePost(t, h, "/v1/proposals/decide", body)
	var r phoneDecision
	if err := json.Unmarshal(rr.Body.Bytes(), &r); err != nil {
		t.Fatalf("decode %d %s", rr.Code, rr.Body.String())
	}
	return r
}

// phoneDecision is a decision with its message, which says a short balance's shortfall.
type phoneDecision struct {
	decideResult
	Message string `json:"message"`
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

// Invariant: a line's month is KIFF's price for its country and type, never the number the agent sends: a claim one
// credit under or over that price, or for a line KIFF has no price for, holds nothing and claims nothing.
// Category: money
// Attack: draft the claim with "credits": 1 (or one under the month), so a 1-credit hold buys the line
// Refused: blocked phone_credits, no permit, no hold, the price said
func TestPhoneClaim_TheMonthIsKIFFsPriceNotTheClaims(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		country, kind string
		credits       int64
		says          string
	}{
		{"CO", "local", 1999, "this line's month is 2000 credits, not 1999"},
		{"CO", "local", 1, "this line's month is 2000 credits, not 1"},
		{"CO", "local", 2001, "this line's month is 2000 credits, not 2001"},
		{"EC", "local", 2000, "this line's month is 4000 credits, not 2000"},
		{"EC", "toll_free", 5000, `KIFF has no price for a "toll_free" line in "EC"`},
		{"", "local", 2000, `KIFF has no price for a "local" line in ""`},
	} {
		lines := &fakeLines{left: 1_000_000}
		h, _ := phoneHoldRig(t, lines)
		r := claimLineFor(t, h, "op-price", tc.country, tc.kind, tc.credits)
		if r.Outcome != "blocked" || r.Permit != "" || !slices.Contains(r.Reasons, "phone_credits") || !strings.HasPrefix(r.Message, tc.says) {
			t.Fatalf("%s %s %d: %+v", tc.country, tc.kind, tc.credits, r)
		}
		if len(lines.holds) != 0 || lines.left != 1_000_000 {
			t.Fatalf("%s %s %d: held %v", tc.country, tc.kind, tc.credits, lines.holds)
		}
	}
	// The same balance, KIFF's price: allowed, the month held.
	lines := &fakeLines{left: 1_000_000}
	h, _ := phoneHoldRig(t, lines)
	if r := claimLineFor(t, h, "op-ec", "EC", "local", 4000); r.Outcome != "allowed" || lines.left != 1_000_000-4000 {
		t.Fatalf("EC local 4000: %+v, left %d", r, lines.left)
	}
}

// racingLines says yes at the gate, then finds the balance gone when it holds under the credit lock: another hold,
// a run or a call spent it in between.
type racingLines struct{ fakeLines }

func (r *racingLines) CheckPhone(context.Context, string, int64) (string, int64, error) {
	return "", 0, nil
}

// Invariant: the hold under the credit lock decides, not the gate before it: when the balance drops between the two,
// no permit is minted and nothing is held.
// Category: money
// Attack: spend the balance between the gate's read and the hold, so the claim's permit is minted with nothing held
// Refused: no permit, phone_credits with the shortfall in credits
func TestPhoneClaim_ABalanceSpentAfterTheGateClaimsNothing(t *testing.T) {
	t.Parallel()
	lines := &racingLines{fakeLines{left: 500}}
	h, _ := phoneHoldRig(t, lines)
	r := claimLine(t, h, "op-race")
	if r.Permit != "" || !slices.Contains(r.Reasons, "phone_credits") || r.Message != "Add credits to get this line: 1500 more credits are needed for its month. Nothing was claimed." {
		t.Fatalf("decision: %+v", r)
	}
	if len(lines.holds) != 0 || lines.left != 500 {
		t.Fatalf("held %v, left %d", lines.holds, lines.left)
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

// watchHolds is the meter's open holds, and what the watch settled.
type watchHolds struct {
	open             []meter.PhoneHold
	charged, release []string
	swept            int
}

func (w *watchHolds) OpenPhoneHolds(context.Context, int) ([]meter.PhoneHold, error) {
	return w.open, nil
}

func (w *watchHolds) SettlePhoneHold(_ context.Context, _, id string, claimed bool, _ time.Time) (meter.PhoneHold, error) {
	if claimed {
		w.charged = append(w.charged, id)
	} else {
		w.release = append(w.release, id)
	}
	return meter.PhoneHold{ID: id}, nil
}

func (w *watchHolds) SweepPhoneHolds(context.Context, time.Time) (int, error) { return w.swept, nil }

type watchOutcomes map[string]tooloutcome.Outcome

func (o watchOutcomes) Outcomes(_ context.Context, _ string, ids []string) (map[string]tooloutcome.Outcome, error) {
	got := map[string]tooloutcome.Outcome{}
	for _, id := range ids {
		if v, ok := o[id]; ok {
			got[id] = v
		}
	}
	return got, nil
}

// Invariant: a line's month is charged only when its claim went through at the relay; a claim Connect refused or that
// was never sent releases its hold, and one with no answer yet waits for the sweep at the hold's bound, never charged.
// Category: money
// Attack: Connect fails after KIFF held the month, or the relay's answer is lost, and the month is charged anyway
// Refused: the watch charges only on Done
func TestPhoneHoldWatch_ChargesOnlyAClaimThatWentThrough(t *testing.T) {
	holds := &watchHolds{swept: 1, open: []meter.PhoneHold{
		{ID: "ph_done", Tenant: "t1", Operation: "op-done"}, {ID: "ph_refused", Tenant: "t1", Operation: "op-refused"},
		{ID: "ph_unsent", Tenant: "t1", Operation: "op-unsent"}, {ID: "ph_sending", Tenant: "t1", Operation: "op-sending"},
		{ID: "ph_unknown", Tenant: "t1", Operation: "op-unknown"}, {ID: "ph_none", Tenant: "t1", Operation: "op-none"}}}
	outcomes := watchOutcomes{
		"op-done": {Status: tooloutcome.Done}, "op-refused": {Status: tooloutcome.RefusedByTool, Message: "Connect couldn't claim"},
		"op-unsent": {Status: tooloutcome.NotSent}, "op-sending": {Status: tooloutcome.Sending}, "op-unknown": {Status: tooloutcome.Unknown},
	}
	w := &handlers.PhoneHoldWatch{Holds: holds, Outcomes: outcomes, Now: func() time.Time { return time.Unix(1_800_000_000, 0) }}
	charged, released, err := w.RunOnce(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if charged != 1 || released != 3 || !slices.Equal(holds.charged, []string{"ph_done"}) || !slices.Equal(holds.release, []string{"ph_refused", "ph_unsent"}) {
		t.Fatalf("charged %d %v, released %d %v", charged, holds.charged, released, holds.release)
	}
}

// Invariant: a hold the sweep releases with its claim's answer unknown is logged, so a line claimed with its month
// uncharged is seen; a hold still within its bound, or one settled on its answer, isn't.
// Category: money
// Attack: a claim that went through at Connect but whose answer never reached the relay, released free and unseen
// Refused: nothing; one warning per such hold, naming its ids and never its number
func TestPhoneHoldWatch_LogsAHoldReleasedWithItsAnswerUnknown(t *testing.T) {
	now := time.Unix(1_800_000_000, 0).UTC()
	old, fresh := now.Add(-meter.PhoneHoldBound-time.Second), now.Add(-time.Minute)
	holds := &watchHolds{open: []meter.PhoneHold{
		{ID: "ph_old_sending", Tenant: "t1", Operation: "op-sending", Made: old},
		{ID: "ph_old_none", Tenant: "t1", Operation: "op-none", Made: old},
		{ID: "ph_fresh_unknown", Tenant: "t1", Operation: "op-unknown", Made: fresh},
		{ID: "ph_old_done", Tenant: "t1", Operation: "op-done", Made: old}}}
	outcomes := watchOutcomes{"op-sending": {Status: tooloutcome.Sending}, "op-unknown": {Status: tooloutcome.Unknown}, "op-done": {Status: tooloutcome.Done}}
	var buf bytes.Buffer
	w := &handlers.PhoneHoldWatch{Holds: holds, Outcomes: outcomes, Now: func() time.Time { return now },
		Logger: slog.New(slog.NewTextHandler(&buf, nil))}
	if _, _, err := w.RunOnce(context.Background()); err != nil {
		t.Fatal(err)
	}
	log := buf.String()
	for _, want := range []string{"hold=ph_old_sending", "outcome=sending", "hold=ph_old_none", "outcome=none"} {
		if !strings.Contains(log, want) {
			t.Fatalf("missing %q in:\n%s", want, log)
		}
	}
	for _, not := range []string{"ph_fresh_unknown", "ph_old_done", "+57"} {
		if strings.Contains(log, not) {
			t.Fatalf("logged %q:\n%s", not, log)
		}
	}
	if n := strings.Count(log, "level=WARN"); n != 2 {
		t.Fatalf("%d warnings:\n%s", n, log)
	}
	// The ops alarm matches this key, never the warning's words: each warning carries it.
	if n := strings.Count(log, "event="+handlers.PhoneClaimAnswerLost); n != 2 || handlers.PhoneClaimAnswerLost != "phone_claim_answer_lost" {
		t.Fatalf("%d warnings carry event=%s:\n%s", n, handlers.PhoneClaimAnswerLost, log)
	}
}
