package mandate_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a change that only takes Cards away ends every one it names or none, and is never told done while they stand
// Category: authority
// Attack: its owner takes a permission away, nothing else is issued with it, and the store answers done with the Card in force;
// or one of the Cards changed since they read it, and the others end
// Refused: ending with nothing to issue is EndAll's alone; over another revision, or a Card that isn't there, none ends
func endsTogether(t *testing.T, store interface {
	Issue(ctx context.Context, m mandate.Mandate, by string) error
	IssueAll(ctx context.Context, ms []mandate.Mandate, by string, expect map[string]int64, retire []string, at time.Time) error
	EndAll(ctx context.Context, tenantID string, ids []string, expect map[string]int64, at time.Time) error
	List(ctx context.Context, tenantID string) ([]mandate.Mandate, error)
}, tenant string) {
	t.Helper()
	ctx, now := context.Background(), base
	for _, id := range []string{"card-1", "card-2", "card-3"} {
		if err := store.Issue(ctx, pgHomeCard(tenant, id, 50000, 100000), "owner"); err != nil {
			t.Fatal(err)
		}
	}
	active := func() int {
		n := 0
		ms, err := store.List(ctx, tenant)
		if err != nil {
			t.Fatal(err)
		}
		for _, m := range ms {
			if m.Active(now.Add(time.Second)) {
				n++
			}
		}
		return n
	}
	for name, err := range map[string]error{
		"issued with nothing":  store.IssueAll(ctx, nil, "owner", nil, []string{"card-1"}, now),
		"over another version": store.EndAll(ctx, tenant, []string{"card-1", "card-2"}, map[string]int64{"card-1": 1, "card-2": 7}, now),
		"one that isn't there": store.EndAll(ctx, tenant, []string{"card-1", "gone"}, nil, now),
		"another account's":    store.EndAll(ctx, tenant+"-other", []string{"card-1"}, nil, now),
	} {
		if err == nil || active() != 3 {
			t.Errorf("%s: %v, %d in force; want it refused and all three standing", name, err, active())
		}
	}
	if err := store.IssueAll(ctx, nil, "owner", nil, []string{"card-1"}, now); !errors.Is(err, mandate.ErrNothingIssued) {
		t.Errorf("nothing to issue: %v", err)
	}
	if err := store.EndAll(ctx, tenant, []string{"card-1", "card-2"}, map[string]int64{"card-1": 1, "card-2": 1}, now); err != nil || active() != 1 {
		t.Errorf("two ended: %v, %d in force, want 1", err, active())
	}
}

func TestCardsEndTogetherInMemory(t *testing.T) { endsTogether(t, mandate.NewMemoryStore(), "t-end") }

func TestPostgres_CardsEndTogether(t *testing.T) {
	pool := requirePostgres(t)
	seedTenant(t, pool, "t-end")
	endsTogether(t, mandate.NewPostgresStore(pool), "t-end")
}
