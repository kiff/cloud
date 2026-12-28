package runtime

import (
	"context"
	"errors"
	"net"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
)

// AccountConns is how many database connections the accounts' own pools may have together, on one API. Each account may have 4, so
// without it they grow with how many accounts are at work, until the database refuses everybody.
//
// The sum it's from: the database gives 174, and a deploy has two APIs side by side. Each has 12 for the stores (cmd/api), 16 for
// locks and these 48; two gateways have 6 each (gateway/cmd/gateway), and a deploy asks 4 more for a moment. That's 168.
const AccountConns = 48

// accountConnWait is how long a new connection waits for one of the others to end, and a call for its account's pool to be opened.
const accountConnWait = 10 * time.Second

// ErrAccountConns: every connection the accounts may have together is at work, and none ended in time.
var ErrAccountConns = errors.New("runtime: the accounts' database connections are all at work")

// connLimit holds the pools it's put on (on) to most connections together. A pool that needs one when all are taken has another
// pool's idle ones closed (idle), so an account that did something a minute ago keeps nobody out.
type connLimit struct {
	taken chan struct{}
	wait  time.Duration
	idle  func() bool   // closes the connections of a pool that does nothing with them; false: there's none
	over  chan struct{} // closed once no more are made: nobody waits for a place any more
	ended sync.Once
}

func newConnLimit(most int, wait time.Duration, idle func() bool) *connLimit {
	return &connLimit{taken: make(chan struct{}, most), wait: wait, idle: idle, over: make(chan struct{})}
}

// on has cfg's connections counted from before each is dialled until it's closed.
func (l *connLimit) on(cfg *pgxpool.Config) {
	dial := cfg.ConnConfig.DialFunc
	cfg.ConnConfig.DialFunc = func(ctx context.Context, network, addr string) (net.Conn, error) {
		if err := l.take(ctx); err != nil {
			return nil, err
		}
		c, err := dial(ctx, network, addr)
		if err != nil {
			<-l.taken
			return nil, err
		}
		return &countedConn{Conn: c, end: sync.OnceFunc(func() { <-l.taken })}, nil
	}
}

// end has nobody wait for a place any more.
func (l *connLimit) end() { l.ended.Do(func() { close(l.over) }) }

func (l *connLimit) take(ctx context.Context) error {
	ctx, stop := context.WithTimeout(ctx, l.wait)
	defer stop()
	for {
		select {
		case l.taken <- struct{}{}:
			return nil
		default:
		}
		l.idle()
		select {
		case l.taken <- struct{}{}:
			return nil
		case <-ctx.Done():
			return ErrAccountConns
		case <-l.over:
			return ErrAccountConns
		case <-time.After(20 * time.Millisecond): // a connection given back is idle, and not closed: look again
		}
	}
}

// countedConn is a connection that gives its place back once it's closed.
type countedConn struct {
	net.Conn
	end func()
}

func (c *countedConn) Close() error {
	defer c.end()
	return c.Conn.Close()
}

// accountPool is one account's pool. opening is held while it's opened, so that others of that account wait for it, and no other
// account does.
type accountPool struct {
	opening chan struct{} // one place, taken while it's opened
	pool    *pgxpool.Pool // written with opening and the resolver's mu held, read with either
	asked   time.Time     // under the resolver's mu
}

func newAccountPool() *accountPool { return &accountPool{opening: make(chan struct{}, 1)} }

// closeIdle closes the idle connections of the account's pool that was asked for longest ago, of those that have any.
func (r *CloudResolver) closeIdle() bool {
	r.mu.Lock()
	var oldest *accountPool
	for _, a := range r.pools {
		if a.pool != nil && a.pool.Stat().IdleConns() > 0 && (oldest == nil || a.asked.Before(oldest.asked)) {
			oldest = a
		}
	}
	r.mu.Unlock()
	if oldest == nil {
		return false
	}
	oldest.pool.Reset()
	return true
}
