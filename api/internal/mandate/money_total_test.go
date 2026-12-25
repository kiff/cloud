package mandate_test

import (
	"sync"
	"testing"

	"github.com/kiff/cloud/api/internal/idempotency"
	"github.com/kiff/cloud/api/internal/mandate"
)

// inEuros says every amount is in euros, as a connection that names its currency does.
func inEuros(string, string) string { return "EUR" }

// weekly is a Card that opens money within its bounds, with a total of cents in any 7 days and no cap on each payment,
// signed now.
func weekly(id, onExceed string, cents int64, change ...func(*mandate.Mandate)) mandate.Mandate {
	m := bounded(id, 0, cents)
	m.OnExceed, m.Grants[0].PerAction = onExceed, nil
	m.Aggregates = []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}, Limit: cents, Window: mandate.WindowRollingWeek}}
	for _, f := range change {
		f(&m)
	}
	return mandate.AsSignedNow(m, inEuros)
}

// Invariant: "€200 a week" is enough by itself: each payment inside it runs, and one past it asks or stops, as the
// person said; nothing less than a total of theirs in the payment's own amount lets one run
// Category: authority
// Attack: a payment run on a count alone, on KIFF's ceiling, on a total for each item or of 0, on a total in another
// amount, or with no amount KIFF can read; or on a Card signed when it said each call asks
// Refused: each asks (or is refused, on a Card that stops)
func TestAWeeksTotalLetsPaymentsRunInsideIt(t *testing.T) {
	const runs, asks, stops = mandate.OutcomeWithinLimit, mandate.OutcomeOwnerRequired, mandate.OutcomeLimitReached
	home, stop := mandate.OnExceedOwner, mandate.OnExceedRefuse
	total := func(a mandate.Aggregate) func(*mandate.Mandate) {
		return func(m *mandate.Mandate) { m.Aggregates = []mandate.Aggregate{a} }
	}
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}
	count := mandate.Quantity{Kind: mandate.KindCount}
	perInvoice, fee := sum, sum
	perInvoice.Per, fee.Parameter = "invoice", "fee_cents"
	before := weekly("c", home, 20000)
	before.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}
	unread := moneyAsk(2000)
	unread.Uncountable = map[string]bool{"amount_cents": true}
	none := moneyAsk(2000)
	none.Parameters = nil
	unnamed := func(string, string) string { return "" }
	in := func(unit string) mandate.Request { r := moneyAsk(2000); r.AmountUnit = unit; return r }
	unbound := moneyAsk(2000)
	unbound.ReachesUnbound, unbound.ReachesBy = true, "to"
	one := func(m mandate.Mandate) []mandate.Mandate { return []mandate.Mandate{m} }
	for name, row := range map[string]struct {
		cards []mandate.Mandate
		req   mandate.Request
		used  int64
		want  mandate.Outcome
	}{
		"inside, then ask":            {one(weekly("c", home, 20000)), moneyAsk(2000), 0, runs},
		"the last cent, then ask":     {one(weekly("c", home, 20000)), moneyAsk(2000), 18000, runs},
		"a cent past, then ask":       {one(weekly("c", home, 20000)), moneyAsk(2001), 18000, asks},
		"inside, then stop":           {one(weekly("c", stop, 20000)), moneyAsk(2000), 0, runs},
		"the whole week in one":       {one(weekly("c", stop, 20000)), moneyAsk(20000), 0, runs},
		"a cent past, then stop":      {one(weekly("c", stop, 20000)), moneyAsk(2001), 18000, stops},
		"beside a Card with no total": {[]mandate.Mandate{weekly("c", home, 20000), weekly("d", home, 0, total(mandate.KIFFGuard()))}, moneyAsk(2000), 0, runs},
		"two totals, past one":        {[]mandate.Mandate{weekly("c", home, 20000), weekly("d", stop, 1000)}, moneyAsk(2000), 0, stops},

		"signed when it said each asks":                  {one(before), moneyAsk(2000), 0, asks},
		"three an hour alone":                            {one(weekly("c", home, 0, total(mandate.Aggregate{Quantity: count, Limit: 3, Window: mandate.WindowRollingHour}))), moneyAsk(2000), 0, asks},
		"KIFF's ceiling alone":                           {one(weekly("c", home, 0, total(mandate.KIFFGuard()))), moneyAsk(2000), 0, asks},
		"a total for each invoice":                       {one(weekly("c", home, 0, total(mandate.Aggregate{Quantity: perInvoice, Limit: 20000, Window: mandate.WindowRollingWeek}))), moneyAsk(2000), 0, asks},
		"a total in another amount":                      {one(weekly("c", home, 0, total(mandate.Aggregate{Quantity: fee, Limit: 20000, Window: mandate.WindowRollingWeek}))), moneyAsk(2000), 0, asks},
		"an amount that can't be read":                   {one(weekly("c", home, 20000)), unread, 0, asks},
		"signed with no currency known, still none":      {one(mandate.AsSignedNow(weekly("c", home, 20000), unnamed)), in(""), 0, asks},
		"signed with no currency known, then one named":  {one(mandate.AsSignedNow(weekly("c", home, 20000), unnamed)), in("EUR"), 0, asks},
		"signed in euros, the connection names none now": {one(weekly("c", home, 20000)), in(""), 0, asks},
		"signed in euros, the connection counts dollars": {one(weekly("c", home, 20000)), in("USD"), 0, asks},
		"it can pay someone the Card doesn't name":       {one(weekly("c", home, 20000)), unbound, 0, asks},
		"no amount on the payment":                       {one(weekly("c", home, 20000)), none, 0, asks},
	} {
		d, err := mandate.Trial(row.cards, row.req, used(row.used), base)
		if err != nil {
			t.Errorf("%s: %v", name, err)
			continue
		}
		if d.Outcome != row.want && !(row.want == asks && !d.Allowed()) {
			t.Errorf("%s: %s (%s), want %s", name, d.Outcome, d.Reason, row.want)
		}
	}
	// A count beside the total never stands in for an amount KIFF can't read.
	both := weekly("c", home, 20000, func(m *mandate.Mandate) {
		m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: count, Limit: 10, Window: mandate.WindowCalendarDay})
	})
	if !mandate.BoundedMoney(one(both), moneyAsk(2000), base) {
		t.Error("ten a day and €200 a week: not bounded")
	}
	// Nor does a limit on each payment, beside a total or a count, bound one in a currency nobody knows.
	for name, more := range map[string]mandate.Aggregate{"a total": both.Aggregates[0], "a count": {Quantity: count, Limit: 10, Window: mandate.WindowCalendarDay}} {
		each := weekly("c", home, 0, total(more), func(m *mandate.Mandate) {
			m.Grants[0].PerAction = []mandate.PerActionLimit{{Quantity: both.Aggregates[0].Quantity, Max: 5000}}
		})
		for unit, want := range map[string]bool{"EUR": true, "": false} {
			if got := mandate.BoundedMoney(one(each), in(unit), base); got != want {
				t.Errorf("€50 each beside %s, the payment in %q: bounded %v, want %v", name, unit, got, want)
			}
		}
	}
	for name, req := range map[string]mandate.Request{"can't be read": unread, "isn't on the payment": none} {
		if mandate.BoundedMoney(one(both), req, base) {
			t.Errorf("an amount that %s is bounded by the count beside the total", name)
		}
	}
}

// Invariant: payments at once draw on the week's total one by one
// Category: concurrency
// Attack: ten payments of €40 at once under €200 a week, each checked before any is counted
// Refused: five run; the rest are stopped
func TestPaymentsAtOnceStayInsideTheWeek(t *testing.T) {
	paymentsAtOnce(t, mandate.NewMemoryStore(), &mutexLocker{}, tenantID)
}

// The same on Postgres, held by the lock production holds a Card with, on a pool of its own as there.
func TestPostgres_PaymentsAtOnceStayInsideTheWeek(t *testing.T) {
	const tenant = "pg-week-at-once"
	pool, locks := requirePostgres(t), requirePostgres(t)
	seedTenant(t, pool, tenant)
	for _, table := range []string{"mandate_draws", "mandate_proposal_claims"} {
		if _, err := pool.Exec(t.Context(), "DELETE FROM cloud_meta."+table+" WHERE tenant_id = $1", tenant); err != nil {
			t.Fatal(err)
		}
	}
	paymentsAtOnce(t, mandate.NewPostgresStore(pool), idempotency.NewAdvisoryLocker(locks), tenant)
}

// paymentsAtOnce makes ten payments of €40 at once under €200 a week.
func paymentsAtOnce(t *testing.T, s mandate.Store, locker mandate.Locker, tenantID string) {
	t.Helper()
	if err := s.Issue(t.Context(), weekly("c", mandate.OnExceedRefuse, 20000, func(m *mandate.Mandate) { m.TenantID = tenantID }), "owner@x"); err != nil {
		t.Fatal(err)
	}
	a := mandate.NewAuthorizer(s, locker, at(base))
	var mu sync.Mutex
	var wg sync.WaitGroup
	ran := 0
	for i := range 10 {
		wg.Go(func() {
			d, err := a.Authorize(t.Context(), tenantID, "p-week-"+string(rune('a'+i)), moneyAsk(4000))
			mu.Lock()
			defer mu.Unlock()
			if err != nil || !d.Allowed() && d.Outcome != mandate.OutcomeLimitReached {
				t.Errorf("payment %d: %+v %v", i, d, err)
			}
			if d.Allowed() {
				ran++
			}
		})
	}
	wg.Wait()
	if ran != 5 {
		t.Errorf("%d payments of €40 ran under €200 a week, want 5", ran)
	}
}

// Invariant: signing again a Card that said each payment asks, so that they run inside its total, is a widening
// Category: authority
// Attack: a Card with a week's total, signed when it asked each time, is issued again with the same terms by a tap, and
// its payments start to run
// Refused: it reads as opening money, which only the approval key confirms; a Card signed with a cap changes nothing
func TestSigningAWeeksTotalAgainIsAWidening(t *testing.T) {
	now := weekly("c", mandate.OnExceedOwner, 20000)
	before := now
	before.Grants = []mandate.Grant{now.Grants[0]}
	before.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}
	if ws := mandate.Widens(&before, now); len(ws) != 1 || ws[0].Kind != "opens" {
		t.Errorf("signed again: %+v, want it reads as opening money", ws)
	}
	if ws := mandate.Widens(&now, now); len(ws) != 0 {
		t.Errorf("unchanged: %+v", ws)
	}
	dollars := mandate.AsSignedNow(now, func(string, string) string { return "USD" })
	if ws := mandate.Widens(&now, dollars); len(ws) != 1 {
		t.Errorf("signed again in another currency: %+v, want it reads as opening money", ws)
	}
	tighter := now
	tighter.Grants = []mandate.Grant{now.Grants[0]}
	tighter.Grants[0].PerAction = bounded("c", 5000, 20000).Grants[0].PerAction
	tighter.Grants[0].Opens = []mandate.Opening{{Class: mandate.ClassMoney, Within: true}}
	if ws := mandate.Widens(&now, tighter); len(ws) != 0 {
		t.Errorf("a cap added on each payment: %+v, want no widening", ws)
	}
	capped := bounded("c", 500, 5000)
	if ws := mandate.Widens(&capped, mandate.AsSignedNow(capped, inEuros)); len(ws) != 0 || mandate.AsSignedNow(capped, inEuros).Grants[0].Opens[0].Total != "" {
		t.Errorf("with a cap on each payment: %+v", ws)
	}
}
