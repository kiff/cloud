package mandate_test

import (
	"context"
	"errors"
	"testing"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
)

// stop is a Card that refuses a refund over perCall and holds no total: "never over €5".
func stop(id string, perCall int64) mandate.Mandate {
	m := bounded(id, perCall, 0)
	m.OnExceed, m.Aggregates = mandate.OnExceedRefuse, nil
	return m
}

// asksEach is a Card that holds every refund for its owner: "ask me each time", a count of 0 a day that comes home.
func asksEach(id string) mandate.Mandate {
	m := bounded(id, 0, 0)
	m.Grants[0].PerAction = nil
	m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 0, Window: mandate.WindowCalendarDay}}
	return m
}

// held says whether d waits for an owner.
func held(d mandate.Decision) bool { return d.Outcome == mandate.OutcomeOwnerRequired }

// Invariant: a Card with no total only ever stops: past its limit a call is refused whatever other Card covers it, and
// under it no call runs because of it: the call asks where another Card asks, runs only as another Card's own total
// lets it, and is refused where every covering Card only stops
// Category: authority
// Attack: a stop signed alone, or beside another stop, hoping every call under its cap runs without end; a write, a
// delete or an irreversible call on a tool the Card calls money; a Card with a wide total beside, hoping it lifts the cap
// Refused: over the cap, refused beside any Card; under it with only stops, refused for every class; beside a Card that
// asks, held; beside one with the person's total, that total decides
func TestACardWithNoTotalOnlyStops(t *testing.T) {
	try := func(ms []mandate.Mandate, r mandate.Request, n int64) mandate.Decision {
		t.Helper()
		d, err := mandate.Trial(ms, r, used(n), base)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	never := stop("card-stop", 500)
	day := bounded("card-day", 10000, 50000)

	// The stop holds whatever else covers the call.
	for name, beside := range map[string][]mandate.Mandate{"alone": nil, "a Card that asks": {asksEach("card-ask")}, "a wide total": {day}, "another stop": {stop("card-stop-2", 900)}} {
		if d := try(append([]mandate.Mandate{never}, beside...), moneyAsk(600), 0); d.Allowed() || held(d) {
			t.Errorf("€6 past a €5 stop, beside %s: allowed %v, held %v (%s), want refused", name, d.Allowed(), held(d), d.Reason)
		}
	}

	// Under it, with no Card but stops, no call runs, whatever it is.
	plain := func(class string) mandate.Request {
		r := moneyAsk(400)
		r.Class, r.OwnerAsk, r.OwnerAskWhy, r.OwnerAskUnlessCounted = class, "", "", false
		return r
	}
	for _, class := range []string{"write", "irreversible", "delete", "money", ""} {
		for _, ms := range [][]mandate.Mandate{{never}, {never, stop("card-stop-2", 900)}} {
			if d := try(ms, plain(class), 0); d.Allowed() || held(d) {
				t.Errorf("%q under the cap, %d stops alone: allowed %v, held %v, want refused", class, len(ms), d.Allowed(), held(d))
			}
		}
	}
	if d := try([]mandate.Mandate{never}, moneyAsk(400), 0); d.Allowed() || held(d) {
		t.Errorf("€4 under a stop alone: allowed %v, held %v, want refused", d.Allowed(), held(d))
	}

	// Beside a Card that asks, it asks.
	if d := try([]mandate.Mandate{never, asksEach("card-ask")}, moneyAsk(400), 0); d.Allowed() || !held(d) {
		t.Errorf("€4 beside a Card that asks: allowed %v, held %v (%s), want held", d.Allowed(), held(d), d.Reason)
	}
	// Beside the person's own total, that total decides: within it the refund runs, past it, it asks.
	if d := try([]mandate.Mandate{never, day}, moneyAsk(400), 0); !d.Allowed() {
		t.Errorf("€4 within the person's day total: %s (%s), want it runs", d.Outcome, d.Reason)
	}
	if d := try([]mandate.Mandate{never, day}, moneyAsk(400), 49900); d.Allowed() || !held(d) {
		t.Errorf("€4 past the person's day total: allowed %v, held %v, want held", d.Allowed(), held(d))
	}
	// A plain write beside a counted Card runs within its count, as it does without the stop.
	counted := bounded("card-count", 0, 0)
	counted.Grants[0].PerAction = nil
	counted.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 3, Window: mandate.WindowCalendarDay}}
	if d := try([]mandate.Mandate{never, counted}, plain("write"), 0); !d.Allowed() {
		t.Errorf("a write within the count beside: %s (%s), want it runs", d.Outcome, d.Reason)
	}
	if d := try([]mandate.Mandate{never, counted}, plain("write"), 3); d.Allowed() {
		t.Error("a write past the count beside ran")
	}
	// An expired Card with a total lends nothing.
	gone := day
	gone.ValidUntil = base
	if d := try([]mandate.Mandate{never, gone}, plain("write"), 0); d.Allowed() || held(d) {
		t.Errorf("beside a Card no longer in force: allowed %v, held %v, want refused", d.Allowed(), held(d))
	}
}

// Invariant: a Card with no total is taken only as a stop on money: it refuses past its limits, and each grant opens
// money, caps each call and buys nothing
// Category: authority
// Attack: a Card with no total and one uncapped grant, one that opens no money, one that comes home past its cap, or one
// that buys, each of which would bound nothing
// Refused: as before, "a mandate with no aggregate bounds nothing"
func TestOnlyAStopOnMoneyIsTakenWithNoTotal(t *testing.T) {
	never := stop("card-stop", 500)
	actions := []domain.ActionSpec{{Name: never.Grants[0].Action, AllowedStates: []string{"PAID"},
		Parameters: []domain.ParameterSpec{{Name: "amount_cents", Type: "integer"}}}}
	if err := mandate.Validate(never, actions); err != nil {
		t.Fatalf("a stop on money: %v", err)
	}
	for name, change := range map[string]func(*mandate.Mandate){
		"no cap":             func(m *mandate.Mandate) { m.Grants[0].PerAction = nil },
		"opens nothing":      func(m *mandate.Mandate) { m.Grants[0].Opens = nil },
		"opens a delete":     func(m *mandate.Mandate) { m.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassDelete}} },
		"comes home":         func(m *mandate.Mandate) { m.OnExceed = mandate.OnExceedOwner },
		"doesn't say":        func(m *mandate.Mandate) { m.OnExceed = mandate.OnExceedKeep },
		"says nothing":       func(m *mandate.Mandate) { m.OnExceed = "" },
		"buys":               func(m *mandate.Mandate) { m.Grants[0].Purchase = &mandate.PurchaseRule{} },
		"one grant uncapped": func(m *mandate.Mandate) { g := m.Grants[0]; g.PerAction = nil; m.Grants = append(m.Grants, g) },
	} {
		m := never
		m.Grants = append([]mandate.Grant(nil), never.Grants...)
		change(&m)
		if err := mandate.Validate(m, actions); !errors.Is(err, mandate.ErrInvalidMandate) {
			t.Errorf("%s: %v, want refused", name, err)
		}
	}
}

// Invariant: a Card already in force with no total decides as it did: only a stop on money, taken since, asks for
// another Card's word
// Category: authority
// Attack: Setup's read Card, written with no total, read as a stop, so a taf can't be set up; or a purchase rule's Card
// Refused: neither is a stop; each still decides its calls
func TestACardKIFFWritesWithNoTotalIsNoStop(t *testing.T) {
	reads := bounded("setup-reads", 500, 0)
	reads.OnExceed, reads.Aggregates, reads.Grants[0].Opens = mandate.OnExceedRefuse, nil, nil
	r := moneyAsk(400)
	r.Class, r.OwnerAsk, r.OwnerAskWhy, r.OwnerAskUnlessCounted = "read", "", "", false
	d, err := mandate.Trial([]mandate.Mandate{reads}, r, used(0), base)
	if err != nil || !d.Allowed() {
		t.Fatalf("a read on Setup's Card: %+v, %v, want it runs", d, err)
	}
	if reads.StopsOnly() {
		t.Error("Setup's read Card is read as a stop")
	}
}

// Invariant: the decision KIFF serves holds a stop as the trial does: alone it refuses every call, and beside a Card
// that asks, a call under it is held
// Category: authority
// Attack: the rule kept in the trial alone, so a stop signed for a payment lets a write on the same tool run for real
// Refused: Authorize refuses it, and holds it beside a Card that asks
func TestAStopIsHeldOnTheDecisionServed(t *testing.T) {
	write := moneyAsk(400)
	write.Class, write.OwnerAsk, write.OwnerAskWhy, write.OwnerAskUnlessCounted = "write", "", "", false
	for name, row := range map[string]struct {
		cards []mandate.Mandate
		want  mandate.Outcome
	}{
		"alone":                   {[]mandate.Mandate{stop("card-stop", 500)}, mandate.OutcomeLimitReached},
		"beside a Card that asks": {[]mandate.Mandate{stop("card-stop", 500), asksEach("card-ask")}, mandate.OutcomeOwnerRequired},
	} {
		st := seeded(t, row.cards[0])
		for _, m := range row.cards[1:] {
			m.TenantID = tenantID
			if err := st.Issue(context.Background(), m, "owner"); err != nil {
				t.Fatal(err)
			}
		}
		a := mandate.NewAuthorizer(st, &mutexLocker{}, at(base))
		d, err := a.Authorize(context.Background(), tenantID, "op-"+name, write)
		if err != nil || d.Outcome != row.want {
			t.Errorf("%s: %s (%s) %v, want %s", name, d.Outcome, d.Reason, err, row.want)
		}
	}
}
