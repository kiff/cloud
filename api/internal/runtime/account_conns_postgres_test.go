package runtime

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/testdb"
)

// Invariant: the accounts' own pools never have more connections together than they may, and an account that rests keeps none from
// one that works
// Category: availability
// Attack: one account after another does something, and each keeps its connections, until the database has none left for anybody; or
// all are at work and the next one waits for good
// Refused: with two for all of them, five accounts in a row are each answered and never more than two are open; with both at work the
// third hears so in a moment, and is answered once one is given back
func TestTheAccountsPoolsStayWithinTheirCeiling(t *testing.T) {
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	r := &CloudResolver{pools: map[string]*accountPool{}}
	r.limit = newConnLimit(2, 500*time.Millisecond, r.closeIdle)
	defer r.Close()
	const name = "kiff-test-accounts"
	open := func(i int) *pgxpool.Pool {
		cfg, err := pgxpool.ParseConfig(url)
		if err != nil {
			t.Fatal(err)
		}
		cfg.MaxConns, cfg.ConnConfig.RuntimeParams["application_name"] = 4, name
		r.limit.on(cfg)
		p, err := pgxpool.NewWithConfig(ctx, cfg)
		if err != nil {
			t.Fatal(err)
		}
		r.mu.Lock()
		r.pools[fmt.Sprint(i)] = &accountPool{pool: p, asked: time.Now()}
		r.mu.Unlock()
		return p
	}
	beside, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer beside.Close()
	var pools []*pgxpool.Pool
	for i := range 5 {
		p := open(i)
		pools = append(pools, p)
		var n int
		if err := p.QueryRow(ctx, `SELECT 1`).Scan(&n); err != nil {
			t.Fatalf("account %d, while the ones before it rest: %v", i, err)
		}
		if err := beside.QueryRow(ctx, `SELECT count(*) FROM pg_stat_activity WHERE application_name = $1`, name).Scan(&n); err != nil || n > 2 {
			t.Fatalf("after account %d: %d open, %v", i, n, err)
		}
	}
	first, err := pools[0].Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	second, err := pools[1].Acquire(ctx)
	if err != nil {
		t.Fatal(err)
	}
	began := time.Now()
	if _, err := pools[2].Exec(ctx, `SELECT 1`); !errors.Is(err, ErrAccountConns) || time.Since(began) > 5*time.Second {
		t.Fatalf("with both at work: %v after %s", err, time.Since(began))
	}
	first.Release()
	if _, err := pools[2].Exec(ctx, `SELECT 1`); err != nil {
		t.Errorf("once one is given back: %v", err)
	}
	second.Release()
}
