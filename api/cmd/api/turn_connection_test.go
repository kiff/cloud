package main

import (
	"context"
	"io"
	"log/slog"
	"strconv"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/testdb"
)

// Four background jobs begin in the same second, on a pool of four, which is what pgx makes on a machine of up to four
// processors. Each job asks the database for its own work, and so does a person's call beside them: all of them are answered.
//
// A turn that holds a connection of the pool that its job asks leaves none, and nothing ever gives one back.
func TestJobsThatBeginTogetherLeaveAConnectionForACall(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set")
	}
	cfg, err := pgxpool.ParseConfig(url)
	if err != nil {
		t.Fatal(err)
	}
	cfg.MaxConns = 4
	// Every wait below ends with this, so a pool that's taken fails the test and doesn't hang it.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	pool, err := pgxpool.NewWithConfig(ctx, cfg)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	logger := slog.New(slog.NewTextHandler(io.Discard, nil))

	const jobs = 4
	var begun, done sync.WaitGroup
	begun.Add(jobs)
	worked := make([]error, jobs)
	for i := range jobs {
		done.Add(1)
		go func() {
			defer done.Done()
			ran := false
			onceAcross(ctx, pool, "kiff.test-together-"+strconv.Itoa(i), logger, func() {
				ran = true
				begun.Done()
				begun.Wait() // all four have their turn
				worked[i] = pool.QueryRow(ctx, `SELECT 1`).Scan(new(int))
			})
			if !ran {
				t.Errorf("job %d had no turn", i)
				begun.Done()
			}
		}()
	}
	begun.Wait()
	if err := pool.QueryRow(ctx, `SELECT 1`).Scan(new(int)); err != nil {
		t.Errorf("a person's call beside %d jobs: %v", jobs, err)
	}
	done.Wait()
	for i, err := range worked {
		if err != nil {
			t.Errorf("job %d's own work: %v", i, err)
		}
	}
}
