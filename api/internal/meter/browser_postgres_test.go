package meter_test

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/meter"
)

type browserRig struct {
	t        *testing.T
	ctx      context.Context
	pool     *pgxpool.Pool
	p        *meter.Postgres
	tenant   string
	from, to time.Time
	n        int
}

func newBrowserRig(t *testing.T) *browserRig {
	t.Helper()
	pool := fixture(t)
	r := &browserRig{t: t, ctx: context.Background(), pool: pool, p: meter.NewPostgres(pool),
		tenant: fmt.Sprintf("browser-%d", time.Now().UnixNano()),
		from:   time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), to: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	if _, err := pool.Exec(r.ctx, `INSERT INTO cloud_meta.tenants VALUES ($1)`, r.tenant); err != nil {
		t.Fatal(err)
	}
	return r
}

// hold makes a session's hold as KIFF's route will: under the account's
// credit lock, its whole bound held.
func (r *browserRig) hold(session string, made time.Time, bound int64) (meter.BrowserHold, []byte, error) {
	r.t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(r.ctx) }()
	if err := r.p.LockVoice(r.ctx, tx, r.tenant); err != nil {
		r.t.Fatal(err)
	}
	c := meter.CapBrowser(meter.BrowserCapIn{Kind: meter.BalanceSolo, Bound: bound})
	if c.Why != "" {
		r.t.Fatalf("hold refused: %s", c.Why)
	}
	r.n++
	_, hash, err := meter.NewBrowserKey()
	if err != nil {
		r.t.Fatal(err)
	}
	h := meter.BrowserHold{ID: fmt.Sprintf("bh_%s_%d", r.tenant, r.n), Tenant: r.tenant, Session: session,
		PeriodStart: r.from, PeriodEnd: r.to, Made: made, Seconds: c.Seconds, HeldCredits: c.HeldCredits}
	if err := r.p.InsertBrowserHold(r.ctx, tx, h, hash); err != nil {
		return meter.BrowserHold{}, nil, err
	}
	if err := tx.Commit(r.ctx); err != nil {
		r.t.Fatal(err)
	}
	return h, hash, nil
}

func (r *browserRig) totals() meter.RunTotals {
	r.t.Helper()
	tot, err := r.p.RunTotals(r.ctx, r.tenant, r.from, r.to)
	if err != nil {
		r.t.Fatal(err)
	}
	return tot
}

// Invariant: an open browser hold's credits count as held on the account's balance, beside voice's, and a settled one counts as used, once.
// Category: accounting
// Attack: a session's credits held nowhere while it runs, so runs and calls spend them too; or counted twice, held and used
// Refused: nothing; held while open, then used as one counted run and no longer held, whatever the close says
func TestABrowserHoldIsHeldThenUsedOnce(t *testing.T) {
	r := newBrowserRig(t)
	made := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	h, hash, err := r.hold("sess-1", made, 300)
	if err != nil {
		t.Fatal(err)
	}
	if tot := r.totals(); tot.Held != 5 || tot.Credits != 0 {
		t.Fatalf("open: held %d, used %d", tot.Held, tot.Credits)
	}
	got, err := r.p.SettleBrowserHold(r.ctx, h.ID, hash, 90, made.Add(95*time.Second))
	if err != nil || got.Settled == nil || got.Used != 90 || got.Credits != 2 {
		t.Fatalf("settle: %+v %v", got, err)
	}
	if tot := r.totals(); tot.Held != 0 || tot.Credits != 2 {
		t.Fatalf("settled: held %d, used %d", tot.Held, tot.Credits)
	}
	// A second close changes nothing: it settles once.
	again, err := r.p.SettleBrowserHold(r.ctx, h.ID, hash, 300, made.Add(5*time.Minute))
	if err != nil || again.Used != 90 || again.Credits != 2 {
		t.Fatalf("settled again: %+v %v", again, err)
	}
	if tot := r.totals(); tot.Credits != 2 {
		t.Fatalf("settled twice: used %d", tot.Credits)
	}
}

// Invariant: a hold settles only with its own key, and one session has one hold.
// Category: authority
// Attack: settle another session's hold with this one's key, or settle it with no key, to charge it nothing; or make a second hold for one session
// Refused: not found, with nothing settled; the second hold for a session is refused
func TestABrowserHoldSettlesOnlyWithItsOwnKey(t *testing.T) {
	r := newBrowserRig(t)
	made := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	a, aKey, err := r.hold("sess-a", made, 300)
	if err != nil {
		t.Fatal(err)
	}
	b, _, err := r.hold("sess-b", made, 300)
	if err != nil {
		t.Fatal(err)
	}
	for name, key := range map[string][]byte{"another hold's key": aKey, "no key": nil, "a short key": aKey[:8]} {
		if _, err := r.p.SettleBrowserHold(r.ctx, b.ID, key, 0, made.Add(time.Minute)); !errors.Is(err, meter.ErrBrowserHoldNotFound) {
			t.Errorf("%s settled: %v", name, err)
		}
	}
	if meter.BrowserKeyHash("kvh_"+string(make([]byte, 43))) != nil || meter.BrowserKeyHash("not a key") != nil {
		t.Fatal("a voice key or junk hashed as a browser key")
	}
	if tot := r.totals(); tot.Held != 10 || tot.Credits != 0 {
		t.Fatalf("after the refused settles: held %d, used %d", tot.Held, tot.Credits)
	}
	if _, _, err := r.hold("sess-a", made, 60); !errors.Is(err, meter.ErrBrowserHoldTaken) {
		t.Fatalf("a second hold for a session: %v", err)
	}
	_ = a
}

// Invariant: a hold no close settles is swept to its whole bound once its lease and the grace have passed, never before, and never twice.
// Category: accounting
// Attack: planque stops mid-session so no close comes, and the session's minutes are never charged
// Refused: nothing; the sweep settles it at its bound and held credits, after its end; a close after that changes nothing
func TestTheSweepSettlesAnAbandonedBrowserHoldToItsBound(t *testing.T) {
	r := newBrowserRig(t)
	made := time.Date(2026, 12, 15, 12, 0, 0, 0, time.UTC)
	h, hash, err := r.hold("sess-gone", made, 300)
	if err != nil {
		t.Fatal(err)
	}
	if n, err := r.p.SweepBrowserHolds(r.ctx, made.Add(300*time.Second)); err != nil || r.totals().Held != 5 {
		t.Fatalf("swept at its end, before the grace: %d %v", n, err)
	}
	if n, err := r.p.SweepBrowserHolds(r.ctx, made.Add(330*time.Second)); err != nil || r.totals().Held != 5 {
		t.Fatalf("swept 30 seconds past its end, inside the grace: %d %v", n, err)
	}
	if n, err := r.p.SweepBrowserHolds(r.ctx, made.Add(361*time.Second)); err != nil || r.totals().Held != 0 {
		t.Fatalf("not swept a minute and a second past its end: %d %v", n, err)
	}
	if _, err := r.p.SweepBrowserHolds(r.ctx, made.Add(300*time.Second+meter.BrowserSweepGrace+time.Second)); err != nil {
		t.Fatal(err)
	}
	if tot := r.totals(); tot.Held != 0 || tot.Credits != 5 {
		t.Fatalf("swept: held %d, used %d", tot.Held, tot.Credits)
	}
	late, err := r.p.SettleBrowserHold(r.ctx, h.ID, hash, 10, made.Add(time.Hour))
	if err != nil || late.Used != 300 || late.Credits != 5 {
		t.Fatalf("a close after the sweep: %+v %v", late, err)
	}
	if tot := r.totals(); tot.Credits != 5 {
		t.Fatalf("charged twice: %d", tot.Credits)
	}
}

// Invariant: holds of one account made at once, on two servers, are made one at a time: each sees the ones made before it, so only the first is kept when one fits.
// Category: accounting
// Attack: two servers each read the account's held credits before the other's hold is kept, and both hold the same credits
// Refused: nothing; the second server waits on the account's lock, then reads the first's hold
func TestHoldsOnTwoServersAreMadeOneAtATime(t *testing.T) {
	r := newBrowserRig(t)
	servers := []*meter.Postgres{r.p, meter.NewPostgres(fixture(t))}
	var wg sync.WaitGroup
	errs := make(chan error, 12)
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			errs <- servers[i%2].WithCreditLock(r.ctx, r.tenant, func(_ context.Context, tx pgx.Tx) error {
				var open int
				if err := tx.QueryRow(r.ctx, `SELECT count(*) FROM cloud_meta.browser_holds WHERE tenant_id = $1`, r.tenant).Scan(&open); err != nil {
					return err
				}
				time.Sleep(20 * time.Millisecond)
				if open >= 1 {
					return nil
				}
				_, hash, err := meter.NewBrowserKey()
				if err != nil {
					return err
				}
				return servers[i%2].InsertBrowserHold(r.ctx, tx, meter.BrowserHold{ID: fmt.Sprintf("bh_%s_two_%d", r.tenant, i),
					Tenant: r.tenant, Session: fmt.Sprintf("sess-%d", i), PeriodStart: r.from, PeriodEnd: r.to,
					Made: time.Now().UTC(), Seconds: 300, HeldCredits: 5}, hash)
			})
		}(i)
	}
	wg.Wait()
	close(errs)
	for err := range errs {
		if err != nil {
			t.Fatal(err)
		}
	}
	if tot := r.totals(); tot.Held != 5 {
		t.Fatalf("one hold of 5 at most: %d held", tot.Held)
	}
}

// Invariant: a hold that waits on the account's lock past its bound fails closed, holding nothing.
// Category: availability
// Attack: another server's hold stuck under the lock, and every hold behind it waits on, a pool connection each
// Refused: an error after the wait, and nothing held
func TestAHoldWaitingPastItsBoundOnTheLockFailsClosed(t *testing.T) {
	r := newBrowserRig(t)
	other, err := r.pool.Begin(r.ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = other.Rollback(r.ctx) }()
	if err := r.p.LockVoice(r.ctx, other, r.tenant); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(r.ctx, 30*time.Second)
	defer cancel()
	start := time.Now()
	ran := false
	err = r.p.WithCreditLock(ctx, r.tenant, func(context.Context, pgx.Tx) error { ran = true; return nil })
	if err == nil || ran || time.Since(start) > 15*time.Second {
		t.Fatalf("waited %s: err %v, ran %v", time.Since(start).Round(time.Second), err, ran)
	}
	if tot := r.totals(); tot.Held != 0 {
		t.Fatalf("held %d", tot.Held)
	}
}
