package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: another run's identical call joins a question only when it's the same person's (or nobody's, both), and still open. Joining counts the ask, tells nobody a second time, and moves neither the answer nor when it ends.
// Category: authority
// Attack: Bo's run joins the call Ana's run asked for, so Bo's is answered through hers; a grant that's forged, or another agent's key, joins it; a question already refused is joined
// Refused: 409 for each (404 for another agent's), and the question stays as it was
func TestOnlyTheSamePersonsRunJoinsAQuestion(t *testing.T) {
	r := newGrantRig(t)
	ctx := context.Background()
	h := handlers.NewMandatesHandler(r.store, nil, handlers.WithMandatesRunGrants(r.rg), handlers.WithMandatesAlerts(r.alerts))
	mux := http.NewServeMux()
	h.Register(mux)
	as := func(id auth.Identity) http.Handler {
		id.Tenant = r.tnt
		return withFakeIdentity(mux, id)
	}
	ana := r.grant(t, "refund-agent", "ana")
	if code, d := r.decide(t, agentKey, "call-ana", 6000, ana); code != http.StatusOK || d.Outcome != "owner_required" {
		t.Fatalf("held: %d %+v", code, d)
	}
	held, err := r.store.Exceptions(ctx, r.tnt, mandate.ExceptionHeld)
	if err != nil || len(held) != 1 {
		t.Fatalf("%v %v", held, err)
	}
	was, told := held[0], len(r.alerts.got)
	again := func(id string, grant string, agent string) int {
		who := agentKey
		who.AgentID = agent
		return drivePost(t, as(who), "/v1/me/holds/"+id+"/again", map[string]any{"run_grant": grant}).Code
	}
	for name, c := range map[string]struct {
		grant, agent string
		code         int
	}{
		"nobody's run":    {"", "refund-agent", http.StatusConflict},
		"somebody else's": {r.grant(t, "refund-agent", "bo"), "refund-agent", http.StatusConflict},
		"a forged grant":  {forged(ana), "refund-agent", http.StatusConflict},
		"another agent's": {"", "payouts", http.StatusNotFound},
	} {
		if code := again(was.ID, c.grant, c.agent); code != c.code {
			t.Errorf("%s: %d, want %d", name, code, c.code)
		}
	}
	if e, _ := r.store.Exception(ctx, r.tnt, was.ID); e.Count != 0 || e.LastAt != nil {
		t.Fatalf("a refused ask counted: %+v", e)
	}
	if code := again(was.ID, r.grant(t, "refund-agent", "ana"), "refund-agent"); code != http.StatusOK {
		t.Fatalf("Ana's next run: %d", code)
	}
	e, _ := r.store.Exception(ctx, r.tnt, was.ID)
	if e.Count != 2 || e.LastAt == nil || e.Status != mandate.ExceptionHeld || !e.ExpiresAt.Equal(*was.ExpiresAt) || len(r.alerts.got) != told {
		t.Fatalf("asked again: %+v, told %d times more", e, len(r.alerts.got)-told)
	}
	// The first run's own retry keeps the count.
	if _, d := r.decide(t, agentKey, "call-ana", 6000, ana); d.Outcome != "owner_required" {
		t.Fatalf("the first run's retry: %+v", d)
	}
	if e, _ = r.store.Exception(ctx, r.tnt, was.ID); e.Count != 2 {
		t.Fatalf("its retry lost the count: %+v", e)
	}
	// Its person reads it, where they read why it waits.
	rec := httptest.NewRecorder()
	as(auth.Identity{Subject: "ada", Method: auth.MethodSession, MemberRole: membership.RoleAdmin}).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/v1/me/card-exceptions?status=held", nil))
	var list struct {
		Exceptions []struct {
			Count  int        `json:"count"`
			LastAt *time.Time `json:"last_at"`
			Reason string     `json:"reason_text"`
		} `json:"exceptions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &list); err != nil || len(list.Exceptions) != 1 || list.Exceptions[0].Count != 2 ||
		list.Exceptions[0].LastAt == nil || !strings.HasSuffix(list.Exceptions[0].Reason, " · "+words.Of(words.EN).HeldAskedAgain()) {
		t.Fatalf("shown: %d %s", rec.Code, rec.Body.String())
	}
	// Once answered it's over.
	if _, err := r.store.Reject(ctx, r.tnt, was.ID, "ada", time.Now(), mandate.Refusal{}); err != nil {
		t.Fatal(err)
	}
	if code := again(was.ID, r.grant(t, "refund-agent", "ana"), "refund-agent"); code != http.StatusConflict {
		t.Fatalf("after a no: %d", code)
	}
}
