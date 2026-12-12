package thumb

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"log/slog"
)

type fakeClock struct{ t time.Time }

func (c *fakeClock) now() time.Time       { return c.t }
func (c *fakeClock) step(d time.Duration) { c.t = c.t.Add(d) }
func testPace(c *fakeClock) *Pace         { p := NewPace(); p.now = c.now; return p }
func admitted(t *testing.T, p *Pace, account, shop string) func(error) {
	t.Helper()
	done, out := p.Admit(account, shop)
	if out != "" {
		t.Fatalf("%s/%s turned away: %s", account, shop, out)
	}
	return done
}

func TestPaceShopRateAndRefill(t *testing.T) {
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	p := testPace(c)
	p.ShopInFlight = 100
	for i := 0; i < DefaultShopBurst; i++ {
		admitted(t, p, "t_a", "otto")(nil)
	}
	if _, out := p.Admit("t_a", "otto"); out != OutcomeShopPaced {
		t.Fatalf("past the burst: %q", out)
	}
	// Another shop has its own bucket.
	admitted(t, p, "t_a", "johnlewis")(nil)
	// A quarter second refills one fetch at 4 a second.
	c.step(250 * time.Millisecond)
	admitted(t, p, "t_a", "otto")(nil)
	if _, out := p.Admit("t_a", "otto"); out != OutcomeShopPaced {
		t.Fatalf("after one refill: %q", out)
	}
}

func TestPaceShopInFlight(t *testing.T) {
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	p := testPace(c)
	var open []func(error)
	for i := 0; i < DefaultShopInFlight; i++ {
		open = append(open, admitted(t, p, "t_a", "otto"))
	}
	if _, out := p.Admit("t_a", "otto"); out != OutcomeShopPaced {
		t.Fatalf("past the in-flight cap: %q", out)
	}
	open[0](nil)
	open[0](nil) // a second call is a no-op
	admitted(t, p, "t_a", "otto")
	if _, out := p.Admit("t_a", "otto"); out != OutcomeShopPaced {
		t.Fatalf("done twice freed two: %q", out)
	}
}

func TestPaceAccountRate(t *testing.T) {
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	p := testPace(c)
	// Spread over many shops so no shop's own cap is reached.
	for i := 0; i < DefaultAccountBurst; i++ {
		admitted(t, p, "t_a", fmt.Sprintf("shop%d", i))(nil)
	}
	if _, out := p.Admit("t_a", "shop-new"); out != OutcomeAccountPaced {
		t.Fatalf("past the account burst: %q", out)
	}
	// Another account isn't slowed by this one.
	admitted(t, p, "t_b", "shop-new")(nil)
}

func TestPaceBacksOffABusyShop(t *testing.T) {
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	p := testPace(c)
	busy := &Refused{Reason: ReasonShopBusy}

	admitted(t, p, "t_a", "otto")(busy)
	if _, out := p.Admit("t_a", "otto"); out != OutcomeShopPaused {
		t.Fatalf("right after a busy answer: %q", out)
	}
	admitted(t, p, "t_a", "johnlewis")(nil) // only that shop pauses
	c.step(DefaultBackOff - time.Second)
	if _, out := p.Admit("t_a", "otto"); out != OutcomeShopPaused {
		t.Fatalf("before the back-off ends: %q", out)
	}
	c.step(time.Second)
	// Still busy: the next pause is twice as long.
	admitted(t, p, "t_a", "otto")(busy)
	c.step(2*DefaultBackOff - time.Second)
	if _, out := p.Admit("t_a", "otto"); out != OutcomeShopPaused {
		t.Fatalf("the doubled back-off: %q", out)
	}
	c.step(time.Second)
	// It answers: the next busy answer starts over at the first pause.
	admitted(t, p, "t_a", "otto")(nil)
	admitted(t, p, "t_a", "otto")(busy)
	c.step(DefaultBackOff)
	admitted(t, p, "t_a", "otto")(nil)

	// A longer Retry-After is honoured, up to the cap.
	admitted(t, p, "t_a", "otto")(&Refused{Reason: ReasonShopBusy, RetryAfter: 5 * time.Minute})
	c.step(4 * time.Minute)
	if _, out := p.Admit("t_a", "otto"); out != OutcomeShopPaused {
		t.Fatalf("within Retry-After: %q", out)
	}
	c.step(time.Minute)
	admitted(t, p, "t_a", "otto")(&Refused{Reason: ReasonShopBusy, RetryAfter: time.Hour})
	c.step(DefaultMaxBackOff)
	admitted(t, p, "t_a", "otto")(nil)

	// Any other refusal isn't the shop being busy.
	admitted(t, p, "t_a", "otto")(&Refused{Reason: ReasonFetchFailed})
	admitted(t, p, "t_a", "otto")(nil)
}

func TestFetchNamesABusyShop(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/429":
			w.Header().Set("Retry-After", "7")
			w.WriteHeader(http.StatusTooManyRequests)
		case "/503":
			w.Header().Set("Retry-After", "Wed, 21 Oct 2026 07:28:00 GMT")
			w.WriteHeader(http.StatusServiceUnavailable)
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	})
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	for path, want := range map[string]Refused{
		"/429": {ReasonShopBusy, 7 * time.Second},
		"/503": {ReasonShopBusy, 0},
		"/404": {ReasonFetchFailed, 0},
	} {
		_, err := f.Fetch(context.Background(), "http://shop.test"+path, []string{"shop.test"})
		r, ok := err.(*Refused)
		if !ok || *r != want {
			t.Errorf("%s: %v, want %+v", path, err, want)
		}
	}
	bg := context.Background()
	if !timedOut(bg, context.DeadlineExceeded) || timedOut(bg, context.Canceled) || timedOut(bg, fmt.Errorf("x: %w", context.Canceled)) {
		t.Error("timedOut")
	}
	for in, want := range map[string]time.Duration{"7": 7 * time.Second, " 30 ": 30 * time.Second, "0": 0, "-3": 0, "soon": 0, "99999": time.Hour} {
		if got := retryAfter(in); got != want {
			t.Errorf("retryAfter(%q) = %v, want %v", in, got, want)
		}
	}
}

// Through the handler: a shop that answers 429 isn't asked again during the
// pause, and the caller gets the same answer as any refusal.
func TestHandlerPausesABusyShop(t *testing.T) {
	var hits atomic.Int32
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.WriteHeader(http.StatusTooManyRequests)
	})
	var logs bytes.Buffer
	h := handlerFor(t, srv, &logs)
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	h.Pace = testPace(c)
	h.Logger = slog.New(slog.NewTextHandler(&logs, nil))
	body := `{"image_url":"http://shop.test/a.png"}`
	var answers []string
	for i := 0; i < 5; i++ {
		w := post(h, key, body)
		if w.Code != http.StatusUnprocessableEntity {
			t.Fatalf("%d", w.Code)
		}
		answers = append(answers, w.Body.String())
	}
	if hits.Load() != 1 {
		t.Fatalf("the shop was asked %d times during its pause", hits.Load())
	}
	for _, a := range answers {
		if a != answers[0] {
			t.Fatalf("answers differ: %q", answers)
		}
	}
	if l := logs.String(); !strings.Contains(l, "outcome=shop_busy") || strings.Count(l, "outcome=shop_paused") != 4 {
		t.Fatalf("log:\n%s", l)
	}
	c.step(DefaultBackOff)
	post(h, key, body)
	if hits.Load() != 2 {
		t.Fatalf("not asked again after the pause: %d", hits.Load())
	}
}

// A caller that gives up, by cancelling or by its own deadline, isn't the
// shop being busy: the shop isn't paused for everyone because of one caller.
func TestCallerGivingUpIsNotABusyShop(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) { <-r.Context().Done() })
	f := New(WithAllowPrivate())
	pointAt(f, srv)
	cancelled, cancel := context.WithCancel(context.Background())
	time.AfterFunc(50*time.Millisecond, cancel)
	deadline, stop := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer stop()
	for name, ctx := range map[string]context.Context{"cancelled": cancelled, "the caller's deadline": deadline} {
		_, err := f.Fetch(ctx, "http://shop.test/a.png", []string{"shop.test"})
		if r, ok := err.(*Refused); !ok || r.Reason != ReasonFetchFailed {
			t.Errorf("%s: %v", name, err)
		}
	}
}

// A panic during the fetch still frees the shop's in-flight place.
func TestHandlerFreesTheShopOnPanic(t *testing.T) {
	h := handlerFor(t, nil, io.Discard)
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	h.Pace = testPace(c)
	h.Pace.ShopInFlight = 1
	// No client: the fetch panics on the caller's goroutine, as a decoder would.
	h.Fetcher = &Fetcher{allowPrivate: true}
	panicked := false
	func() {
		defer func() { panicked = recover() != nil }()
		h.fetch(context.Background(), "t_acme", request{ImageURL: "http://shop.test/a.png"})
	}()
	if !panicked {
		t.Fatal("no panic")
	}
	if _, out := h.Pace.Admit("t_acme", "shop.test"); out != "" {
		t.Fatalf("the host's place is still held: %s", out)
	}
}

// A shop that doesn't answer within the fetcher's own time is busy
// (the fetcher's own timeout, not the caller's).
func TestSlowShopIsBusy(t *testing.T) {
	srv := serve(t, func(w http.ResponseWriter, r *http.Request) {
		select {
		case <-r.Context().Done():
		case <-time.After(2 * time.Second):
		}
	})
	f := New(WithAllowPrivate(), WithTimeout(100*time.Millisecond))
	pointAt(f, srv)
	_, err := f.Fetch(context.Background(), "http://shop.test/a.png", []string{"shop.test"})
	if r, ok := err.(*Refused); !ok || r.Reason != ReasonShopBusy {
		t.Fatalf("a shop that doesn't answer in time: %v", err)
	}
}

// An address the rules refuse, or a host no registration holds, spends no pace.
func TestRefusedAddressSpendsNoPace(t *testing.T) {
	h := handlerFor(t, nil, io.Discard)
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	h.Pace = testPace(c)
	for i := 0; i < 3*DefaultShopBurst; i++ {
		for _, u := range []string{"http://other.test/a.png", "http://127.0.0.1/a.png"} {
			if _, err := h.fetch(context.Background(), "t_acme", request{ImageURL: u}); err == nil {
				t.Fatal("fetched off the page's hosts")
			}
		}
	}
	admitted(t, h.Pace, "t_acme", "other.test")(nil)
}

// Pace's maps stay bounded: hosts come from any site an account's page
// loaded, and accounts from every key that asks. Past MaxPaced, the idle
// entries are swept; one in flight, or a host still paused, is kept, so a
// sweep never answers anything differently.
func TestPaceStaysBounded(t *testing.T) {
	c := &fakeClock{t: time.Unix(1_800_000_000, 0)}
	p := testPace(c)
	// A host left in flight, and one paused as busy: neither may be swept.
	held, _ := p.Admit("t_held", "held.shop.test")
	admitted(t, p, "t_held", "busy.shop.test")(&Refused{Reason: ReasonShopBusy})
	for i := range 3 * MaxPaced {
		admitted(t, p, fmt.Sprintf("t_%d", i), fmt.Sprintf("h%d.shop.test", i))(nil)
		c.step(time.Second)
		if len(p.shops) > MaxPaced+1 || len(p.accounts) > MaxPaced+1 {
			t.Fatalf("after %d hosts: %d hosts, %d accounts", i+1, len(p.shops), len(p.accounts))
		}
	}
	if _, ok := p.shops["held.shop.test"]; !ok {
		t.Fatal("a host with a fetch in flight was swept")
	}
	held(nil)
	// The busy host's pause ended long ago: it may go, and comes back as new.
	if _, out := p.Admit("t_held", "busy.shop.test"); out != "" {
		t.Fatalf("busy host after its pause: %q", out)
	}
	// A paused host is kept through a sweep while its pause runs.
	p2 := testPace(c)
	admitted(t, p2, "t_x", "paused.shop.test")(&Refused{Reason: ReasonShopBusy, RetryAfter: time.Hour}) // paused for MaxBackOff
	for i := range MaxPaced + 10 {
		admitted(t, p2, fmt.Sprintf("t_y%d", i), fmt.Sprintf("q%d.shop.test", i))(nil)
		c.step(300 * time.Millisecond)
	}
	if len(p2.shops) > MaxPaced+1 {
		t.Fatalf("%d hosts", len(p2.shops))
	}
	if _, out := p2.Admit("t_x", "paused.shop.test"); out != OutcomeShopPaused {
		t.Fatalf("a paused host was swept and asked again: %q", out)
	}
}
