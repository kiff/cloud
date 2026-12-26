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
	exercise(t, starts.NewPostgresStore(pool, signed{}), tid)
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
		w, k, err := s.Waits(ctx, tid, "rae")
		if err != nil || w != waits || k != known {
			t.Fatalf("%s: waits %v, known %v (%v); want %v, %v", when, w, k, err, waits, known)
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
	if w, k, err := s.Waits(ctx, tid+"-other", "rae"); err != nil || w || k {
		t.Fatalf("one account's wait answered for another's: %v %v %v", w, k, err)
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

// signed answers whether a draft was signed to wait, or that it can't be read.
type signed struct {
	waits bool
	err   error
}

func (s signed) SignedToWait(context.Context, string, string) (bool, error) { return s.waits, s.err }

// Invariant: an agent with no record is said to run only when its drafts were read and say so
// Category: authority
// Attack: the drafts can't be read, so a taf whose record is lost is taken for one never made to wait, and runs
// Refused: the error is answered, to the read and to a start; with its drafts read, a lost record waits
func TestAWaitWhoseDraftsCantBeReadIsNoAnswer(t *testing.T) {
	ctx, at := t.Context(), time.Date(2026, 12, 22, 12, 0, 0, 0, time.UTC)
	down := starts.Checked(starts.NewMemoryStore(), signed{err: errors.New("down")})
	if waits, known, err := down.Waits(ctx, "t1", "rae"); err == nil {
		t.Errorf("read as waits %v, known %v, with no error", waits, known)
	}
	if started, err := down.Start(ctx, "t1", "rae", "alice", at); err == nil || started {
		t.Errorf("started %v, %v", started, err)
	}
	lost := starts.Checked(starts.NewMemoryStore(), signed{waits: true})
	if waits, known, err := lost.Waits(ctx, "t1", "rae"); err != nil || !waits || !known {
		t.Errorf("a lost record: %v %v %v", waits, known, err)
	}
}
