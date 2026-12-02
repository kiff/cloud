package switches

import (
	"context"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// The switches' table keeps each switch's last change; a switch never changed
// reads on, and an unknown one can't be set.
func TestPostgresSwitchesKeepTheLastChange(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("set " + testdb.EnvVar + " to run Postgres tests")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE cloud_meta.switches`); err != nil {
		t.Fatal(err)
	}
	s := PostgresStore{Pool: pool}
	at := time.Date(2026, 11, 30, 19, 0, 0, 0, time.UTC)
	for _, on := range []bool{false, true, false} {
		if err := s.Set(ctx, Switch{Name: HostedBrowser, On: on, Reason: "test", ChangedBy: "ops-1", ChangedAt: at}); err != nil {
			t.Fatal(err)
		}
	}
	all, err := s.All(ctx)
	if err != nil || len(all) != len(Known) {
		t.Fatalf("%v %v", all, err)
	}
	for _, sw := range all {
		if want := sw.Name != HostedBrowser && !StartsOff[sw.Name]; sw.On != want {
			t.Fatalf("%s on=%v", sw.Name, sw.On)
		}
	}
	if err := s.Set(ctx, Switch{Name: "nope", On: false}); err != ErrUnknown {
		t.Fatalf("unknown: %v", err)
	}
}
