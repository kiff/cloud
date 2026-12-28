package runtime

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// nowhere is an address nothing listens at: these tests end before anybody's dialled.
const nowhere = "postgres://nobody@127.0.0.1:1/none?sslmode=disable"

// Invariant: a server that stops while every connection is at work comes to its end
// Category: availability
// Attack: a pool waits for a place among the connections, and the resolver that gives the places waits for that pool to close
// Refused: once it closes nobody waits for a place any more, so the pool closes, and so does it
func TestTheResolverClosesWhileAConnectionIsWaitedFor(t *testing.T) {
	r := &CloudResolver{pools: map[string]*accountPool{}}
	r.limit = newConnLimit(1, time.Minute, func() bool {
		// It asks for r.mu only once Close has begun, so that the two meet at every run: Close holds r.mu, or has let its pools go.
		for r.mu.TryLock() {
			begun := len(r.pools) == 0
			r.mu.Unlock()
			if begun {
				break
			}
			time.Sleep(time.Millisecond)
		}
		return r.closeIdle()
	})
	r.limit.taken <- struct{}{} // the one there is stays at work
	cfg, err := pgxpool.ParseConfig(nowhere)
	if err != nil {
		t.Fatal(err)
	}
	r.limit.on(cfg)
	p, err := pgxpool.NewWithConfig(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	a := newAccountPool()
	a.pool = p
	r.pools["one"] = a
	asked := make(chan error, 1)
	go func() { _, err := p.Exec(context.Background(), `SELECT 1`); asked <- err }()
	for p.Stat().ConstructingConns() == 0 {
		time.Sleep(time.Millisecond)
	}
	closed := make(chan struct{})
	go func() { r.Close(); close(closed) }()
	select {
	case <-closed:
	case <-time.After(10 * time.Second):
		t.Fatal("it's still closing after ten seconds")
	}
	if err := <-asked; err == nil {
		t.Error("the call that waited was answered")
	}
	r.Close() // once more does nothing
}

// Invariant: a call that needs its account's pool waits for it as long as for a connection, once, and not behind each of the others
// Category: availability
// Attack: ten calls of one account come while every connection is at work, and each tries only after the one before it gave up
// Refused: all have their answer within about twice that wait; and one whose caller left hears so at once
func TestTheCallsOfOneAccountDontWaitOneAfterAnother(t *testing.T) {
	const wait = 300 * time.Millisecond
	r := &CloudResolver{databaseURL: nowhere, pools: map[string]*accountPool{}}
	r.limit = newConnLimit(1, wait, r.closeIdle)
	r.limit.taken <- struct{}{}
	defer r.Close()
	began, answers := time.Now(), make(chan error, 10)
	for range 10 {
		go func() { _, err := r.poolFor(context.Background(), "one"); answers <- err }()
	}
	for range 10 {
		if err := <-answers; !errors.Is(err, ErrAccountConns) {
			t.Errorf("a call while all are at work: %v", err)
		}
	}
	if took := time.Since(began); took > 4*wait {
		t.Errorf("ten calls took %s, with a wait of %s", took, wait)
	}
	a := newAccountPool()
	a.opening <- struct{}{}
	r.pools["two"] = a
	gone, leave := context.WithCancel(context.Background())
	leave()
	if _, err := r.poolFor(gone, "two"); !errors.Is(err, context.Canceled) {
		t.Errorf("one whose caller left: %v", err)
	}
}
