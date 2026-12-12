package thumb

import (
	"sync"
	"time"
)

// Pace bounds how hard KIFF asks the shops for pictures. Every fetch goes
// out from KIFF's own address, for every person on every card, so a shop
// sees all of KIFF as one visitor. Pace keeps that visitor polite:
//
//   - per shop: a steady rate with a small burst, and a cap on fetches in
//     flight at once;
//   - per account (the calling key's tenant): a rate across all shops;
//   - when a shop answers 429 or 503, or doesn't answer in time, KIFF stops
//     asking it for a while: the shop's Retry-After if it gave one, else a
//     back-off that doubles while the shop stays busy.
//
// A fetch Pace turns away is a card without a picture, never a wait. The
// counts are this process's own: each API instance paces on its own.
type Pace struct {
	ShopRate     float64       // fetches a second to one shop
	ShopBurst    int           // fetches at once after a quiet spell
	ShopInFlight int           // fetches to one shop open at the same time
	AccountRate  float64       // fetches a second for one account, all shops
	AccountBurst int           // that account's burst
	BackOff      time.Duration // the first pause after a busy answer
	MaxBackOff   time.Duration // the longest pause, Retry-After included

	now func() time.Time

	mu       sync.Mutex
	shops    map[string]*shopPace
	accounts map[string]*bucket
}

// The defaults, sized in the PR's "At 10,000 users" note: about 4 fetches a
// second to one shop at the busiest hour.
const (
	DefaultShopRate     = 4
	DefaultShopBurst    = 8
	DefaultShopInFlight = 4
	DefaultAccountRate  = 20
	DefaultAccountBurst = 40
	DefaultBackOff      = 30 * time.Second
	DefaultMaxBackOff   = 10 * time.Minute
)

// MaxPaced is how many hosts, and how many accounts, Pace keeps before it
// sweeps the idle ones: hosts come from any site an account's page loaded,
// so without a sweep the map grows for the life of the process. An idle
// entry (nothing in flight, its bucket full, no pause for the longest
// back-off) is the same as a new one, so dropping it changes no answer.
const MaxPaced = 1024

// Outcomes Pace adds to the log line.
const (
	OutcomeShopPaused   = "shop_paused"   // the shop said it was busy; KIFF isn't asking it yet
	OutcomeShopPaced    = "shop_paced"    // the shop's rate or in-flight cap is reached
	OutcomeAccountPaced = "account_paced" // the account's rate is reached
)

// NewPace builds a Pace with the defaults.
func NewPace() *Pace {
	return &Pace{
		ShopRate: DefaultShopRate, ShopBurst: DefaultShopBurst, ShopInFlight: DefaultShopInFlight,
		AccountRate: DefaultAccountRate, AccountBurst: DefaultAccountBurst,
		BackOff: DefaultBackOff, MaxBackOff: DefaultMaxBackOff,
	}
}

type bucket struct {
	tokens float64
	at     time.Time
}

// fill tops the bucket up for the time since it was last read.
func (b *bucket) fill(now time.Time, rate float64, burst int) {
	if b.at.IsZero() {
		b.tokens, b.at = float64(burst), now
		return
	}
	if d := now.Sub(b.at).Seconds(); d > 0 {
		b.tokens += d * rate
		if b.tokens > float64(burst) {
			b.tokens = float64(burst)
		}
	}
	b.at = now
}

type shopPace struct {
	bucket
	inFlight    int
	pausedUntil time.Time
	nextBackOff time.Duration
}

func (p *Pace) clock() time.Time {
	if p.now != nil {
		return p.now()
	}
	return time.Now()
}

// Admit asks to fetch from shop for account. When it answers an outcome,
// the fetch doesn't happen. Otherwise the caller fetches, then calls done
// with the fetch's error (nil on success), exactly once.
func (p *Pace) Admit(account, shop string) (done func(error), outcome string) {
	p.mu.Lock()
	defer p.mu.Unlock()
	now := p.clock()
	if p.shops == nil {
		p.shops, p.accounts = map[string]*shopPace{}, map[string]*bucket{}
	}
	s := p.shops[shop]
	if s == nil {
		if len(p.shops) >= MaxPaced {
			p.sweepShops(now)
		}
		s = &shopPace{}
		p.shops[shop] = s
	}
	a := p.accounts[account]
	if a == nil {
		if len(p.accounts) >= MaxPaced {
			p.sweepAccounts(now)
		}
		a = &bucket{}
		p.accounts[account] = a
	}
	s.fill(now, p.ShopRate, p.ShopBurst)
	a.fill(now, p.AccountRate, p.AccountBurst)
	switch {
	case now.Before(s.pausedUntil):
		return nil, OutcomeShopPaused
	case s.inFlight >= p.ShopInFlight || s.tokens < 1:
		return nil, OutcomeShopPaced
	case a.tokens < 1:
		return nil, OutcomeAccountPaced
	}
	s.tokens--
	a.tokens--
	s.inFlight++
	var once sync.Once
	return func(err error) { once.Do(func() { p.done(s, err) }) }, ""
}

// sweepShops drops the hosts that are idle: nothing in flight, the bucket
// full again, and no pause for at least the longest back-off.
func (p *Pace) sweepShops(now time.Time) {
	for host, s := range p.shops {
		s.fill(now, p.ShopRate, p.ShopBurst)
		if s.inFlight == 0 && s.tokens >= float64(p.ShopBurst) && now.After(s.pausedUntil.Add(p.MaxBackOff)) {
			delete(p.shops, host)
		}
	}
}

// sweepAccounts drops the accounts whose bucket is full again.
func (p *Pace) sweepAccounts(now time.Time) {
	for id, a := range p.accounts {
		a.fill(now, p.AccountRate, p.AccountBurst)
		if a.tokens >= float64(p.AccountBurst) {
			delete(p.accounts, id)
		}
	}
}

func (p *Pace) done(s *shopPace, err error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	s.inFlight--
	r, ok := err.(*Refused)
	if !ok || r.Reason != ReasonShopBusy {
		if err == nil {
			s.nextBackOff = 0 // the shop answered: the next busy answer starts over
		}
		return
	}
	wait := s.nextBackOff
	if wait == 0 {
		wait = p.BackOff
	}
	s.nextBackOff = min(wait*2, p.MaxBackOff)
	if r.RetryAfter > wait {
		wait = r.RetryAfter
	}
	wait = min(wait, p.MaxBackOff)
	if until := p.clock().Add(wait); until.After(s.pausedUntil) {
		s.pausedUntil = until
	}
}
