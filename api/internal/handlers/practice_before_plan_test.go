package handlers

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/starts"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: with no plan, a taf's run starts only while KIFF's own record says it waits for its person's Start, inside the one
// free sum with Coach's, and what it costs comes out of that sum
// Category: money and sends
// Attack: a taf that was started, or never waited, says its run is practice to work with no plan; a wait that can't be read lets
// one through; practising is free however much of it there is
// Refused: no_plan for the first two and an error for the third; past the sum, no_plan for the waiting taf and Coach alike
func TestWithNoPlanOnlyAWaitingTafPractises(t *testing.T) {
	store := starts.NewMemoryStore()
	r := newCreditsRigOn(t, map[string]any{})
	r.h.WithStarts(store)
	taf := r.taf("agt-refunds")
	refused := func(when string) {
		t.Helper()
		if code, out := r.allowance(taf); code != http.StatusOK || out["allowed"] != false || out["why"] != meter.WhyNoPlan || out["left_micro_usd"] != nil {
			t.Errorf("%s: %d %v", when, code, out)
		}
	}
	refused("a taf that never waited")
	if err := store.Wait(t.Context(), r.id, "agt-refunds", time.Now()); err != nil {
		t.Fatal(err)
	}
	r.ledger.noPlanSpent = meter.NoPlanMicroUSD - 40_000
	if code, out := r.allowance(taf); code != http.StatusOK || out["allowed"] != true || out["left_micro_usd"] != float64(40_000) || out["last"] != true {
		t.Errorf("a taf that waits, 0.04 dollars left: %d %v", code, out)
	}
	if _, out := r.allowance(r.setup()); out["allowed"] != true || out["left_micro_usd"] != float64(40_000) {
		t.Errorf("Coach, out of the same sum: %v", out)
	}
	// A run with no name can't be held for, so it isn't told it may start: neither a taf's nor Coach's.
	for who, id := range map[string]auth.Identity{"a taf that waits": taf, "Coach": r.setup()} {
		if code, out := r.allowanceFor(id, ""); code != http.StatusBadRequest || out["allowed"] != nil || out["left_micro_usd"] != nil {
			t.Errorf("%s, its run not named: %d %v", who, code, out)
		}
	}
	if code, _ := r.allowanceFor(taf, "?run=a%20b"); code != http.StatusBadRequest {
		t.Errorf("a run that is no run's id: %d", code)
	}
	if rr := serve(r.mux, taf, http.MethodPut, "/v1/me/runs/p1/usage", aRun, nil); rr.Code != http.StatusNoContent {
		t.Fatalf("its run: %d %s", rr.Code, rr.Body)
	}
	if e := r.ledger.kept["p1"]; !e.NoPlan || !e.Waits || e.Counted || e.Free != meter.FreeTrial {
		t.Errorf("its run is kept as %+v, want practice, free, in the no-plan sum", e)
	}
	r.ledger.noPlanSpent = meter.NoPlanMicroUSD
	refused("past the sum")

	r.ledger.noPlanSpent, r.ledger.noPlanGoing = 0, meter.NoPlanMicroUSD
	refused("held by runs still going")
	if _, out := r.allowance(taf); out["running"] != true {
		t.Errorf("refused only for runs still going, it doesn't say so: %v", out)
	}
	r.ledger.noPlanGoing, r.ledger.noPlanErr = 0, context.DeadlineExceeded
	if code, out := r.allowance(taf); code != http.StatusInternalServerError {
		t.Errorf("the sum can't be read: %d %v", code, out)
	}
	r.ledger.noPlanErr = nil
	if _, out := r.allowance(taf); out["left_micro_usd"] != float64(meter.NoPlanRunMicroUSD) || out["last"] != false || out["running"] != nil {
		t.Errorf("nothing used yet, one run's ceiling: %v", out)
	}
	if _, out := r.allowance(r.setup()); out["left_micro_usd"] != float64(meter.NoPlanMicroUSD-meter.NoPlanRunMicroUSD) {
		t.Errorf("Coach, making a first taf: %v, want all but one practice run", out)
	}
	if _, err := store.Start(t.Context(), r.id, "agt-refunds", "alice", time.Now()); err != nil {
		t.Fatal(err)
	}
	refused("started")

	r.h.WithStarts(downStarts{})
	if code, out := r.allowance(taf); code != http.StatusInternalServerError {
		t.Errorf("unreadable: %d %v", code, out)
	}
	if rr := serve(r.mux, taf, http.MethodPut, "/v1/me/runs/p2/usage", aRun, nil); rr.Code != http.StatusInternalServerError {
		t.Errorf("its run, unreadable: %d, want it sent again", rr.Code)
	}

	// On a plan nothing changes: a taf nobody starts can't work for nothing.
	solo := newCreditsRig(t)
	paid := starts.NewMemoryStore()
	_ = paid.Wait(t.Context(), solo.id, "agt-refunds", time.Now())
	solo.h.WithStarts(paid)
	if _, out := solo.allowance(solo.taf("agt-refunds")); out["allowed"] != true || out["left_micro_usd"] != nil {
		t.Errorf("on Solo: %v", out)
	}
	if rr := serve(solo.mux, solo.taf("agt-refunds"), http.MethodPut, "/v1/me/runs/s1/usage", aRun, nil); rr.Code != http.StatusNoContent || !solo.ledger.kept["s1"].Counted {
		t.Errorf("its run on Solo: %d, kept %+v", rr.Code, solo.ledger.kept["s1"])
	}
}

// Invariant: a look before a plan is a practice run's, of a taf KIFF read as waiting, on the gateway's word
// Category: money and sends
// Attack: a waiting taf's read that isn't practice, a wait that can't be read, a taf's own word, or a send is let through free
// Refused: each; a waiting taf's practice read and Coach's own read are looks
func TestALookBeforeAPlanIsKIFFsWord(t *testing.T) {
	store := starts.NewMemoryStore()
	if err := store.Wait(t.Context(), "t1", "rae", time.Now()); err != nil {
		t.Fatal(err)
	}
	signed := withGatewaySigned(t.Context())
	practice := withPractice(signed, "matched")
	call := func(class string) kiffproposal.ActionProposal {
		return kiffproposal.ActionProposal{ID: "p1", ActorID: "rae", Parameters: map[string]any{GatewayClassParam: class}}
	}
	coach := agentKey(auth.SetupAgentID, "")
	coach.Roles = []string{auth.RoleSetupReader}
	for name, c := range map[string]struct {
		ctx   context.Context
		id    auth.Identity
		store starts.Store
		class string
		want  bool
	}{
		"a waiting taf's practice read": {practice, agentKey("rae", ""), store, "read", true},
		"Coach's read":                  {signed, coach, store, "read", true},
		"its read that isn't practice":  {signed, agentKey("rae", ""), store, "read", false},
		"a wait that can't be read":     {practice, agentKey("rae", ""), downStarts{}, "read", false},
		"nothing keeps the waits":       {practice, agentKey("rae", ""), nil, "read", false},
		"its own word":                  {withPractice(t.Context(), "matched"), agentKey("rae", ""), store, "read", false},
		"its write":                     {practice, agentKey("rae", ""), store, "write", false},
		"Coach's write":                 {signed, coach, store, "write", false},
	} {
		if got := (&ProposalsHandler{starts: c.store}).freeLook(c.ctx, c.id, call(c.class)); got != c.want {
			t.Errorf("%s: %v, want %v", name, got, c.want)
		}
	}
}
