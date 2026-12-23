package mandate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// On Postgres: an ask counted while a decision was being made survives that
// decision's save, an approved call not collected yet is still joined, and one
// collected or past its time isn't.
func TestPostgres_AskAgain(t *testing.T) {
	pool := requirePostgres(t)
	seedTenant(t, pool, "t-again")
	store := mandate.NewPostgresStore(pool)
	ctx := context.Background()
	if err := store.Issue(ctx, pgHomeCard("t-again", "card-home", 50000, 500000), "owner"); err != nil {
		t.Fatal(err)
	}
	a := mandate.NewAuthorizer(store, nil, at(base))
	hold := func(p string) string {
		t.Helper()
		d, err := a.Authorize(ctx, "t-again", p, pgRefund(150000))
		if err != nil || d.Outcome != mandate.OutcomeOwnerRequired {
			t.Fatalf("hold %s: %+v %v", p, d, err)
		}
		return d.ExceptionID
	}
	id := hold("p-1")
	if _, err := store.AskAgain(ctx, "t-again", id, "agent://someone-else", "", base); !errors.Is(err, mandate.ErrExceptionNotFound) {
		t.Fatalf("another agent: %v", err)
	}
	if _, err := store.AskAgain(ctx, "t-again", id, "agent://a", "ana", base); !errors.Is(err, mandate.ErrExceptionAskedBy) {
		t.Fatalf("a person's, of nobody's: %v", err)
	}
	for i, at := range []time.Time{base.Add(time.Minute), base.Add(2 * time.Minute)} {
		e, err := store.AskAgain(ctx, "t-again", id, "agent://a", "", at)
		if err != nil || e.Count != i+2 || !e.LastAt.Equal(at) {
			t.Fatalf("ask %d: %+v %v", i, e, err)
		}
	}
	// A save of what was read before the asks.
	hold("p-1")
	if e, _ := store.Exception(ctx, "t-again", id); e.Count != 3 || e.LastAt == nil {
		t.Fatalf("the first run's retry lost the count: %+v", e)
	}
	if _, err := store.ApproveOnce(ctx, "t-again", id, "owner@x", base.Add(3*time.Minute)); err != nil {
		t.Fatal(err)
	}
	// A yes nobody collected answers the same ask only while its question would still have waited: last month's never lets
	// this month's identical payment go unasked. The run it was given to still collects it.
	waited, err := store.Exception(ctx, "t-again", id)
	if err != nil || waited.ExpiresAt == nil {
		t.Fatalf("the question's own wait: %+v %v", waited, err)
	}
	if e, err := store.AskAgain(ctx, "t-again", id, "agent://a", "", waited.ExpiresAt.Add(-time.Second)); err != nil || e.Status != mandate.ExceptionApproved {
		t.Fatalf("approved, not collected: %+v %v", e, err)
	}
	if _, err := store.AskAgain(ctx, "t-again", id, "agent://a", "", *waited.ExpiresAt); !errors.Is(err, mandate.ErrExceptionExpired) {
		t.Fatalf("approved, past its question's wait: %v", err)
	}
	if d, err := a.Authorize(ctx, "t-again", "p-1", pgRefund(150000)); err != nil || !d.Allowed() {
		t.Fatalf("collect: %+v %v", d, err)
	}
	if _, err := store.AskAgain(ctx, "t-again", id, "agent://a", "", base.Add(time.Hour)); !errors.Is(err, mandate.ErrExceptionState) {
		t.Fatalf("sent already: %v", err)
	}
	late := hold("p-2")
	if _, err := store.AskAgain(ctx, "t-again", late, "agent://a", "", base.Add(8*24*time.Hour)); !errors.Is(err, mandate.ErrExceptionExpired) {
		t.Fatalf("past its time: %v", err)
	}
}
