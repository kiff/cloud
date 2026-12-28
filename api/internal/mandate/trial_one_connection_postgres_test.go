package mandate_test

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/testdb"
)

// Invariant: a Card tried on a practice run is read on the connection that holds the run's lock
// Category: availability
// Attack: as many practice runs as the pool has connections try a Card at once: each keeps its lock's connection and asks for another
// to read what the Card has used, so all of them, and every call after them, wait
// Refused: a try is answered on a pool of one connection, its real use counted, and so is the next one of the same run
func TestATrialIsReadOnOneConnection(t *testing.T) {
	pool := requirePostgres(t)
	seedTenant(t, pool, "t-one-trial")
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	store := mandate.NewPostgresStore(pool)
	if err := store.Issue(ctx, pgHomeCard("t-one-trial", "card-home", 50000, 100000), "owner"); err != nil {
		t.Fatal(err)
	}
	if d, err := mandate.NewAuthorizer(store, nil, at(base)).Authorize(ctx, "t-one-trial", "p-real", pgRefund(30000)); err != nil || d.Outcome != mandate.OutcomeWithinLimit {
		t.Fatalf("a real one: %+v %v", d, err)
	}
	cfg, err := pgxpool.ParseConfig(testdb.URL(t))
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	one, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer one.Close()
	a := mandate.NewAuthorizer(mandate.NewPostgresStore(one), nil, at(base.Add(time.Minute)))
	for i, want := range []mandate.Outcome{mandate.OutcomeWithinLimit, mandate.OutcomeOwnerRequired} { // 300 of 1000 used, then 700
		short, stop := context.WithTimeout(ctx, 4*time.Second)
		d, err := a.Trial(short, "t-one-trial", "run-1", pgRefund(40000))
		stop()
		if err != nil || d.Outcome != want {
			t.Errorf("try %d: %+v %v, want %v", i+1, d, err, want)
		}
	}
}
