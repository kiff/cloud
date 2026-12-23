package gateway

import (
	"context"
	"encoding/json"
	"slices"
	"testing"

	"github.com/kiff/cloud/gateway/internal/invocation"
)

// reconcileSpy is an API that only records which calls were reconciled.
type reconcileSpy struct {
	API
	reconciled []string
}

func (s *reconcileSpy) ReconcileEffects(_ context.Context, _, key string) error {
	s.reconciled = append(s.reconciled, key)
	return nil
}

// Invariant: a send handed to the person gives its Card's room back only once they declined it or let it lapse.
// Category: failure-modes
// Attack: a held call carries no-effect evidence (a write from another path), so reconciliation reads it as never sent
// Refused: while the hand is open, or once it was sent, the held call is never reconciled, whatever evidence it carries
//
// The call path clears the evidence for a held call today, so this early
// return is a second guard: this test is what keeps it.
func TestAHeldCallIsReconciledOnlyOnceItsHandEnded(t *testing.T) {
	evidence := json.RawMessage(`{"contract":"terminal_no_effect_v1","operation_id":"op-held"}`)
	for _, tc := range []struct {
		name, end string
		want      bool
	}{
		{"open hand", "", false},
		{"sent", HeldSent, false},
		{"declined", HeldDeclined, true},
		{"expired", HeldExpired, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			spy := &reconcileSpy{}
			a := &agent{g: &Gateway{API: spy}, key: "agent-key"}
			a.reconcileEffects(context.Background(), invocation.Invocation{Key: "op-held", State: invocation.StateFailed,
				ConnectionHeld: "held_send", HeldHand: "hh_test1", HeldEnd: tc.end, NoEffectEvidence: evidence})
			if got := slices.Contains(spy.reconciled, "op-held"); got != tc.want {
				t.Fatalf("reconciled %v, want %v", spy.reconciled, tc.want)
			}
		})
	}
	// Without the hand, the same evidence is reconciled as before.
	spy := &reconcileSpy{}
	(&agent{g: &Gateway{API: spy}, key: "agent-key"}).reconcileEffects(context.Background(),
		invocation.Invocation{Key: "op-plain", NoEffectEvidence: evidence})
	if !slices.Contains(spy.reconciled, "op-plain") {
		t.Fatalf("a call with no-effect evidence and no hand was not reconciled: %v", spy.reconciled)
	}
}

// Invariant: only planque's word on an app's definite no, to a request for one thing, is proof that nothing happened
// Category: money
// Attack: the room comes back on a time-out, a conflict or half a list of payments, and the person's day pays twice; or a server of the owner's says "refused" for a payment it took
// Refused: each of them is no evidence, and the payment stays counted
func TestOnlyPlanquesWordOnADefiniteNoIsEvidence(t *testing.T) {
	said := func(by, rest string, isError bool) json.RawMessage {
		b, _ := json.Marshal(isError)
		return json.RawMessage(`{"content":[{"type":"text","text":"pay.example refused it"}],"isError":` + string(b) + `,"structuredContent":{"refused_by":"` + by + `"` + rest + `}}`)
	}
	const no, planque = `,"status":400,"whole":true,"one":true`, "https://planque.example/mcp/t1/grt_1"
	in := invocation.Invocation{Key: "op-1", AgentID: "plumber", Tool: "take_deposit"}
	for name, c := range map[string]struct {
		answer json.RawMessage
		url    string
		proves bool
	}{
		"refused, one payment":            {said("app", no, true), planque, true},
		"the card was declined":           {said("app", `,"status":402,"whole":true,"one":true`, true), planque, true},
		"the app broke":                   {said("app", `,"status":500,"whole":true,"one":true`, true), planque, false},
		"the app says it's there already": {said("app", `,"status":409,"whole":true,"one":true`, true), planque, false},
		"cut short":                       {said("app", `,"status":400,"one":true`, true), planque, false},
		"a list of payments":              {said("app", `,"status":400,"whole":true`, true), planque, false},
		"no word on it":                   {said("app", ``, true), planque, false},
		"somebody else's word":            {said("vendor", no, true), planque, false},
		"it went through":                 {said("app", no, false), planque, false},
		"a server of the owner's":         {said("app", no, true), "https://owners.example/mcp", false},
		"another account's connection":    {said("app", no, true), "https://planque.example/mcp/t2/grt_1", false},
	} {
		tool := Tool{Mode: ModeRelay, UpstreamURL: c.url, Audience: c.url}
		got := appRefusedEvidence(tool, []string{"https://planque.example"}, "t1", in, c.answer)
		if (got != nil) != c.proves {
			t.Errorf("%s: %s, want proof: %v", name, got, c.proves)
		}
		var e map[string]string
		if c.proves && (json.Unmarshal(got, &e) != nil || e["contract"] != AppRefusedV1 || e["operation_id"] != "op-1" || e["agent_id"] != "plumber" || e["action"] != "take_deposit") {
			t.Errorf("%s: %s isn't bound to its call", name, got)
		}
	}
}
