package mandate_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/contract"
)

func TestAChangeLikeALostOneWaitsForItsPerson(t *testing.T) {
	t.Run("memory", func(t *testing.T) { waitsOnALostCall(t, mandate.NewMemoryStore()) })
	t.Run("postgres", func(t *testing.T) {
		pool := requirePostgres(t)
		seedTenant(t, pool, "t-lost")
		waitsOnALostCall(t, mandate.NewPostgresStore(pool))
	})
}

// A call like one whose answer was lost waits whatever its Cards would say of it, and what its person answers of the first
// decides it: done already, or decided by its Cards as any call, waiving nothing of theirs. No answer sends nothing.
func waitsOnALostCall(t *testing.T, store mandate.Store) {
	const tn = "t-lost"
	ctx := context.Background()
	stops := pgHomeCard(tn, "card-stops", 50000, 500000)
	stops.OnExceed, stops.Subject = mandate.OnExceedRefuse, "agent://stops"
	for _, m := range []mandate.Mandate{pgHomeCard(tn, "card-asks", 50000, 500000), stops} {
		if err := store.Issue(ctx, m, "owner"); err != nil {
			t.Fatal(err)
		}
	}
	now := base
	a := mandate.NewAuthorizer(store, nil, func() time.Time { return now })
	ask := func(agent, proposal, lost string, cents int64) mandate.Decision {
		t.Helper()
		req := pgRefund(cents)
		req.Subject, req.LostBefore = agent, lost
		d, err := a.Authorize(ctx, tn, proposal, req)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	const asks, refuses = "agent://a", "agent://stops"
	waits := func(d mandate.Decision) {
		t.Helper()
		e, err := store.Exception(ctx, tn, d.ExceptionID)
		if err != nil || d.Outcome != mandate.OutcomeOwnerRequired || !e.WaitsOnLost() || len(d.Breaches) != 1 || d.Breaches[0].OwnerAsk != contract.OwnerAskAnswerLost {
			t.Fatalf("doesn't wait: %+v %v", d, err)
		}
	}
	drawn := func(proposal string) bool {
		t.Helper()
		ds, err := store.ProposalDraws(ctx, tn, proposal)
		if err != nil {
			t.Fatal(err)
		}
		return len(ds) > 0
	}

	// Within its Card, on one that asks past its limits and on one that refuses: it waits, and draws nothing.
	for _, agent := range []string{asks, refuses} {
		p := "no-" + agent
		waits(ask(agent, p, "lost-"+agent, 1000))
		waits(ask(agent, p, "lost-"+agent, 1000))
		// Another call's answer isn't this one's.
		if es, err := store.AnswerLost(ctx, tn, "another", false, "ana", now); err != nil || len(es) != 0 {
			t.Fatalf("answered by another call: %+v %v", es, err)
		}
		if drawn(p) {
			t.Fatal("it drew on its Card while it waits")
		}
		// No: its Card decides it, once.
		es, err := store.AnswerLost(ctx, tn, "lost-"+agent, false, "ana", now)
		if err != nil || len(es) != 1 || es[0].Status != mandate.ExceptionChanged {
			t.Fatalf("no: %+v %v", es, err)
		}
		if d := ask(agent, p, "", 1000); !d.Allowed() || !drawn(p) {
			t.Fatalf("after a no: %+v", d)
		}
		if d := ask(agent, p, "", 1000); d.Allowed() && d.Consumed {
			t.Fatalf("sent twice after a no: %+v", d)
		}
	}

	// Yes: it's done, so this one ends, and says so.
	waits(ask(asks, "yes", "lost-1", 1000))
	if _, err := store.AnswerLost(ctx, tn, "lost-1", true, "ana", now); err != nil {
		t.Fatal(err)
	}
	if d := ask(asks, "yes", "", 1000); d.Outcome != mandate.OutcomeOwnerRejected || d.Refusal == nil || d.Refusal.Note != mandate.NoteDoneBefore || drawn("yes") {
		t.Fatalf("after a yes: %+v", d)
	}

	// Past its Card's limit: a No opens the Card's own question, and never the call.
	waits(ask(asks, "over", "lost-2", 90000))
	if _, err := store.AnswerLost(ctx, tn, "lost-2", false, "ana", now); err != nil {
		t.Fatal(err)
	}
	if d := ask(asks, "over", "", 90000); d.Outcome != mandate.OutcomeOwnerRequired || d.Breaches[0].OwnerAsk != "" {
		t.Fatalf("over its limit after a no: %+v", d)
	}
	// What a Card refuses is refused, and asks nobody about the first.
	if d := ask(refuses, "past", "lost-3", 90000); d.Allowed() || d.Outcome == mandate.OutcomeOwnerRequired {
		t.Fatalf("past a Card that refuses: %+v", d)
	}

	// An approval it already had isn't used while the first isn't known.
	held := ask(asks, "approved", "", 90000)
	if _, err := store.ApproveOnce(ctx, tn, held.ExceptionID, "ana", now); err != nil {
		t.Fatal(err)
	}
	waits(ask(asks, "approved", "lost-4", 90000))
	if drawn("approved") {
		t.Fatal("an approval was used on a guess")
	}

	// Known on another way: its Card decides it.
	waits(ask(asks, "found", "lost-5", 1000))
	if d := ask(asks, "found", "", 1000); !d.Allowed() {
		t.Fatalf("once it's known: %+v", d)
	}

	// And past its limit, its Card's own question begins then, with its whole wait.
	waits(ask(asks, "found-over", "lost-8", 90000))
	now = now.Add(5 * time.Minute)
	own := ask(asks, "found-over", "", 90000)
	if e, err := store.Exception(ctx, tn, own.ExceptionID); err != nil || own.Outcome != mandate.OutcomeOwnerRequired || e.WaitsOnLost() || !e.CreatedAt.Equal(now) {
		t.Fatalf("once it's known, past its limit: %+v %+v %v", own, e, err)
	}

	// Nobody answers: it ends unsent, and a late answer sends nothing.
	d := ask(asks, "silent", "lost-6", 1000)
	waits(d)
	e, _ := store.Exception(ctx, tn, d.ExceptionID)
	now = e.ExpiresAt.Add(time.Second)
	if es, err := store.AnswerLost(ctx, tn, "lost-6", false, "ana", now); err != nil || len(es) != 0 {
		t.Fatalf("a late answer: %+v %v", es, err)
	}
	if d := ask(asks, "silent", "", 1000); d.Outcome != mandate.OutcomeOwnerExpired || drawn("silent") {
		t.Fatalf("nobody answered: %+v", d)
	}

	// What asks nobody never waits: a case's own read, a trial, what's only observed.
	for name, set := range map[string]func(*mandate.Request){"a case's read": func(r *mandate.Request) { r.CaseRead = true },
		"observed": func(r *mandate.Request) { r.Observe = true }, "a practice run's": func(r *mandate.Request) { r.AsksNoOne = true }} {
		req := pgRefund(1000)
		req.Subject, req.LostBefore = asks, "lost-7"
		set(&req)
		if d, err := a.Authorize(ctx, tn, "free-"+name, req); err != nil || !d.Allowed() {
			t.Fatalf("%s: %+v %v", name, d, err)
		}
	}
}
