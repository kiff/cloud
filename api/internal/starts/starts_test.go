package starts_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/starts"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

func TestMemoryStore(t *testing.T) { exercise(t, starts.NewMemoryStore(), "t1") }

func TestPostgresStore(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set; skipping Postgres-backed test")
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
	for range 2 { // idempotent
		if err := starts.ApplySchema(ctx, pool); err != nil {
			t.Fatal(err)
		}
	}
	const tid = "pg-starts"
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, display_name) VALUES ($1,$1,$1) ON CONFLICT (id) DO NOTHING`, tid); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM cloud_meta.tenants WHERE id = $1`, tid) })
	_, _ = pool.Exec(ctx, `DELETE FROM cloud_meta.agent_starts WHERE tenant_id = $1`, tid)
	exercise(t, starts.NewPostgresStore(pool), tid)
}

// Invariant: a taf waits only when it was made waiting, and once started it never waits again
// Category: authority
// Attack: a later draft puts a taf at work back to waiting, or another account starts it
// Refused: Wait answers ErrStarted and it keeps running; another account's start changes nothing
func exercise(t *testing.T, s starts.Store, tid string) {
	t.Helper()
	ctx, at := t.Context(), time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	is := func(when string, waits, known bool) {
		t.Helper()
		w, err := s.Waits(ctx, tid, "rae")
		k, kerr := s.Known(ctx, tid, "rae")
		if err != nil || kerr != nil || w != waits || k != known {
			t.Fatalf("%s: waits %v, known %v (%v, %v); want %v, %v", when, w, k, err, kerr, waits, known)
		}
	}
	is("never made waiting", false, false)
	if started, err := s.Start(ctx, tid, "rae", "alice", at); err != nil || started {
		t.Fatalf("starting one that doesn't wait: %v %v", started, err)
	}
	for range 2 {
		if err := s.Wait(ctx, tid, "rae", at); err != nil {
			t.Fatal(err)
		}
		is("made waiting", true, true)
	}
	if started, err := s.Start(ctx, tid+"-other", "rae", "mallory", at); err != nil || started {
		t.Fatalf("another account's start: %v %v", started, err)
	}
	is("after another account's start", true, true)
	if started, err := s.Start(ctx, tid, "rae", "alice", at); err != nil || !started {
		t.Fatalf("its person's start: %v %v", started, err)
	}
	if err := s.Wait(ctx, tid, "rae", at); !errors.Is(err, starts.ErrStarted) {
		t.Fatalf("made to wait again: %v", err)
	}
	is("started", false, true)
}
