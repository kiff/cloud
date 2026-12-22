package handlers_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/starts"
	kiffadapter "github.com/kiff/kiff/pkg/kiff/adapter"
)

// unreadStarts can't be read.
type unreadStarts struct{ starts.Store }

func (unreadStarts) Waits(context.Context, string, string) (bool, bool, error) {
	return false, false, errors.New("down")
}

// Invariant: nothing a new taf calls is allowed until its person starts it, whatever the call says of itself
// Category: authority
// Attack: a taf that waits asks for a call its signed Card allows, as a plain call, or as its version's own trial, which sends
// Refused: each, drawing nothing; one KIFF can't read is refused too. An agent never made waiting runs as before, and so does
// this one once it's started
func TestATafThatWaitsIsLetThroughNowhere(t *testing.T) {
	store := starts.NewMemoryStore()
	r := newSentTrialRig(t, handlers.WithProposalsStarts(store))
	agent := gatewayKey("refund-agent", "")
	if code, d := r.call(t, agent, "tc-never", 1000, ""); code != http.StatusOK || d.Outcome != "allowed" {
		t.Fatalf("an agent never made waiting: %d %+v", code, d)
	}
	drawn := r.used(t, "card-refunds")
	if err := store.Wait(t.Context(), r.tnt, "refund-agent", time.Now()); err != nil {
		t.Fatal(err)
	}
	for name, draft := range map[string]string{"a plain call": "", "its version's trial, which sends": "drf_try"} {
		if _, d := r.call(t, agent, "tc-waits-"+draft, 1000, draft); d.Outcome != "blocked" || !slices.Contains(d.Reasons, "waits_for_start") {
			t.Errorf("%s: %+v", name, d)
		}
	}
	if n := r.used(t, "card-refunds"); n != drawn {
		t.Errorf("while it waits it drew %d more", n-drawn)
	}
	if _, err := store.Start(t.Context(), r.tnt, "refund-agent", "alice", time.Now()); err != nil {
		t.Fatal(err)
	}
	if code, d := r.call(t, agent, "tc-started", 1000, ""); code != http.StatusOK || d.Outcome != "allowed" {
		t.Errorf("started: %d %+v", code, d)
	}

	down := newSentTrialRig(t, handlers.WithProposalsStarts(unreadStarts{}))
	if _, d := down.call(t, agent, "tc-unread", 1000, ""); d.Outcome != "blocked" || !slices.Contains(d.Reasons, "start_unavailable") {
		t.Errorf("unreadable: %+v", d)
	}
}

// Invariant: while a taf waits, only a practice run's read that the gateway vouches for goes through, and it asks nobody
// Category: authority
// Attack: a taf that waits says "practice" on a payment, or on a call with no class; the taf's own key says it with no
// gateway's signature; a practice read above what its Card allows opens a question to its person
// Refused: each; the vouched read inside its Card is allowed, and the question is a refusal (trial_would_ask) with nothing held
func TestAPracticeReadIsAllAWaitingTafMayDo(t *testing.T) {
	store := starts.NewMemoryStore()
	r := newSentTrialRig(t, handlers.WithProposalsStarts(store))
	agent := gatewayKey("refund-agent", "")
	if err := store.Wait(t.Context(), r.tnt, "refund-agent", time.Now()); err != nil {
		t.Fatal(err)
	}
	for name, c := range map[string]struct {
		amount   int
		class    any
		practice string
		outcome  string
		reason   string
	}{
		"a practice read": {1000, "read", "matched", "allowed", ""},
		"a practice read known a way KIFF has no name for": {1000, "read", "because", "allowed", ""},
		"a practice read past its Card":                    {9000, "read", "matched", "", "trial_would_ask"},
		"a read nobody says is practice":                   {1000, "read", "", "blocked", "waits_for_start"},
		"practice on a write":                              {1000, "write", "matched", "blocked", "waits_for_start"},
		"practice on an irreversible":                      {1000, "irreversible", "matched", "blocked", "waits_for_start"},
		"practice with no class":                           {1000, nil, "matched", "blocked", "waits_for_start"},
	} {
		d := r.practice(t, agent, "tc-"+name, c.amount, c.class, c.practice)
		if c.outcome != "" && d.Outcome != c.outcome || c.outcome == "" && d.Outcome == "allowed" || c.reason != "" && !slices.Contains(d.Reasons, c.reason) {
			t.Errorf("%s: %+v, want %s %s", name, d, c.outcome, c.reason)
		}
	}
	if held, err := r.store.Exceptions(t.Context(), r.tnt, ""); err != nil || len(held) != 0 {
		t.Errorf("a practice run asked its person: %+v, %v", held, err)
	}
	drawn := r.used(t, "card-refunds")
	b, _ := json.Marshal(map[string]any{"id": "tc-own", "entity_id": "tc-own", "entity_type": "ToolCall", "action_name": "refund_payment", "actor_id": agent.AgentID,
		"parameters": map[string]any{"amount": 1000, handlers.GatewayClassParam: "read"}, "practice": "matched"})
	req := httptest.NewRequest(http.MethodPost, "/v1/proposals/decide", bytes.NewReader(b)) // no gateway's signature
	rec := httptest.NewRecorder()
	r.serve(agent).ServeHTTP(rec, req)
	if strings.Contains(rec.Body.String(), `"allowed"`) || r.used(t, "card-refunds") != drawn {
		t.Errorf("the taf's own key, vouching for itself: %d %s", rec.Code, rec.Body)
	}
}

// practice decides a call as the gateway sends a practice run's.
func (r sentTrialRig) practice(t *testing.T, id auth.Identity, call string, amount int, class any, practice string) decided {
	t.Helper()
	resolved, err := r.rt.For(t.Context(), r.tnt)
	if err != nil {
		t.Fatal(err)
	}
	_, _ = resolved.IngestRaw(t.Context(), kiffadapter.RawInput{ID: "evt-" + call, Adapter: "cloud", Type: "TOOL_CALL_REQUESTED",
		Source: "kiff-gateway", ReceivedAt: time.Now().UTC(), EntityID: call, EntityType: "ToolCall", ActorID: id.AgentID, Payload: map[string]any{}})
	params := map[string]any{"amount": amount}
	if class != nil {
		params[handlers.GatewayClassParam] = class
	}
	rec := drivePost(t, r.serve(id), "/v1/proposals/decide", map[string]any{"id": call, "entity_id": call, "entity_type": "ToolCall",
		"action_name": "refund_payment", "actor_id": id.AgentID, "parameters": params, "practice": practice})
	var d decided
	_ = json.Unmarshal(rec.Body.Bytes(), &d)
	return d
}

// Invariant: a taf whose signed draft says it waits doesn't run because its record is gone, and another account's wait is not its own
// Category: authority
// Attack: the record of a wait is lost, and the taf nobody started runs; or the same agent id waiting on another account stops this one
// Refused: the first waits until its person starts it; the second runs
func TestALostWaitStillWaits(t *testing.T) {
	r := newSentTrialRig(t)
	store := starts.Checked(starts.NewMemoryStore(), r.drafts)
	on := func(h ...handlers.ProposalsOption) sentTrialRig { return newSentTrialRigFor(t, r.tnt, h...) }
	r2 := on(handlers.WithProposalsStarts(store))
	agent := gatewayKey("refund-agent", "")
	if err := store.Wait(t.Context(), "another-account", "refund-agent", time.Now()); err != nil {
		t.Fatal(err)
	}
	if _, d := r2.call(t, agent, "tc-other-account", 1000, ""); d.Outcome != "allowed" {
		t.Fatalf("another account's wait: %+v", d)
	}
	now := time.Now()
	if err := r.drafts.Create(t.Context(), agentdrafts.D{ID: "drf_signed", TenantID: r.tnt, AgentID: "refund-agent", Version: "v2",
		Status: agentdrafts.Claimed, WaitsForStart: true, CreatedAt: now, ExpiresAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	if _, d := r2.call(t, agent, "tc-lost", 1000, ""); d.Outcome != "blocked" || !slices.Contains(d.Reasons, "waits_for_start") {
		t.Fatalf("its record is gone: %+v", d)
	}
	if started, err := store.Start(t.Context(), r.tnt, "refund-agent", "alice", now); err != nil || !started {
		t.Fatalf("its person can't start it: %v %v", started, err)
	}
	if _, d := r2.call(t, agent, "tc-started", 1000, ""); d.Outcome != "allowed" {
		t.Errorf("started: %+v", d)
	}
}

// Invariant: with no plan KIFF lets through only a look it vouches for: a waiting taf's practice read, and Coach's own read
// Category: money and sends
// Attack: a taf that was started says its read is practice; a waiting taf or Coach sends something; a read says nothing of practice
// Refused: each, plan_not_started or, while it waits, waits_for_start; the two looks go on to their Cards
func TestBeforeAPlanOnlyALookGoesThrough(t *testing.T) {
	store := starts.NewMemoryStore()
	limits := &stubMeterLimits{reason: "plan_not_started"}
	r := newSentTrialRig(t, handlers.WithProposalsStarts(store), handlers.WithProposalsMeterLimits(limits))
	taf, coach := gatewayKey("refund-agent", ""), gatewayKey("refund-agent", "")
	coach.AgentID, coach.Roles = auth.SetupAgentID, []string{auth.RoleSetupReader}
	try := func(name string, id auth.Identity, class, practice, reason string) {
		t.Helper()
		d := r.practice(t, id, "tc-"+name, 1000, class, practice)
		if got := slices.Contains(d.Reasons, "plan_not_started") || slices.Contains(d.Reasons, "waits_for_start"); got != (reason != "") || reason != "" && !slices.Contains(d.Reasons, reason) {
			t.Errorf("%s: %+v, want %q", name, d, reason)
		}
	}
	try("a taf at work says practice", taf, "read", "matched", "plan_not_started")
	if err := store.Wait(t.Context(), r.tnt, "refund-agent", time.Now()); err != nil {
		t.Fatal(err)
	}
	try("a waiting taf looks", taf, "read", "matched", "")
	try("a waiting taf sends", taf, "write", "matched", "waits_for_start")
	try("Coach looks", coach, "read", "", "")
	try("Coach sends", coach, "write", "", "plan_not_started")
	if _, err := store.Start(t.Context(), r.tnt, "refund-agent", "alice", time.Now()); err != nil {
		t.Fatal(err)
	}
	try("started, and still says practice", taf, "read", "matched", "plan_not_started")
}
