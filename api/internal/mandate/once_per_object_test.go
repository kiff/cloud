package mandate_test

import (
	"context"
	"fmt"
	"sync"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Invariant: a count of one call per object only refuses: a refund capped per call with a count of one per charge, for
// ever, and no total of the person's, never runs on its own, whoever wrote the count (the person, or KIFF from the
// tool's data). A count per item is no total, since a fresh charge each time is never counted; a day total runs it
// Category: authority
// Attack: a capped refund on a Card counting once per charge, KIFF's own or the person's, hoping the count stands as
// the total that lets money run, so refunds of fresh charges run unasked without end
// Refused: the refund is held for its owner; the second on a charge is refused at the count; with the person's day
// total beside, it runs
func TestARefundCappedAndOncePerChargeAsks(t *testing.T) {
	trial := func(ms []mandate.Mandate, r mandate.Request, n int64) mandate.Decision {
		t.Helper()
		d, err := mandate.Trial(ms, r, used(n), base)
		if err != nil {
			t.Fatal(err)
		}
		return d
	}
	capped := bounded("card-cap", 500, 0)
	capped.Aggregates = nil
	once := func(origin mandate.Origin) mandate.Mandate {
		m := bounded("card-once", 0, 0)
		m.Grants[0].PerAction = nil
		m.OnExceed = mandate.OnExceedRefuse
		m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "charge"}, Limit: 1, Window: mandate.WindowLifetime, Origin: origin}}
		return m
	}
	refund := func() mandate.Request {
		r := moneyAsk(400)
		r.Resources = map[string]string{"charge": "ch_1"}
		r.Declares = map[string]bool{"charge": true}
		return r
	}
	for _, origin := range []mandate.Origin{mandate.OriginData, ""} {
		ms := []mandate.Mandate{capped, once(origin)}
		if mandate.BoundedMoney(ms, refund(), base) {
			t.Errorf("origin %q: a once-per-charge count read as a total that bounds the money", origin)
		}
		if d := trial(ms, refund(), 0); d.Allowed() {
			t.Errorf("origin %q: €4, capped at €5, once per charge, no total: ran on its own, want it held", origin)
		}
		if d := trial(ms, refund(), 1); d.Allowed() || d.Outcome != mandate.OutcomeLimitReached {
			t.Errorf("origin %q: a second refund on the charge: %s (%s), want refused at the count", origin, d.Outcome, d.Reason)
		}
	}
	// The person's day total beside it bounds the money: then it runs.
	day := bounded("card-day", 500, 5000)
	day.OnExceed = mandate.OnExceedRefuse
	if d := trial([]mandate.Mandate{capped, once(mandate.OriginData), day}, refund(), 0); !d.Allowed() {
		t.Fatalf("with the person's day total: %s (%s), want it runs", d.Outcome, d.Reason)
	}
}

// Invariant: a count of one call per object is taken with the decision, under the Card's lock: of refunds on one charge
// decided at the same moment, one runs and the rest are refused at the count; another charge still runs
// Category: authority
// Attack: two refunds of one charge sent together, each read before the other is drawn, so both pass "once per charge"
// Refused: the Card's lock holds from the read of its usage to the draw (Authorize, lockCards), so the second reads the first
func TestRefundsOfOneChargeAtOnceRunOnce(t *testing.T) {
	m := bounded("card-1", 500, 50000)
	m.OnExceed = mandate.OnExceedRefuse
	m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "charge"}, Limit: 1,
		Window: mandate.WindowLifetime, Origin: mandate.OriginData})
	s := seeded(t, m)
	a := mandate.NewAuthorizer(s, &mutexLocker{}, at(base))
	refund := func(charge string) mandate.Request {
		r := moneyAsk(400)
		r.Resources = map[string]string{"charge": charge}
		r.Declares = map[string]bool{"charge": true}
		return r
	}
	ctx := context.Background()
	const n = 8
	var wg sync.WaitGroup
	outcomes := make([]mandate.Decision, n)
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			d, err := a.Authorize(ctx, "t1", fmt.Sprintf("refund-%d", i), refund("ch_1"))
			if err != nil {
				t.Errorf("refund %d: %v", i, err)
			}
			outcomes[i] = d
		}(i)
	}
	wg.Wait()
	ran := 0
	for i, d := range outcomes {
		switch {
		case d.Allowed():
			ran++
		case d.Outcome != mandate.OutcomeLimitReached:
			t.Errorf("refund %d: %s (%s), want refused at the count", i, d.Outcome, d.Reason)
		}
	}
	if ran != 1 {
		t.Fatalf("%d of %d refunds of one charge sent together ran, want 1", ran, n)
	}
	if d, err := a.Authorize(ctx, "t1", "refund-other", refund("ch_2")); err != nil || !d.Allowed() {
		t.Fatalf("another charge: %v %s (%s), want it runs", err, d.Outcome, d.Reason)
	}
}
