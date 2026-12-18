package mandate_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// IssueChange issues a change only over the revision it was made from, and
// only to a Card still changeable, both read under the Card's lock: of two
// changes made from one revision, exactly one is issued.
func TestPostgres_IssueChangeIsOneWinnerUnderTheLock(t *testing.T) {
	pool := requirePostgres(t)
	seedTenant(t, pool, "t-change")
	store := mandate.NewPostgresStore(pool)
	ctx := context.Background()
	now := base
	if err := store.IssueChange(ctx, pgHomeCard("t-change", "card-1", 50000, 100000), "owner", 0, now, nil); err != nil {
		t.Fatalf("a new Card from revision 0: %v", err)
	}
	if err := store.IssueChange(ctx, pgHomeCard("t-change", "card-1", 1, 1), "owner", 0, now, nil); !errors.Is(err, mandate.ErrCardRevised) {
		t.Fatalf("a new Card under an id already taken: %v", err)
	}
	ms, _ := store.List(ctx, "t-change")
	if len(ms) != 1 || ms[0].Revision != 1 {
		t.Fatalf("the list must serve the Card's revision: %+v", ms)
	}

	var wg sync.WaitGroup
	errs := make([]error, 2)
	for i := range errs {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs[i] = store.IssueChange(ctx, pgHomeCard("t-change", "card-1", int64(60000+i), 100000), "owner", 1, now, nil)
		}(i)
	}
	wg.Wait()
	won, lost := 0, 0
	for _, err := range errs {
		switch {
		case err == nil:
			won++
		case errors.Is(err, mandate.ErrCardRevised):
			lost++
		default:
			t.Fatalf("a racing change: %v", err)
		}
	}
	if won != 1 || lost != 1 {
		t.Fatalf("two changes from revision 1: %d issued, %d refused; want exactly one each", won, lost)
	}
	if revs, _ := store.Revisions(ctx, "t-change", "card-1"); len(revs) != 2 {
		t.Fatalf("revisions = %d, want 2", len(revs))
	}

	// A revoke writes no revision: the Card is still at 2, and refused as
	// not changeable, with nothing written.
	if err := store.Revoke(ctx, "t-change", "card-1", now.Add(-time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := store.IssueChange(ctx, pgHomeCard("t-change", "card-1", 1, 1), "owner", 2, now, nil); !errors.Is(err, mandate.ErrCardNotChangeable) {
		t.Fatalf("a change to a revoked Card: %v", err)
	}
	if revs, _ := store.Revisions(ctx, "t-change", "card-1"); len(revs) != 2 {
		t.Fatalf("a refused change wrote a revision: %d", len(revs))
	}
}

// A change keeps the Card's start when the body leaves it out, and a revoke
// set for later: a change never starts a Card early or cancels a revoke.
func TestPostgres_IssueChangeKeepsTheStartAndAScheduledRevoke(t *testing.T) {
	pool := requirePostgres(t)
	seedTenant(t, pool, "t-change-2")
	store := mandate.NewPostgresStore(pool)
	ctx := context.Background()
	now := base
	starts, revokes := now.Add(48*time.Hour), now.Add(96*time.Hour)
	c := pgHomeCard("t-change-2", "card-1", 50000, 100000)
	c.ValidFrom = starts
	if err := store.IssueChange(ctx, c, "owner", 0, now, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.Revoke(ctx, "t-change-2", "card-1", revokes); err != nil {
		t.Fatal(err)
	}
	changed := pgHomeCard("t-change-2", "card-1", 40000, 100000)
	changed.ValidFrom = time.Time{} // the body leaves the start out
	if err := store.IssueChange(ctx, changed, "owner", 1, now, nil); err != nil {
		t.Fatalf("a change to a Card that starts later, revoked for later: %v", err)
	}
	ms, _ := store.List(ctx, "t-change-2")
	if len(ms) != 1 || !ms[0].ValidFrom.Equal(starts) {
		t.Fatalf("the change moved the start: %+v", ms[0].ValidFrom)
	}
	if ms[0].RevokedAt == nil || !ms[0].RevokedAt.Equal(revokes) {
		t.Fatalf("the change cancelled the revoke set for later: %v", ms[0].RevokedAt)
	}
}
