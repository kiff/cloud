package main

import (
	"context"
	"io"
	"log/slog"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/switches"
	"github.com/kiff/cloud/api/internal/testdb"
)

// When the switches' table can't be set up at boot, the switch store fails
// every read instead of being absent: every switch reads off, so purchases
// are paused, never served unguarded with only a log line.
// Category: authority
// Attack: the switches' schema fails to apply at startup, hoping purchases then run with no kill switch at all
func TestAFailedSwitchSetupPausesRatherThanUnguards(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("set " + testdb.EnvVar + " to run Postgres tests")
	}
	pool, err := pgxpool.New(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	pool.Close() // every query now fails, the schema's included
	deps := routerDeps{pool: pool, logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	sw := switchStore(deps)
	if sw == nil {
		t.Fatal("a failed setup left no switch store: purchases would run unguarded")
	}
	if _, ok := sw.(switches.Failing); !ok {
		t.Fatalf("store %T", sw)
	}
	r := &switches.Reader{Store: sw}
	for _, n := range switches.Known {
		if r.On(context.Background(), n) {
			t.Fatalf("%s reads on with the switches' table unset", n)
		}
	}
	if switchStore(routerDeps{logger: deps.logger}) != nil {
		t.Fatal("no pool, no switches")
	}
}
