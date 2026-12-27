package mandate_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	. "github.com/kiff/cloud/api/internal/mandate"
)

// countingStore is what a change and the calls around it need of a store.
type countingStore interface {
	Store
	BeginningReader
}

// Invariant: a total begins with what its tools have had inside its window, whichever Cards counted it and in whatever order they're
// read, and what's said before the yes is what it then counts
// Category: money, authority
// Attack: at noon, after six looks, "never more than three a day in all" gives three more; a day of refunds is had twice by a
// change, by a limit split in two, or by going back; "ten, then stop" begins anew each time the Cards are written
func carriedCases(t *testing.T, fresh func(t *testing.T) (countingStore, string)) {
	noon := time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	morning := func(h int) time.Time { return time.Date(2026, 12, 27, h, 0, 0, 0, time.UTC) }
	count := func(limit int64, w Window, actions ...string) Aggregate {
		return Aggregate{Quantity: Quantity{Kind: KindCount, Actions: actions}, Limit: limit, Window: w}
	}
	sum := func(limit int64, w Window, actions ...string) Aggregate {
		return Aggregate{Quantity: Quantity{Kind: KindSum, Parameter: "amount", Actions: actions}, Limit: limit, Window: w}
	}
	type call struct {
		id, action string
		amount     int64
		at         time.Time
	}
	type step struct {
		cards  []Mandate
		ends   []string
		at     time.Time
		before []call // let go before it, on the Cards as they stand
	}
	looks := func(n, from int) (out []call) {
		for i := range n {
			out = append(out, call{fmt.Sprint("look-", from+i), "read_charge", 0, morning(8).Add(time.Duration(i) * time.Minute)})
		}
		return out
	}
	for name, c := range map[string]struct {
		steps  func(card func(id string, as []Aggregate, actions ...string) Mandate) []step
		on     string
		want   Beginning
		thenOK bool // one more look goes
	}{
		"two tools counted together, after six looks": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(7, WindowCalendarDay)}, "read_charge"), card("b", []Aggregate{count(5, WindowCalendarDay)}, "post_message")}, at: morning(7)},
				{cards: []Mandate{card("b", []Aggregate{count(3, WindowCalendarDay)}, "post_message", "read_charge")}, ends: []string{"a"}, at: noon, before: looks(6, 0)}}
		}, "b", Beginning{Used: 6, Calls: 6}, false},
		"the same, on the other Card's id": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(7, WindowCalendarDay)}, "read_charge"), card("b", []Aggregate{count(5, WindowCalendarDay)}, "post_message")}, at: morning(7)},
				{cards: []Mandate{card("a", []Aggregate{count(3, WindowCalendarDay)}, "post_message", "read_charge")}, ends: []string{"b"}, at: noon, before: looks(6, 0)}}
		}, "a", Beginning{Used: 6, Calls: 6}, false},
		"one call under two Cards counts once": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(7, WindowCalendarDay)}, "read_charge"), card("b", []Aggregate{count(50, WindowCalendarDay)}, "read_charge", "post_message")}, at: morning(7)},
				{cards: []Mandate{card("c", []Aggregate{count(9, WindowCalendarDay)}, "post_message", "read_charge")}, ends: []string{"a", "b"}, at: noon, before: looks(2, 0)}}
		}, "c", Beginning{Used: 2, Calls: 2}, true},
		"split in two: each keeps its own": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(9, WindowCalendarDay)}, "read_charge", "post_message")}, at: morning(7)},
				{cards: []Mandate{card("b", []Aggregate{count(3, WindowCalendarDay)}, "read_charge"), card("c", []Aggregate{count(3, WindowCalendarDay)}, "post_message")}, ends: []string{"a"}, at: noon,
					before: append(looks(2, 0), call{"post", "post_message", 0, morning(9)})}}
		}, "b", Beginning{Used: 2, Calls: 2}, true},
		"going back: the ended Card's calls count": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(7, WindowCalendarDay)}, "read_charge")}, at: morning(7)},
				{cards: []Mandate{card("b", []Aggregate{count(50, WindowCalendarDay)}, "read_charge")}, ends: []string{"a"}, at: morning(10), before: looks(3, 0)},
				{cards: []Mandate{card("c", []Aggregate{count(7, WindowCalendarDay)}, "read_charge")}, ends: []string{"b"}, at: noon, before: []call{{"later", "read_charge", 0, morning(11)}}}}
		}, "c", Beginning{Used: 4, Calls: 4}, true},
		"yesterday's calls don't": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(7, WindowCalendarDay)}, "read_charge")}, at: morning(7).AddDate(0, 0, -1)},
				{cards: []Mandate{card("b", []Aggregate{count(7, WindowCalendarDay)}, "read_charge")}, ends: []string{"a"}, at: noon,
					before: []call{{"yesterday", "read_charge", 0, morning(9).AddDate(0, 0, -1)}, {"today", "read_charge", 0, morning(9)}}}}
		}, "b", Beginning{Used: 1, Calls: 1}, true},
		"a sum: 80 euros of refunds, and two calls with no amount": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{sum(10000, WindowCalendarDay)}, "refund"), card("b", []Aggregate{count(9, WindowCalendarDay)}, "pay")}, at: morning(7)},
				{cards: []Mandate{card("c", []Aggregate{sum(10000, WindowCalendarDay)}, "refund", "pay")}, ends: []string{"a", "b"}, at: noon,
					before: []call{{"r1", "refund", 5000, morning(8)}, {"r2", "refund", 3000, morning(9)}, {"p1", "pay", 700, morning(9)}, {"p2", "pay", 800, morning(10)}}}}
		}, "c", Beginning{Used: 8000, Calls: 2, Unknown: 2}, true},
		"a sum where only a count stood": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(9, WindowCalendarDay)}, "refund")}, at: morning(7)},
				{cards: []Mandate{card("b", []Aggregate{sum(10000, WindowCalendarDay)}, "refund")}, ends: []string{"a"}, at: noon, before: []call{{"r1", "refund", 5000, morning(8)}}}}
		}, "b", Beginning{Unknown: 1}, true},
		"two caps with no time in them, now one": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(10, WindowLifetime)}, "read_charge"), card("b", []Aggregate{count(10, WindowLifetime)}, "post_message")}, at: morning(7).AddDate(0, -2, 0)},
				{cards: []Mandate{card("c", []Aggregate{count(10, WindowLifetime)}, "read_charge", "post_message")}, ends: []string{"a", "b"}, at: noon,
					before: []call{{"l1", "read_charge", 0, morning(9).AddDate(0, -1, 0)}, {"l2", "read_charge", 0, morning(9)}, {"m1", "post_message", 0, morning(9)}}}}
		}, "c", Beginning{Used: 3, Calls: 3}, true},
		"a cap with no time that's new begins at the yes": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(9, WindowCalendarDay)}, "read_charge")}, at: morning(7)},
				{cards: []Mandate{card("b", []Aggregate{count(3, WindowLifetime)}, "read_charge")}, ends: []string{"a"}, at: noon, before: looks(6, 0)}}
		}, "b", Beginning{}, true},
		"one that a version had taken away begins anew, and says what it had used": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(40, WindowLifetime)}, "read_charge")}, at: morning(7)},
				{cards: []Mandate{card("b", []Aggregate{count(9, WindowCalendarDay)}, "read_charge")}, ends: []string{"a"}, at: morning(9), before: looks(6, 0)},
				{cards: []Mandate{card("c", []Aggregate{count(40, WindowLifetime)}, "read_charge")}, ends: []string{"b"}, at: noon}}
		}, "c", Beginning{Earlier: 6}, true},
		"KIFF's own ceiling begins with none": {func(card func(string, []Aggregate, ...string) Mandate) []step {
			return []step{{cards: []Mandate{card("a", []Aggregate{count(9, WindowCalendarDay)}, "read_charge")}, at: morning(7)},
				{cards: []Mandate{card("b", []Aggregate{KIFFGuard()}, "read_charge")}, ends: []string{"a"}, at: noon, before: looks(6, 0)}}
		}, "b", Beginning{}, true},
	} {
		t.Run(name, func(t *testing.T) {
			s, tenant := fresh(t)
			ctx := context.Background()
			card := func(id string, as []Aggregate, actions ...string) Mandate {
				m := Mandate{ID: id, TenantID: tenant, Subject: "rae", Domain: "gateway", OnExceed: OnExceedRefuse, Aggregates: as}
				for _, a := range actions {
					m.Grants = append(m.Grants, Grant{Action: a})
				}
				return m
			}
			ask := func(id, action string, amount int64, at time.Time) Decision {
				t.Helper()
				req := Request{Subject: "rae", Domain: "gateway", Action: action}
				if amount > 0 {
					req.Parameters = map[string]int64{"amount": amount}
				}
				d, err := NewAuthorizer(s, nil, func() time.Time { return at }).Authorize(ctx, tenant, id, req)
				if err != nil {
					t.Fatalf("%s: %v", id, err)
				}
				return d
			}
			for i, st := range c.steps(card) {
				for _, k := range st.before {
					if d := ask(k.id, k.action, k.amount, k.at); d.Outcome != OutcomeWithinLimit {
						t.Fatalf("%s before step %d: %+v", k.id, i, d)
					}
				}
				said, err := s.Beginnings(ctx, tenant, st.cards, st.at)
				if err != nil {
					t.Fatal(err)
				}
				if err := s.IssueAll(ctx, st.cards, "ana", nil, st.ends, st.at); err != nil {
					t.Fatal(err)
				}
				for _, m := range st.cards {
					for j, a := range m.Aggregates {
						used, err := ReadLimitBalance(ctx, s, tenant, m, a, st.at, "")
						if err != nil {
							t.Fatal(err)
						}
						if a.Guard() {
							if used.Net != 0 {
								t.Errorf("KIFF's ceiling on %s begins with %d", m.ID, used.Net)
							}
							continue
						}
						if b := said[m.ID][j]; b.Used != used.Net {
							t.Errorf("%s: said %d before the yes, and counts %d", m.ID, b.Used, used.Net)
						}
						if m.ID == c.on && st.at.Equal(noon) {
							b := said[m.ID][j]
							if b.Used != c.want.Used || b.Calls != c.want.Calls || b.Unknown != c.want.Unknown || b.Earlier != c.want.Earlier {
								t.Errorf("%s begins with %+v, want %+v", m.ID, b, c.want)
							}
						}
					}
				}
			}
			if c.on != "" {
				action := "read_charge"
				if c.want.Used == 8000 || name == "a sum where only a count stood" {
					action = "refund"
				}
				amount := int64(0)
				if action == "refund" {
					amount = 2000
				}
				if d := ask("one-more", action, amount, noon.Add(time.Minute)); (d.Outcome == OutcomeWithinLimit) != c.thenOK {
					t.Errorf("one more: %s, want it to go: %v", d.Outcome, c.thenOK)
				}
			}
		})
	}
}

func TestATotalBeginsWithWhatItsToolsHaveHad(t *testing.T) {
	carriedCases(t, func(*testing.T) (countingStore, string) { return NewMemoryStore(), "t1" })
}

// What was counted can't be read: nothing is written, and nothing is said.
func TestNoTotalBeginsWhereWhatWasCountedCantBeRead(t *testing.T) {
	s := NewMemoryStore()
	s.FailDrawsWith(errors.New("no database"))
	m := Mandate{ID: "a", TenantID: "t1", Subject: "rae", Domain: "gateway", Grants: []Grant{{Action: "read_charge"}}, Aggregates: []Aggregate{{Quantity: Quantity{Kind: KindCount}, Limit: 3, Window: WindowCalendarDay}}}
	if err := s.IssueAll(context.Background(), []Mandate{m}, "ana", nil, nil, time.Now()); err == nil {
		t.Error("a Card is written over a count nobody could read")
	}
	if got, _ := s.List(context.Background(), "t1"); len(got) != 0 {
		t.Errorf("written all the same: %v", got)
	}
	if _, err := s.Beginnings(context.Background(), "t1", []Mandate{m}, time.Now()); err == nil {
		t.Error("said to begin with nothing where it can't be read")
	}
}

func TestPostgres_ATotalBeginsWithWhatItsToolsHaveHad(t *testing.T) {
	pool, n := requirePostgres(t), 0
	carriedCases(t, func(t *testing.T) (countingStore, string) {
		n++
		tenant := fmt.Sprint("pg-carried-", n)
		seedTenant(t, pool, tenant)
		for _, table := range []string{"mandate_draws", "mandate_proposal_claims", "mandates"} {
			if _, err := pool.Exec(context.Background(), `DELETE FROM cloud_meta.`+table+` WHERE tenant_id = $1`, tenant); err != nil {
				t.Fatal(err)
			}
		}
		return NewPostgresStore(pool), tenant
	})
}

// Invariant: a call let go while a change is being signed is in the new total
// Category: money, authority
// Attack: a look goes on the Card in force after the change read what was counted, and before it's written; the change ends no Card, so
// only the lock of the holder's others keeps the two apart
func TestPostgres_ACallLetGoAsAChangeIsSignedIsInItsTotal(t *testing.T) {
	pool, ctx, tenant := requirePostgres(t), context.Background(), "pg-carried-race"
	seedTenant(t, pool, tenant)
	for _, table := range []string{"mandate_draws", "mandate_proposal_claims", "mandates"} {
		if _, err := pool.Exec(ctx, `DELETE FROM cloud_meta.`+table+` WHERE tenant_id = $1`, tenant); err != nil {
			t.Fatal(err)
		}
	}
	s, noon := NewPostgresStore(pool), time.Date(2026, 12, 27, 12, 0, 0, 0, time.UTC)
	total := Aggregate{Quantity: Quantity{Kind: KindCount}, Limit: 3, Window: WindowCalendarDay}
	card := func(id string) Mandate {
		return Mandate{ID: id, TenantID: tenant, Subject: "rae", Domain: "gateway", Grants: []Grant{{Action: "read_charge"}}, Aggregates: []Aggregate{total}}
	}
	if err := s.Issue(ctx, card("old"), "ana"); err != nil {
		t.Fatal(err)
	}
	locked, signed := make(chan struct{}), make(chan error, 1)
	go func() {
		<-locked
		signed <- s.IssueAll(ctx, []Mandate{card("new")}, "ana", nil, nil, noon)
	}()
	if err := s.WithCards(ctx, tenant, []string{"old"}, func(tx CardTx) error {
		close(locked)
		time.Sleep(500 * time.Millisecond) // the change is at the lock, or past it
		return tx.RecordAll(ctx, []Draw{{MandateID: "old", TenantID: tenant, Subject: "rae", ProposalID: "between", QuantityKey: "count", Amount: 1, DrawnAt: noon.Add(time.Second),
			Action: "read_charge", Measure: MeasureAttempts, AccountingVersion: CumulativeAccountingVersion, Window: WindowCalendarDay}})
	}); err != nil {
		t.Fatal(err)
	}
	if err := <-signed; err != nil {
		t.Fatal(err)
	}
	if got, err := ReadLimitBalance(ctx, s, tenant, card("new"), total, noon.Add(time.Minute), ""); err != nil || got.Net != 1 {
		t.Errorf("the new total begins with %d, want 1 (%v)", got.Net, err)
	}
}

// A version that's being tried counts from zero each time, as its person is told: neither the live Card's calls nor an earlier try's
// are carried to it.
func TestATryCountsFromZero(t *testing.T) {
	s, ctx := NewMemoryStore(), context.Background()
	total := Aggregate{Quantity: Quantity{Kind: KindCount}, Limit: 3, Window: WindowCalendarDay}
	card := func(id, subject string) Mandate {
		return Mandate{ID: id, TenantID: "t1", Subject: subject, Domain: "gateway", Grants: []Grant{{Action: "read_charge"}}, Aggregates: []Aggregate{total}}
	}
	try := TrialSubject("rae")
	for i, m := range []Mandate{card("live", "rae"), card("live~trial-1", try)} {
		if err := s.IssueAll(ctx, []Mandate{m}, "ana", nil, nil, base); err != nil {
			t.Fatal(err)
		}
		if err := s.RecordAll(ctx, []Draw{{MandateID: m.ID, TenantID: "t1", Subject: m.Subject, ProposalID: fmt.Sprint(i), QuantityKey: "count", Amount: 1, DrawnAt: base, Action: "read_charge", Window: WindowCalendarDay}}); err != nil {
			t.Fatal(err)
		}
	}
	again := card("live~trial-2", try)
	said, err := s.Beginnings(ctx, "t1", []Mandate{again}, base)
	if err != nil || len(said[again.ID]) != 1 || said[again.ID][0].Used != 0 {
		t.Errorf("said to begin with %+v (%v)", said, err)
	}
	if err := s.IssueAll(ctx, []Mandate{again}, "ana", nil, []string{"live~trial-1"}, base); err != nil {
		t.Fatal(err)
	}
	if got, err := ReadLimitBalance(ctx, s, "t1", again, total, base, ""); err != nil || got.Net != 0 {
		t.Errorf("a second try begins with %d (%v)", got.Net, err)
	}
}

// Invariant: room that came back for a call that did nothing is back on the new total too, whether KIFF learned it before the change or
// after it, and what a vendor took beyond the amount counts there
// Category: money
func carriedBack(t *testing.T, s countingStore, tenant string) {
	ctx, at := context.Background(), base
	sum := Aggregate{Quantity: Quantity{Kind: KindSum, Parameter: "amount"}, Limit: 10000, Window: WindowCalendarDay}
	card := func(id string) Mandate {
		return Mandate{ID: id, TenantID: tenant, Subject: "rae", Domain: "gateway", Grants: []Grant{{Action: "refund"}}, Aggregates: []Aggregate{sum}}
	}
	if err := s.Issue(ctx, card("a"), "ana"); err != nil {
		t.Fatal(err)
	}
	for i, id := range []string{"before", "after", "stands"} {
		d, err := NewAuthorizer(s, nil, func() time.Time { return at.Add(time.Duration(i) * time.Second) }).Authorize(ctx, tenant, id, Request{Subject: "rae", Domain: "gateway", Action: "refund", Parameters: map[string]int64{"amount": 1000}})
		if err != nil || d.Outcome != OutcomeWithinLimit {
			t.Fatalf("%s: %+v %v", id, d, err)
		}
	}
	nothing := func(id string, when time.Time) {
		t.Helper()
		if _, err := s.(EffectReleaseStore).ReleaseEffects(ctx, NoEffectEvidence{TenantID: tenant, ProposalID: id, Subject: "rae", Action: "refund", Source: "gateway", EvidenceID: id, Reason: "refused", At: when}); err != nil {
			t.Fatal(err)
		}
	}
	left := func(when time.Time) int64 {
		t.Helper()
		b, err := ReadLimitBalance(ctx, s, tenant, card("b"), sum, when, "")
		if err != nil {
			t.Fatal(err)
		}
		return b.Net
	}
	nothing("before", at.Add(time.Minute))
	if err := s.IssueAll(ctx, []Mandate{card("b")}, "ana", nil, []string{"a"}, at.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}
	if got := left(at.Add(3 * time.Minute)); got != 2000 {
		t.Errorf("begins with %d, want 2000: the one that did nothing had given its room back", got)
	}
	nothing("after", at.Add(4*time.Minute))
	if got := left(at.Add(5 * time.Minute)); got != 1000 {
		t.Errorf("after the second did nothing it counts %d, want 1000", got)
	}
}

func TestRoomThatCameBackIsBackOnTheNewTotal(t *testing.T) {
	carriedBack(t, NewMemoryStore(), "t1")
}

func TestPostgres_RoomThatCameBackIsBackOnTheNewTotal(t *testing.T) {
	pool, tenant := requirePostgres(t), "pg-carried-back"
	seedTenant(t, pool, tenant)
	for _, table := range []string{"mandate_draws", "mandate_proposal_claims", "mandates"} {
		if _, err := pool.Exec(context.Background(), `DELETE FROM cloud_meta.`+table+` WHERE tenant_id = $1`, tenant); err != nil {
			t.Fatal(err)
		}
	}
	carriedBack(t, NewPostgresStore(pool), tenant)
}

// Invariant: a new sum begins with the most that any line knows of each call: what its vendor took beyond the amount is in it, whether
// KIFF learned it before the change or after it, and of two Cards' lines the larger stands
// Category: money
// Attack: a refund of 10 that took 15 is carried as 10; one that a Card counted at 80 and another at none is carried as none; room that
// came back on one Card alone is taken as back; or another agent's payments fill this one's total
func carriedAtTheMost(t *testing.T, s countingStore, tenant string) {
	ctx, noon := context.Background(), base.Add(time.Hour)
	sum := Aggregate{Quantity: Quantity{Kind: KindSum, Parameter: "amount"}, Limit: 100000, Window: WindowCalendarDay}
	count := Aggregate{Quantity: Quantity{Kind: KindCount}, Limit: 50, Window: WindowCalendarDay}
	card := func(id, subject string) Mandate {
		return Mandate{ID: id, TenantID: tenant, Subject: subject, Domain: "gateway", Grants: []Grant{{Action: "refund"}}, Aggregates: []Aggregate{sum, count}}
	}
	must := func(err error) {
		t.Helper()
		if err != nil {
			t.Fatal(err)
		}
	}
	must(s.IssueAll(ctx, []Mandate{card("a", "rae"), card("b", "rae"), card("z", "tom")}, "ana", nil, nil, base))
	line := func(on, subject, call string, amount int64, version int) Draw {
		return Draw{MandateID: on, TenantID: tenant, Subject: subject, ProposalID: call, QuantityKey: sum.Quantity.Key(), Amount: amount, DrawnAt: base.Add(time.Second), Action: "refund",
			Measure: MeasureEffects, AccountingVersion: version, Window: WindowCalendarDay, ChargedLimits: []ChargedLimit{{Measure: MeasureEffects, Window: WindowCalendarDay}}}
	}
	const v = CumulativeAccountingVersion
	must(s.RecordAll(ctx, []Draw{
		line("a", "rae", "took-more", 1000, v),
		line("a", "rae", "first-knows", 8000, v), line("b", "rae", "first-knows", 0, v),
		line("a", "rae", "second-knows", 0, v), line("b", "rae", "second-knows", 600, v),
		line("a", "rae", "back-on-one", 70, v), line("b", "rae", "back-on-one", 70, 0), // its room can't come back on b
		line("a", "rae", "takes-more-later", 5, v),
		line("z", "tom", "toms", 40000, v),
	}))
	took := func(call string, decided, vendor int64, at time.Time) {
		t.Helper()
		out, err := s.(EffectSurchargeStore).SurchargeEffects(ctx, VerifiedEvidence{TenantID: tenant, ProposalID: call, Subject: "rae", Action: "refund", AmountArg: "amount",
			Decided: decided, Vendor: vendor, At: at, Source: "gateway:verify_read"})
		if must(err); len(out) == 0 {
			t.Fatalf("%s: nothing recorded", call)
		}
	}
	took("took-more", 1000, 1500, base.Add(time.Minute))
	back, err := s.(EffectReleaseStore).ReleaseEffects(ctx, NoEffectEvidence{TenantID: tenant, ProposalID: "back-on-one", Subject: "rae", Action: "refund", Source: "gateway", EvidenceID: "back", Reason: "refused",
		At: base.Add(time.Minute)})
	if must(err); len(back) != 1 {
		t.Fatalf("room came back on %d Cards, want one", len(back))
	}

	const want = 1500 + 8000 + 600 + 70 + 5
	next := []Mandate{card("c", "rae"), card("y", "tom")}
	said, err := s.Beginnings(ctx, tenant, next, noon)
	must(err)
	if b := said["c"][0]; b.Used != want || b.Calls != 5 || b.Unknown != 0 {
		t.Errorf("said to begin with %+v, want %d in 5 calls", b, want)
	}
	if b := said["y"][0]; b.Used != 40000 || b.Calls != 1 {
		t.Errorf("the other agent's is said to begin with %+v", b)
	}
	must(s.IssueAll(ctx, next, "ana", nil, []string{"a", "b", "z"}, noon))
	counts := func(m Mandate, a Aggregate, want int64) {
		t.Helper()
		if got, err := ReadLimitBalance(ctx, s, tenant, m, a, noon.Add(3*time.Minute), ""); err != nil || got.Net != want {
			t.Errorf("%s counts %d (%v), want %d", m.ID, got.Net, err, want)
		}
	}
	counts(next[0], sum, want)
	counts(next[0], count, 5)
	counts(next[1], sum, 40000)
	took("takes-more-later", 5, 25, noon.Add(2*time.Minute))
	counts(next[0], sum, want+20)
}

func TestATotalBeginsWithTheMostThatACallTook(t *testing.T) {
	carriedAtTheMost(t, NewMemoryStore(), "t1")
}

func TestPostgres_ATotalBeginsWithTheMostThatACallTook(t *testing.T) {
	pool, tenant := requirePostgres(t), "pg-carried-most"
	seedTenant(t, pool, tenant)
	for _, table := range []string{"mandate_draws", "mandate_proposal_claims", "mandates"} {
		if _, err := pool.Exec(context.Background(), `DELETE FROM cloud_meta.`+table+` WHERE tenant_id = $1`, tenant); err != nil {
			t.Fatal(err)
		}
	}
	carriedAtTheMost(t, NewPostgresStore(pool), tenant)
}
