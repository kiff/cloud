package purchase

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a Card decides by itself only at a shop its account has bought from: approved by its owner, and charged
// Category: money
// Attack: a shop with the same name at another address; a purchase its owner approved that the bank never charged; one the
// Card itself decided; another account's purchase there
// Refused: each asks; the shop's own host, however it's written, doesn't
func TestTheFirstPurchaseAtAShopAsks(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	at := func(site string) error {
		c := newCase(t, "pc_look")
		c.Merchant.Site = site
		return s.Alone(ctx, c, Limits{AloneUpTo: 100000})
	}
	known := newCase(t, "pc_look").Merchant.Site
	if err := at(known); err != nil {
		t.Fatalf("a shop bought from before: %v", err)
	}
	boughtFrom(t, s, "pc_caps", "t_acme", "Shop.Example")
	if err := at("shop.example"); err != nil {
		t.Fatalf("its host in other letters: %v", err)
	}
	boughtFrom(t, s, "pc_theirs", "t_other", "theirs.example")
	for name, change := range map[string]string{
		"uncharged.example":  `DELETE FROM purchase.card_events WHERE case_id = $1`,
		"alone.example":      `UPDATE purchase.cases SET decided = '{"decided_by":"card_limits"}' WHERE case_id = $1`,
		"unfinished.example": `UPDATE purchase.cases SET state = 'executing' WHERE case_id = $1`,
		"live.example":       `UPDATE purchase.cases SET livemode = true WHERE case_id = $1`,
	} {
		boughtFrom(t, s, "pc_"+name, "t_acme", name)
		if _, err := s.Pool.Exec(ctx, change, "pc_"+name); err != nil {
			t.Fatal(err)
		}
	}
	for _, site := range []string{"uncharged.example", "alone.example", "unfinished.example", "live.example", "theirs.example", "www." + known, known + ".evil.example", ""} {
		if err := at(site); !errors.Is(err, ErrOutsideLimits) {
			t.Errorf("%q: %v", site, err)
		}
	}
}

// Invariant: a Card never buys by itself what its account may have bought already: a pay with no known end holds the same things at the same shop until somebody says what became of it
// Category: money
// Attack: 25 hours later, under the figure, the same things from the same shop: at another price, on another cart's address, in another order, by another Card
// Refused: each asks; other things, another shop, another account's, and a pay that ended either way, don't
func TestAPayWithNoKnownEndHoldsTheSamePurchase(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	limits := Limits{AloneUpTo: 1000000}
	first := newCase(t, "pc_first")
	first.Lines = []Line{{Name: "Pens", Quantity: 2, Amount: 400}, {Name: "Paper", Quantity: 1, Amount: first.Price.Lines - 400}}
	boughtFrom(t, s, "pc_known", first.Tenant, first.Merchant.Site)
	open(t, s, first)
	ends := func(state string) {
		t.Helper()
		if _, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET state = $2, updated_at = now() - interval '25 hours' WHERE case_id = $1`, first.CaseID, state); err != nil {
			t.Fatal(err)
		}
	}
	again := func(change func(*Case)) error {
		c := first
		c.CaseID, c.Lines = "pc_again", append([]Line(nil), first.Lines...)
		change(&c)
		return s.Alone(ctx, c, limits)
	}
	same := map[string]func(*Case){
		"as it was":             func(*Case) {},
		"at another price":      func(c *Case) { c.Lines[0].Amount, c.Price.Total = 500, c.Price.Total+100 },
		"in another order":      func(c *Case) { c.Lines[0], c.Lines[1] = c.Lines[1], c.Lines[0] },
		"by another Card":       func(c *Case) { c.Card.ID = "card-other" },
		"from another checkout": func(c *Case) { c.Reference.Checkout, c.Reference.Request = "chk_other", "another one" },
	}
	other := map[string]func(*Case){
		"one more of them": func(c *Case) { c.Lines[0].Quantity++ },
		"only one of them": func(c *Case) { c.Lines = c.Lines[:1] },
		"something else":   func(c *Case) { c.Lines[0].Name = "Ink" },
	}
	for _, state := range []string{StateExecuting, StateUnknown} {
		ends(state)
		for name, change := range same {
			if err := again(change); !errors.Is(err, ErrOutsideLimits) {
				t.Errorf("%s, %s: %v, want its owner asked", state, name, err)
			}
		}
		for name, change := range other {
			if err := again(change); err != nil {
				t.Errorf("%s, %s: %v, want it decided", state, name, err)
			}
		}
	}
	// Its owner's word is what ends it, once, by the call that paid.
	for name, said := range map[string]struct {
		ordered bool
		state   string
	}{"it went through": {true, StateDone}, "it didn't": {false, StateNotBought}} {
		ends(StateUnknown)
		if _, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET lease_holder = 'tc-first', valid_until = '2000-01-01' WHERE case_id = $1`, first.CaseID); err != nil {
			t.Fatal(err)
		}
		c := first
		c.CaseID = "pc_again"
		if u, err := s.UnsettledBefore(ctx, c); err != nil || u == nil || u.Call != "tc-first" || !u.Asks {
			t.Fatalf("%s: the earlier one is named %+v %v", name, u, err)
		}
		for _, call := range []string{"tc-another", ""} {
			if err := s.OwnerSaid(ctx, first.Tenant, call, said.ordered); err != nil {
				t.Errorf("a word of %q: %v", call, err)
			}
		}
		if err := again(func(*Case) {}); !errors.Is(err, ErrUnsettled) {
			t.Errorf("a word of another call ended it: %v", err)
		}
		if err := s.OwnerSaid(ctx, first.Tenant, "tc-first", said.ordered); err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if r, err := s.Latest(ctx, first.Tenant, first.CaseID); err != nil || r.State != said.state {
			t.Errorf("%s: %s %v, want %s", name, r.State, err, said.state)
		}
		if err := s.OwnerSaid(ctx, first.Tenant, "tc-first", !said.ordered); err != nil {
			t.Errorf("said again: %v", err)
		}
		if err := again(func(*Case) {}); err != nil {
			t.Errorf("after its owner said that %s: %v", name, err)
		}
	}
	for _, state := range []string{StateDone, StateNotBought, StateRefused, StateExpired} {
		ends(state)
		if err := again(func(*Case) {}); err != nil {
			t.Errorf("after one that ended %s: %v", state, err)
		}
	}
}

// Invariant: a Card decides by itself up to the figure its owner signed, and one over it waits for them
// Category: money
// Attack: a purchase of one cent more than its figure, at a shop bought from before and inside every other limit
// Refused: held for its owner, asked alone and as it's decided, with nothing approved; the figure itself is decided
func TestACardDecidesUpToItsFigureAndNotACentMore(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	for name, c := range map[string]struct {
		under int64 // how far the figure is under what the purchase may charge
		want  error
	}{"over": {1, ErrOutsideLimits}, "at": {0, nil}} {
		one := newCase(t, "pc_"+name)
		limits := Limits{AloneUpTo: one.Price.Max - c.under}
		if err := s.Alone(ctx, one, limits); !errors.Is(err, c.want) {
			t.Errorf("%s its figure, asked: %v, want %v", name, err, c.want)
		}
		err := s.Decide(ctx, one.Tenant, one.CaseID, 1, open(t, s, one), Decision{By: ByCardLimits, Card: one.Card, Limits: limits})
		var state string
		if q := s.Pool.QueryRow(ctx, `SELECT state FROM purchase.cases WHERE case_id = $1`, one.CaseID).Scan(&state); q != nil {
			t.Fatal(q)
		}
		if !errors.Is(err, c.want) || (state == "approved") != (c.want == nil) {
			t.Errorf("%s its figure, decided: %v and %s, want %v", name, err, state, c.want)
		}
	}
}

// Invariant: a Card that names its shops decides by itself at those alone, whatever was bought elsewhere before
// Category: money
// Attack: a purchase at a shop that its owner approved before and the bank charged, inside every figure, on a Card that names another
// Refused: held for its owner, asked alone and as it's decided, with nothing approved; the same at the shop it names is decided
func TestACardDecidesAtTheShopsItNamesAlone(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	for name, c := range map[string]struct {
		shops func(site string) []string
		want  error
	}{
		"another": {func(string) []string { return []string{"stationer.example"} }, ErrOutsideLimits},
		"its own": {func(site string) []string { return []string{"stationer.example", site} }, nil},
	} {
		one := newCase(t, "pc_shop_"+name)
		limits := Limits{AloneUpTo: one.Price.Max, Shops: c.shops(one.Merchant.Site)}
		if err := s.Alone(ctx, one, limits); !errors.Is(err, c.want) {
			t.Errorf("%s, asked: %v, want %v", name, err, c.want)
		}
		err := s.Decide(ctx, one.Tenant, one.CaseID, 1, open(t, s, one), Decision{By: ByCardLimits, Card: one.Card, Limits: limits})
		var state string
		if q := s.Pool.QueryRow(ctx, `SELECT state FROM purchase.cases WHERE case_id = $1`, one.CaseID).Scan(&state); q != nil {
			t.Fatal(q)
		}
		if !errors.Is(err, c.want) || (state == "approved") != (c.want == nil) {
			t.Errorf("%s, decided: %v and %s, want %v", name, err, state, c.want)
		}
	}
}

// Invariant: what Cards decide in a day stays inside KIFF's own stop, an account's and everybody's, and past it the owner is asked
// Category: money
// Attack: two purchases at once for the last of the day, on two Cards or two accounts; a purchase in another currency
// Refused: one of the two, always; the other currency; and everything where no stop was chosen
func TestCardsDecideNoMoreThanKIFFsOwnStop(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	one := newCase(t, "pc_x")
	most, site := one.Price.Max, one.Merchant.Site
	boughtFrom(t, s, "pc_other_first", "t_other", site)
	limits := Limits{AloneUpTo: most}
	both := func(prefix string, tenants ...string) (won int) {
		var wg sync.WaitGroup
		var mu sync.Mutex
		for i, tenant := range tenants {
			c := newCase(t, fmt.Sprintf("%s_%d", prefix, i))
			c.Tenant, c.Card.ID = tenant, fmt.Sprintf("card_%s_%d", prefix, i)
			d := open(t, s, c)
			wg.Go(func() {
				switch err := s.Decide(ctx, c.Tenant, c.CaseID, 1, d, Decision{By: ByCardLimits, Card: c.Card, Limits: limits}); {
				case err == nil:
					mu.Lock()
					won++
					mu.Unlock()
				case !errors.Is(err, ErrOutsideLimits):
					t.Errorf("%s: %v", tenant, err)
				}
			})
		}
		wg.Wait()
		return won
	}
	clear := func() {
		if _, err := s.Pool.Exec(ctx, `DELETE FROM purchase.cases WHERE state <> 'done'`); err != nil {
			t.Fatal(err)
		}
	}
	s.Ceiling = Ceiling{Currency: "EUR", Account: most + 1, All: most * 10}
	if won := both("own", "t_acme", "t_acme"); won != 1 {
		t.Errorf("an account's own stop: %d won", won)
	}
	if won := both("beside", "t_other"); won != 1 {
		t.Errorf("another account, inside its own: %d won", won)
	}
	clear()
	s.Ceiling = Ceiling{Currency: "EUR", Account: most, All: most + 1}
	if won := both("all", "t_acme", "t_other"); won != 1 {
		t.Errorf("everybody's stop: %d won", won)
	}
	clear()
	for name, k := range map[string]Ceiling{"none chosen": {}, "another currency": {Currency: "USD", Account: 1 << 40, All: 1 << 40}} {
		if s.Ceiling = k; !errors.Is(s.Alone(ctx, one, limits), ErrOutsideLimits) {
			t.Errorf("%s: it was decided", name)
		}
	}
}

// Invariant: the bank is told no where the Card that decided a purchase doesn't stand any more
// Category: money
// Attack: the Card is ended, or its owner stops it from buying by itself, after its purchase was leased and its single-use card
// made, and the shop then charges it
// Refused: the charge, and what its owner approved themselves is charged as before
func TestTheBankIsToldNoOnceTheCardIsGone(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	leased := func(id, card string, d Decision) {
		t.Helper()
		c := newCase(t, id)
		if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), d); err != nil {
			t.Fatal(err)
		}
		if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_"+id); !ok || err != nil {
			t.Fatalf("lease: %v %v", ok, err)
		}
		if err := s.AttachCard(ctx, c.Tenant, c.CaseID, 1, card); err != nil {
			t.Fatal(err)
		}
	}
	card := newCase(t, "x").Card
	byCard := Decision{By: ByCardLimits, Card: card, Limits: Limits{AloneUpTo: 100000}}
	leased("pc_stands", "ic_stands", byCard)
	leased("pc_gone", "ic_gone", byCard)
	approved := owner
	approved.Limits.PerDay = 100000
	leased("pc_owner", "ic_owner", approved)
	if got := s.Authorize(ctx, auth("iauth_stands", "ic_stands", 100)); !got.Approved {
		t.Fatalf("while its Card stands: %+v", got)
	}
	// Its owner presses stop once the card is made: the bank's question is the last step left to say no at.
	leased("pc_stopped", "ic_stopped", byCard)
	if err := s.StopAlone(ctx, "t_acme", card.ID); err != nil {
		t.Fatal(err)
	}
	if got := s.Authorize(ctx, auth("iauth_stopped", "ic_stopped", 100)); got.Approved || got.Reason != DeclineCardGone {
		t.Errorf("its owner stopped it: %+v", got)
	}
	if err := s.StartAlone(ctx, "t_acme", card.ID); err != nil {
		t.Fatal(err)
	}
	s.Stands.Card = func(context.Context, string, string) (mandate.Mandate, int, bool, error) {
		return mandate.Mandate{}, 0, false, nil
	}
	if got := s.Authorize(ctx, auth("iauth_gone", "ic_gone", 100)); got.Approved || got.Reason != DeclineCardGone {
		t.Errorf("its Card ended: %+v", got)
	}
	if got := s.Authorize(ctx, auth("iauth_owner", "ic_owner", 100)); !got.Approved {
		t.Errorf("its owner's own approval: %+v", got)
	}
}

// Invariant: of two purchases of the same things at one shop, one is paid at a time, and the second only once the first is known not to be
// Category: money
// Attack: both have their yes before either is paid; the first's answer is then lost, or both are paid in the same moment
// Refused: the second's one execution, for as long as the first is under way or unknown; and the first's too, for good, once its
// person said that it ordered nothing
func TestOfTheSamePurchaseOneIsPaidAtATime(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	approved := func(c Case) {
		t.Helper()
		if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), Decision{By: ByOwner, Signature: "sig_1", ApproverRole: "owner", Card: c.Card, Limits: Limits{PerDay: 1000000}}); err != nil {
			t.Fatal(err)
		}
	}
	two := func(id string) (a, b Case) {
		t.Helper()
		a, b = newCase(t, "pc_"+id+"_a"), newCase(t, "pc_"+id+"_b")
		b.Lines = a.Lines
		approved(a)
		approved(b)
		return a, b
	}
	refused := func(c Case, when string) {
		t.Helper()
		if r, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_"+c.CaseID); ok || !errors.Is(err, ErrUnsettled) || r.State != StateApproved {
			t.Errorf("%s: taken %v, %s, %v; want it refused and left as it was", when, ok, r.State, err)
		}
	}
	a, b := two("lost")
	if _, ok, err := s.Lease(ctx, a.Tenant, a.CaseID, 1, "exe_a"); !ok || err != nil {
		t.Fatalf("the first: %v %v", ok, err)
	}
	refused(b, "while the first is under way")
	if err := s.Finish(ctx, a.Tenant, a.CaseID, 1, "exe_a", OutcomeUnknown, ""); err != nil {
		t.Fatal(err)
	}
	refused(b, "once the first's answer is lost")
	if err := s.OwnerSaid(ctx, a.Tenant, "exe_a", false); err != nil {
		t.Fatal(err)
	}
	if r, ok, err := s.Lease(ctx, a.Tenant, a.CaseID, 1, "exe_a2"); ok || err != nil || r.State != StateNotBought {
		t.Errorf("the first, after its person said it ordered nothing: taken %v, %s, %v", ok, r.State, err)
	}
	if r, ok, err := s.Lease(ctx, b.Tenant, b.CaseID, 1, "exe_b"); !ok || err != nil || r.State != StateExecuting || r.LeaseHolder != "exe_b" {
		t.Errorf("the second, after it: taken %v, %s, %v", ok, r.State, err)
	}
	for i := range 8 {
		a, b := two(fmt.Sprintf("race%d", i))
		var wg sync.WaitGroup
		var won atomic.Int32
		for _, c := range []Case{a, b} {
			wg.Go(func() {
				if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_"+c.CaseID); ok {
					won.Add(1)
				} else if !errors.Is(err, ErrUnsettled) {
					t.Errorf("%s: %v", c.CaseID, err)
				}
			})
		}
		wg.Wait()
		if won.Load() != 1 {
			t.Fatalf("at the same moment: %d of two were taken", won.Load())
		}
	}
	// Something else at the same shop goes on beside it.
	c := newCase(t, "pc_beside")
	approved(c)
	if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_c"); !ok || err != nil {
		t.Errorf("something else: %v %v", ok, err)
	}
}

// Invariant: what somebody asked for once is bought once by itself: the same things, at the same shop, for the same address, that a
// taf bought already in this run wait for its owner, inside its figure too
// Category: money
// Attack: a taf reads that it's bought and pays once more in the same run; or both are decided before either is paid; or a second
// one that was asked for, for another address or in a later run, is held for nothing
// Refused: the second of a run asks, decided in the same transaction as any other; another address, another run, other things, an
// earlier one that bought nothing or whose yes ran out, and a call that names no run are decided as before
func TestTheSameTwiceInOneRunAsks(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	limits := Limits{AloneUpTo: 1000000}
	base := newCase(t, "pc_base")
	boughtFrom(t, s, "pc_known", base.Tenant, base.Merchant.Site)
	made := func(id, run string, change func(*Case)) (Case, string) {
		t.Helper()
		c := base
		c.CaseID, c.Lines = id, append([]Line(nil), base.Lines...)
		if change != nil {
			change(&c)
		}
		digest := open(t, s, c)
		if err := s.KeepOpening(ctx, c.Tenant, c.CaseID, 1, []byte(`{}`), PayPage{Run: run}); err != nil {
			t.Fatal(err)
		}
		return c, digest
	}
	state := func(id, state string, until time.Duration) {
		t.Helper()
		if _, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET state = $2, valid_until = $3 WHERE case_id = $1`, id, state, s.now().Add(until)); err != nil {
			t.Fatal(err)
		}
	}
	made("pc_first", "run_1", nil)
	again, digest := made("pc_again", "run_1", nil)
	elsewhere, _ := made("pc_elsewhere", "run_1", func(c *Case) { c.Delivery.City += " Nord" })
	later, _ := made("pc_later", "run_2", nil)
	more, _ := made("pc_more", "run_1", func(c *Case) { c.Lines[0].Quantity++ })
	noRun, _ := made("pc_norun", "", nil)
	dearer, _ := made("pc_dearer", "run_1", func(c *Case) { c.Reference.Checkout = "chk_other" })
	for _, first := range []struct {
		state string
		until time.Duration
		asks  bool
	}{{StateDone, -time.Hour, true}, {StateApproved, 10 * time.Minute, true}, {StateApproved, -time.Minute, false}, {StateNotBought, -time.Hour, false},
		{StateRefused, -time.Hour, false}, {StateExpired, -time.Hour, false}} {
		state("pc_first", first.state, first.until)
		for name, c := range map[string]Case{"the same": again, "from another checkout": dearer} {
			err := s.Alone(ctx, c, limits)
			if asks := errors.Is(err, ErrOutsideLimits) && errors.Is(err, ErrAgainInRun); asks != first.asks || (!first.asks && err != nil) {
				t.Errorf("after one %s (%s), %s: %v, want asked %v", first.state, first.until, name, err, first.asks)
			}
		}
		for name, c := range map[string]Case{"another address": elsewhere, "a later run": later, "one more of them": more, "no run named": noRun} {
			if err := s.Alone(ctx, c, limits); err != nil {
				t.Errorf("after one %s, %s: %v, want it decided", first.state, name, err)
			}
		}
	}
	// Two that name no run are no run's.
	if _, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET agent_run = '', state = 'done' WHERE case_id = 'pc_first'`); err != nil {
		t.Fatal(err)
	}
	if err := s.Alone(ctx, noRun, limits); err != nil {
		t.Errorf("two with no run: %v", err)
	}
	// Both looked at before either was decided: the decision itself asks again.
	if _, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET agent_run = 'run_1', state = 'held' WHERE case_id = 'pc_first'`); err != nil {
		t.Fatal(err)
	}
	first, err := s.Latest(ctx, base.Tenant, "pc_first")
	if err != nil {
		t.Fatal(err)
	}
	by := Decision{By: ByCardLimits, Card: base.Card, Limits: limits}
	if err := s.Decide(ctx, base.Tenant, "pc_first", 1, first.Digest, by); err != nil {
		t.Fatalf("the first: %v", err)
	}
	if err := s.Decide(ctx, base.Tenant, again.CaseID, 1, digest, by); !errors.Is(err, ErrAgainInRun) {
		t.Errorf("the second of the same moment: %v, want its owner asked", err)
	}
	// Its hold keeps why, and its owner's yes buys it.
	if err := s.Hold(ctx, base.Tenant, again.CaseID, 1, "exc_again", true); err != nil {
		t.Fatal(err)
	}
	if r, err := s.ByException(ctx, base.Tenant, "exc_again"); err != nil || !r.AsksAgain {
		t.Errorf("why it waits: %+v %v", r.AsksAgain, err)
	}
	if err := s.Decide(ctx, base.Tenant, again.CaseID, 1, digest, Decision{By: ByOwner, Card: base.Card, Limits: limits}); err != nil {
		t.Errorf("its owner's yes: %v", err)
	}
}
