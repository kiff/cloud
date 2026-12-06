package meter_test

import (
	"context"
	"errors"
	"fmt"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/meter"
)

type voiceRig struct {
	t        *testing.T
	ctx      context.Context
	pool     *pgxpool.Pool
	p        *meter.Postgres
	tenant   string
	from, to time.Time
	n        int
}

func newVoiceRig(t *testing.T) *voiceRig {
	t.Helper()
	pool := fixture(t)
	r := &voiceRig{t: t, ctx: context.Background(), pool: pool, p: meter.NewPostgres(pool),
		tenant: fmt.Sprintf("voice-%d", time.Now().UnixNano()),
		from:   time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC), to: time.Date(2027, 1, 1, 0, 0, 0, 0, time.UTC)}
	if _, err := pool.Exec(r.ctx, `INSERT INTO cloud_meta.tenants VALUES ($1)`, r.tenant); err != nil {
		t.Fatal(err)
	}
	return r
}

// hold makes a hold as the voice session's mint does: under the lock, from
// the period's included seconds and credits.
func (r *voiceRig) hold(made time.Time, creditsLeft int64) (meter.VoiceHold, []byte) {
	r.t.Helper()
	tx, err := r.pool.Begin(r.ctx)
	if err != nil {
		r.t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(r.ctx) }()
	if err := r.p.LockVoice(r.ctx, tx, r.tenant); err != nil {
		r.t.Fatal(err)
	}
	used, err := r.p.VoiceIncludedUsed(r.ctx, r.tenant, r.from)
	if err != nil {
		r.t.Fatal(err)
	}
	c := meter.CapVoice(meter.VoiceCapIn{Kind: meter.BalanceSolo, IncludedUsed: used, CreditsLeft: &creditsLeft})
	if c.Why != "" {
		r.t.Fatalf("hold refused: %s", c.Why)
	}
	r.n++
	key, hash, err := meter.NewVoiceKey()
	if err != nil || key == "" {
		r.t.Fatal(err)
	}
	h := meter.VoiceHold{ID: fmt.Sprintf("vh_%s_%d", r.tenant, r.n), Tenant: r.tenant, Taf: "taf_outlook", Agent: "agt_outlook",
		Subject: "user-abc", Session: "sess-voice", PeriodStart: r.from, PeriodEnd: r.to, Made: made,
		MaxSeconds: c.MaxSeconds, IncludedSeconds: c.IncludedSeconds, HeldCredits: c.HeldCredits}
	if err := r.p.InsertVoiceHold(r.ctx, tx, h, hash); err != nil {
		r.t.Fatal(err)
	}
	if err := tx.Commit(r.ctx); err != nil {
		r.t.Fatal(err)
	}
	return h, hash
}

func (r *voiceRig) included() int64 {
	r.t.Helper()
	used, err := r.p.VoiceIncludedUsed(r.ctx, r.tenant, r.from)
	if err != nil {
		r.t.Fatal(err)
	}
	return used
}

// run is the hold's run row: its credits, when it ended, and how many rows
// it has.
func (r *voiceRig) run(id string) (int64, time.Time, int) {
	r.t.Helper()
	var credits int64
	var ended time.Time
	var n int
	if err := r.pool.QueryRow(r.ctx, `SELECT COALESCE(SUM(credits), 0)::bigint, COALESCE(MAX(ended_at), 'epoch'), count(*)
		 FROM cloud_meta.billable_runs WHERE tenant_id = $1 AND run_id = $2 AND counted AND trigger = 'voice'`,
		r.tenant, meter.VoiceRunID(id)).Scan(&credits, &ended, &n); err != nil {
		r.t.Fatal(err)
	}
	return credits, ended.UTC(), n
}

// A call: its hold takes the included seconds first, then credits for the
// rest; it opens when tafs cloud redeems it; the relay's checks raise its
// count within the clock; its settle gives back the unused included
// seconds, makes its paid part one counted run in the period, and happens
// once, however often it's sent.
func TestAVoiceCallHoldsOpensChecksAndSettles(t *testing.T) {
	r := newVoiceRig(t)
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)

	// 9 of the 10 included minutes used already.
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO cloud_meta.voice_included VALUES ($1, $2, 540)`, r.tenant, r.from); err != nil {
		t.Fatal(err)
	}
	h, key := r.hold(t0, 1000)
	if h.MaxSeconds != 600 || h.IncludedSeconds != 60 || h.HeldCredits != 180 || r.included() != 600 {
		t.Fatalf("hold %+v, included used %d", h, r.included())
	}
	tot, err := r.p.RunTotals(r.ctx, r.tenant, r.from, r.to)
	if err != nil || tot.Held != 180 {
		t.Fatalf("the open hold's credits in the run totals: %d, %v", tot.Held, err)
	}

	if _, err := r.p.CheckVoiceHold(r.ctx, h.ID, key, 10, t0.Add(10*time.Second)); !errors.Is(err, meter.ErrVoiceHoldNotOpened) {
		t.Fatalf("a check before the call opened: %v", err)
	}
	opened := t0.Add(5 * time.Second)
	if v, err := r.p.OpenVoiceHold(r.ctx, h.ID, key, opened); err != nil || v.Opened == nil || !v.Opened.Equal(opened) {
		t.Fatalf("open: %+v %v", v, err)
	}
	if v, err := r.p.OpenVoiceHold(r.ctx, h.ID, key, opened.Add(time.Minute)); err != nil || !v.Opened.Equal(opened) {
		t.Fatalf("opened again: %+v %v", v, err)
	}
	if v, err := r.p.CheckVoiceHold(r.ctx, h.ID, key, 45, opened.Add(45*time.Second)); err != nil || v.LastSeconds != 45 {
		t.Fatalf("check at 45: %+v %v", v, err)
	}
	// A count past the clock stands at the clock; a lower one changes nothing.
	if v, _ := r.p.CheckVoiceHold(r.ctx, h.ID, key, 500, opened.Add(60*time.Second)); v.LastSeconds != 65 {
		t.Fatalf("a count past the clock: %d", v.LastSeconds)
	}
	if v, _ := r.p.CheckVoiceHold(r.ctx, h.ID, key, 20, opened.Add(70*time.Second)); v.LastSeconds != 65 {
		t.Fatalf("a lower count: %d", v.LastSeconds)
	}

	// The call lasted 121 s: 60 included, 61 paid, 21 credits.
	v, err := r.p.SettleVoiceHold(r.ctx, h.ID, key, 121, opened.Add(125*time.Second))
	if err != nil || v.Settled == nil || v.Seconds != 121 || v.Credits != 21 {
		t.Fatalf("settle: %+v %v", v, err)
	}
	if c, ended, n := r.run(h.ID); c != 21 || n != 1 || !ended.Equal(opened.Add(121*time.Second)) {
		t.Fatalf("its run: %d credits, ended %v, %d rows", c, ended, n)
	}
	if r.included() != 600 {
		t.Fatalf("all its included seconds were used, the period's count is %d", r.included())
	}
	// Settled again, with any count: nothing changes, and no second run.
	if v, err := r.p.SettleVoiceHold(r.ctx, h.ID, key, 0, opened.Add(time.Hour)); err != nil || v.Seconds != 121 || v.Credits != 21 {
		t.Fatalf("settled again: %+v %v", v, err)
	}
	if _, _, n := r.run(h.ID); n != 1 {
		t.Fatalf("%d runs after a second settle", n)
	}
	if _, err := r.p.CheckVoiceHold(r.ctx, h.ID, key, 130, opened.Add(130*time.Second)); !errors.Is(err, meter.ErrVoiceHoldSettled) {
		t.Fatalf("a check after the settle: %v", err)
	}
	if tot, _ := r.p.RunTotals(r.ctx, r.tenant, r.from, r.to); tot.Held != 0 || tot.Credits != 21 {
		t.Fatalf("after the settle the totals hold %d and used %d", tot.Held, tot.Credits)
	}
}

// A short call gives its unused included seconds back to its period; a call
// never redeemed settles at 0 and gives them all back.
func TestAVoiceCallGivesBackWhatItDidntUse(t *testing.T) {
	r := newVoiceRig(t)
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	h, key := r.hold(t0, 0)
	if h.IncludedSeconds != 600 || r.included() != 600 {
		t.Fatalf("hold %+v, included %d", h, r.included())
	}
	if _, err := r.p.OpenVoiceHold(r.ctx, h.ID, key, t0); err != nil {
		t.Fatal(err)
	}
	if v, err := r.p.SettleVoiceHold(r.ctx, h.ID, key, 100, t0.Add(100*time.Second)); err != nil || v.Credits != 0 || v.Seconds != 100 {
		t.Fatalf("settle: %+v %v", v, err)
	}
	if r.included() != 100 {
		t.Fatalf("the period's count after a 100 s call: %d", r.included())
	}
	if _, _, n := r.run(h.ID); n != 0 {
		t.Fatal("an included call made a run")
	}

	never, nkey := r.hold(t0.Add(time.Hour), 0)
	if never.IncludedSeconds != 500 {
		t.Fatalf("the next call's included part: %d", never.IncludedSeconds)
	}
	if v, err := r.p.SettleVoiceHold(r.ctx, never.ID, nkey, 300, t0.Add(time.Hour+time.Minute)); err != nil || v.Seconds != 0 {
		t.Fatalf("a call never redeemed, settled with a count: %+v %v", v, err)
	}
	if r.included() != 100 {
		t.Fatalf("after a call never redeemed: %d", r.included())
	}
}

// A call open across the period's end counts in the period it opened in:
// its run ends there, and its unused seconds go back to that period.
func TestAVoiceCallAcrossThePeriodsEndCountsWhereItOpened(t *testing.T) {
	r := newVoiceRig(t)
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO cloud_meta.voice_included VALUES ($1, $2, 600)`, r.tenant, r.from); err != nil {
		t.Fatal(err)
	}
	made := r.to.Add(-10 * time.Second)
	h, key := r.hold(made, 500)
	if h.IncludedSeconds != 0 || h.MaxSeconds != 600 {
		t.Fatalf("hold %+v", h)
	}
	if _, err := r.p.OpenVoiceHold(r.ctx, h.ID, key, made); err != nil {
		t.Fatal(err)
	}
	v, err := r.p.SettleVoiceHold(r.ctx, h.ID, key, 60, made.Add(61*time.Second))
	if err != nil || v.Credits != 20 {
		t.Fatalf("settle: %+v %v", v, err)
	}
	c, ended, n := r.run(h.ID)
	if c != 20 || n != 1 || !ended.Before(r.to) || ended.Before(made) {
		t.Fatalf("its run: %d credits, ended %v (period ends %v)", c, ended, r.to)
	}
	if tot, _ := r.p.RunTotals(r.ctx, r.tenant, r.from, r.to); tot.Credits != 20 {
		t.Fatalf("the period it opened in has %d credits", tot.Credits)
	}
	if tot, _ := r.p.RunTotals(r.ctx, r.tenant, r.to, r.to.AddDate(0, 1, 0)); tot.Credits != 0 {
		t.Fatalf("the next period has %d credits", tot.Credits)
	}
	if used, _ := r.p.VoiceIncludedUsed(r.ctx, r.tenant, r.to); used != 0 {
		t.Fatalf("the next period's count: %d", used)
	}
}

// A hold answers only to its own id and key, together.
func TestAVoiceHoldAnswersOnlyToItsIDAndKey(t *testing.T) {
	r := newVoiceRig(t)
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	a, akey := r.hold(t0, 1000)
	b, bkey := r.hold(t0, 1000)
	for _, c := range []struct {
		name string
		id   string
		key  []byte
	}{
		{"a's id with b's key", a.ID, bkey}, {"b's id with a's key", b.ID, akey}, {"no key", a.ID, nil},
		{"a made-up id", "vh_nope", akey}, {"no id", "", akey},
	} {
		if _, err := r.p.OpenVoiceHold(r.ctx, c.id, c.key, t0); !errors.Is(err, meter.ErrVoiceHoldNotFound) {
			t.Errorf("open, %s: %v", c.name, err)
		}
		if _, err := r.p.SettleVoiceHold(r.ctx, c.id, c.key, 0, t0); !errors.Is(err, meter.ErrVoiceHoldNotFound) {
			t.Errorf("settle, %s: %v", c.name, err)
		}
	}
	if v, err := r.p.SettleVoiceHold(r.ctx, a.ID, akey, 0, t0); err != nil || v.Settled == nil {
		t.Fatalf("a's own settle: %+v %v", v, err)
	}
}

// The sweep settles a hold no check reached for 90 s: a call never opened at
// 0; one opened whose checks never landed at 30 s, not 0; one checked at its
// last count plus 15 s. Fresh holds stay open.
func TestTheSweepSettlesAbandonedVoiceCalls(t *testing.T) {
	r := newVoiceRig(t)
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO cloud_meta.voice_included VALUES ($1, $2, 600)`, r.tenant, r.from); err != nil {
		t.Fatal(err)
	}
	never, nkey := r.hold(t0, 1000)
	unchecked, ukey := r.hold(t0, 1000)
	if _, err := r.p.OpenVoiceHold(r.ctx, unchecked.ID, ukey, t0); err != nil {
		t.Fatal(err)
	}
	checked, ckey := r.hold(t0, 1000)
	if _, err := r.p.OpenVoiceHold(r.ctx, checked.ID, ckey, t0); err != nil {
		t.Fatal(err)
	}
	if _, err := r.p.CheckVoiceHold(r.ctx, checked.ID, ckey, 100, t0.Add(100*time.Second)); err != nil {
		t.Fatal(err)
	}
	fresh, fkey := r.hold(t0.Add(150*time.Second), 1000)

	if _, err := r.p.SweepVoiceHolds(r.ctx, t0.Add(200*time.Second)); err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		name    string
		h       meter.VoiceHold
		key     []byte
		seconds int64
	}{{"never opened", never, nkey, 0}, {"opened, no check landed", unchecked, ukey, 30}, {"checked at 100", checked, ckey, 115}} {
		v, err := r.p.SettleVoiceHold(r.ctx, c.h.ID, c.key, 999, t0.Add(time.Hour))
		if err != nil || v.Settled == nil || v.Seconds != c.seconds || v.Credits != meter.VoiceCredits(c.seconds) {
			t.Errorf("%s: %+v %v, want %d s", c.name, v, err, c.seconds)
		}
	}
	if _, err := r.p.CheckVoiceHold(r.ctx, fresh.ID, fkey, 0, t0.Add(200*time.Second)); !errors.Is(err, meter.ErrVoiceHoldNotOpened) {
		t.Errorf("a fresh hold was swept: %v", err)
	}
}

// Settled holds go 30 days after their settle, and a period's count 62
// days after the period starts.
func TestVoiceRecordsArePruned(t *testing.T) {
	r := newVoiceRig(t)
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	old, okey := r.hold(t0, 1000)
	if _, err := r.p.SettleVoiceHold(r.ctx, old.ID, okey, 0, t0); err != nil {
		t.Fatal(err)
	}
	recent, rkey := r.hold(t0, 1000)
	if _, err := r.p.SettleVoiceHold(r.ctx, recent.ID, rkey, 0, t0.Add(10*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	open, _ := r.hold(t0, 1000)
	prev := r.from.AddDate(0, -2, 0)
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO cloud_meta.voice_included VALUES ($1, $2, 300)`, r.tenant, prev); err != nil {
		t.Fatal(err)
	}
	if err := r.p.PruneVoice(r.ctx, t0.Add(35*24*time.Hour)); err != nil {
		t.Fatal(err)
	}
	var ids []string
	rows, _ := r.pool.Query(r.ctx, `SELECT id FROM cloud_meta.voice_holds WHERE tenant_id = $1 ORDER BY id`, r.tenant)
	for rows.Next() {
		var id string
		_ = rows.Scan(&id)
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 2 || ids[0] != recent.ID || ids[1] != open.ID {
		t.Fatalf("holds kept: %v", ids)
	}
	if used, _ := r.p.VoiceIncludedUsed(r.ctx, r.tenant, prev); used != 0 {
		t.Fatalf("a period started more than 62 days ago kept its count: %d", used)
	}
	if r.included() == 0 {
		t.Fatal("the current period's count was pruned")
	}
}

// A settle never counts below what a check already took: a call checked at
// 300 s and then settled at 0 (an end whose count was lost) settles at 300 s.
func TestAVoiceCallSettlesNoLowerThanItsLastCheck(t *testing.T) {
	r := newVoiceRig(t)
	t0 := time.Date(2026, 12, 6, 12, 0, 0, 0, time.UTC)
	if _, err := r.pool.Exec(r.ctx, `INSERT INTO cloud_meta.voice_included VALUES ($1, $2, 600)`, r.tenant, r.from); err != nil {
		t.Fatal(err)
	}
	h, key := r.hold(t0, 1000)
	if _, err := r.p.OpenVoiceHold(r.ctx, h.ID, key, t0); err != nil {
		t.Fatal(err)
	}
	if v, err := r.p.CheckVoiceHold(r.ctx, h.ID, key, 300, t0.Add(300*time.Second)); err != nil || v.LastSeconds != 300 {
		t.Fatalf("check at 300: %+v %v", v, err)
	}
	v, err := r.p.SettleVoiceHold(r.ctx, h.ID, key, 0, t0.Add(310*time.Second))
	if err != nil || v.Seconds != 300 || v.Credits != 100 {
		t.Fatalf("settled at 0 after a check at 300: %+v %v", v, err)
	}
	if c, _, n := r.run(h.ID); c != 100 || n != 1 {
		t.Fatalf("its run: %d credits, %d rows", c, n)
	}
}
