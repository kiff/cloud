package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

type sweepProv struct {
	store  tenant.Store
	called []string
	fail   string
}

func (p *sweepProv) Deprovision(ctx context.Context, id string) error {
	p.called = append(p.called, id)
	if id == p.fail {
		return errors.New("schema drop failed")
	}
	return p.store.SetStatus(ctx, id, tenant.StatusDeleted, nil)
}

func pendingTenant(t *testing.T, store tenant.Store, slug string, graceEnds time.Time) string {
	t.Helper()
	ctx := context.Background()
	id := tenant.NewID()
	if err := store.Create(ctx, tenant.Tenant{ID: id, Slug: slug, Status: tenant.StatusActive}); err != nil {
		t.Fatal(err)
	}
	if err := store.SetStatus(ctx, id, tenant.StatusDeletedPending, nil); err != nil {
		t.Fatal(err)
	}
	if err := store.SetMetadata(ctx, id, tenant.MetadataKeyGraceWindowEnds, graceEnds.Format(time.RFC3339)); err != nil {
		t.Fatal(err)
	}
	return id
}

// The API erases every deleted account whose grace window has ended, on its
// own, as the privacy policy promises: one inside its window is kept, an
// active one is never touched, and a scrub that fails is logged and left
// deleted_pending for the next day's sweep.
func TestSweepExpiredErasesWhatThePolicyPromises(t *testing.T) {
	ctx := context.Background()
	now := time.Now().UTC()
	store := tenant.NewMemoryStore()
	ended := pendingTenant(t, store, "ended", now.Add(-time.Hour))
	inside := pendingTenant(t, store, "inside", now.Add(24*time.Hour))
	broken := pendingTenant(t, store, "broken", now.Add(-48*time.Hour))
	if err := store.Create(ctx, tenant.Tenant{ID: tenant.NewID(), Slug: "active", Status: tenant.StatusActive}); err != nil {
		t.Fatal(err)
	}
	prov := &sweepProv{store: store, fail: broken}
	var logs bytes.Buffer
	got := sweepExpiredOnce(ctx, store, prov, nil, now, slog.New(slog.NewTextHandler(&logs, nil)))

	if got.Scrubbed != 1 || got.Failed != 1 || got.Skipped != 1 {
		t.Fatalf("summary: %+v", got)
	}
	for id, want := range map[string]tenant.Status{ended: tenant.StatusDeleted, inside: tenant.StatusDeletedPending, broken: tenant.StatusDeletedPending} {
		if tn, err := store.Get(ctx, id); err != nil || tn.Status != want {
			t.Errorf("tenant %s: %v %v, want %s", id, tn.Status, err, want)
		}
	}
	// The erased account keeps a record of when, past the logs' retention.
	if tn, _ := store.Get(ctx, ended); tn.Metadata[tenant.MetadataKeyErasedAt] != now.Format(time.RFC3339) {
		t.Errorf("erased_at: %v, want %s", tn.Metadata[tenant.MetadataKeyErasedAt], now.Format(time.RFC3339))
	}
	if tn, _ := store.Get(ctx, broken); tn.Metadata[tenant.MetadataKeyErasedAt] != nil {
		t.Errorf("a failed scrub stamped erased_at: %v", tn.Metadata[tenant.MetadataKeyErasedAt])
	}
	for _, want := range []string{"sweep: erased a deleted account", "tenant=" + ended, "sweep: a deleted account wasn't erased", "tenant=" + broken, "schema drop failed"} {
		if !strings.Contains(logs.String(), want) {
			t.Errorf("logs missing %q:\n%s", want, logs.String())
		}
	}
	if strings.Contains(logs.String(), inside) {
		t.Errorf("an account inside its window was logged:\n%s", logs.String())
	}
}

// A job that scrubs or prunes runs on one API host at a time: while another
// holds its advisory lock, onceAcross skips the run; once released, it runs.
func TestOnceAcrossRunsOnOneHost(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set")
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	other, err := pool.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := other.Exec(ctx, `SELECT pg_advisory_lock(hashtextextended('kiff.test-once', 0))`); err != nil {
		t.Fatal(err)
	}
	ran := 0
	onceAcross(ctx, turnPool{locks: pool}, "kiff.test-once", logger, func(context.Context) { ran++ })
	if ran != 0 {
		t.Fatal("ran while another host held the lock")
	}
	if _, err := other.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended('kiff.test-once', 0))`); err != nil {
		t.Fatal(err)
	}
	other.Release()
	onceAcross(ctx, turnPool{locks: pool}, "kiff.test-once", logger, func(context.Context) { ran++ })
	onceAcross(ctx, turnPool{locks: pool}, "kiff.test-once", logger, func(context.Context) { ran++ })
	if ran != 2 {
		t.Fatalf("ran %d times with the lock free, want 2 (released after each run)", ran)
	}
}

// Invariant: jobs that take their turns at the same moment never keep the connections that people's calls wait for
// Category: availability
// Attack: as many jobs as the stores' pool has connections begin in the same second; each keeps one for its turn and asks for another
// to do its work, so all of them wait for each other for good, and every call after them waits too, with the database idle
// Refused: each job does its work, and a call is answered while all of them are in their turn
func TestJobsAtOnceLeaveTheStoresTheirConnections(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set")
	}
	const size = 4 // what the stores' pool has on a small server
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = size
	stores, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer stores.Close()
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	locks, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer locks.Close()
	var inTurn, done sync.WaitGroup
	inTurn.Add(size)
	worked := make(chan error, size)
	for i := range size {
		done.Add(1)
		go func() {
			defer done.Done()
			onceAcross(ctx, turnPool{locks: locks}, fmt.Sprintf("kiff.test-at-once-%d", i), logger, func(ctx context.Context) {
				inTurn.Done()
				inTurn.Wait() // every job has its turn before one begins its work
				short, stop := context.WithTimeout(ctx, 5*time.Second)
				defer stop()
				var one int
				worked <- stores.QueryRow(short, `SELECT 1`).Scan(&one)
			})
		}()
	}
	inTurn.Wait()
	short, stop := context.WithTimeout(ctx, 5*time.Second)
	defer stop()
	if err := stores.Ping(short); err != nil {
		t.Errorf("a call beside them got no answer: %v", err)
	}
	done.Wait()
	for range size {
		if err := <-worked; err != nil {
			t.Errorf("a job got no connection for its work: %v", err)
		}
	}
}

// Invariant: a turn ends, whatever it waits for
// Category: availability
// Attack: every connection for turns is taken and none comes back, so a job waits for good; or its work asks for something that never
// comes, and it keeps its turn, and its connection, until the server is started anew
// Refused: a job with no connection gives its turn up and its next run tries again, and its work is told when to end
func TestATurnEndsWhateverItWaitsFor(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 1
	locks, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer locks.Close()
	logger := slog.New(slog.NewTextHandler(&bytes.Buffer{}, nil))
	turns := turnPool{locks: locks, wait: 200 * time.Millisecond}
	taken, err := locks.Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if tryOnceAcross(ctx, turns, "kiff.test-ends", logger, func(context.Context) { t.Error("worked with no turn") }) || ctx.Err() != nil {
		t.Fatalf("a job with no connection waited on: %v", ctx.Err())
	}
	taken.Release()
	if !tryOnceAcross(ctx, turns, "kiff.test-ends", logger, func(work context.Context) {
		time.Sleep(2 * turns.wait) // its wait's limit isn't its work's
		until, ok := work.Deadline()
		if own, _ := ctx.Deadline(); !ok || until.After(own) || work.Err() != nil {
			t.Errorf("its work ends at %v (%v), %v", until, ok, work.Err())
		}
	}) {
		t.Error("the next run got no turn")
	}
	if end, ok := func() (time.Time, bool) {
		var at time.Time
		var said bool
		tryOnceAcross(context.Background(), turns, "kiff.test-ends", logger, func(work context.Context) { at, said = work.Deadline() })
		return at, said
	}(); !ok || time.Until(end) > turnWork {
		t.Errorf("work with no end of its own: %v, %v", end, ok)
	}
}
