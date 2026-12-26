package meter_test

import (
	"context"
	"fmt"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/meter"
)

func makingRig(t *testing.T, tenants ...string) *meter.Postgres {
	t.Helper()
	pool := fixture(t)
	for _, id := range tenants {
		if _, err := pool.Exec(context.Background(), `INSERT INTO cloud_meta.tenants VALUES ($1) ON CONFLICT DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}
	return meter.NewPostgres(pool)
}

func ended(t *testing.T, m *meter.Postgres, tenant, run string, noPlan bool, at time.Time, cost int64) meter.RunEntry {
	t.Helper()
	e, fresh, err := m.KeepRun(context.Background(), meter.RunReport{Tenant: tenant, Run: run, Agent: "setup", RuntimeAgent: "setup", Setup: true, NoPlan: noPlan,
		Started: at.Add(-time.Minute), Ended: at, CostMicroUSD: cost, Status: "COMPLETED"}, at.Add(-48*time.Hour), at.Add(48*time.Hour))
	if err != nil || !fresh {
		t.Fatalf("report %s: fresh %v, %v", run, fresh, err)
	}
	return e
}

// Invariant: what KIFF pays for in a day never passes the ceiling, however many runs start at once
// Category: money
// Attack: many runs begun together all read the same sum, since a run's cost is known only when it ends
// Refused: with room for one, one starts, and the others are told that it's running
func TestManyRunsAtOnceTakeOneRoom(t *testing.T) {
	m := makingRig(t, "t-mk-many")
	day := time.Date(2026, 11, 21, 9, 0, 0, 0, time.UTC)
	c := meter.Making{Account: 1_000, All: 1_000_000, Run: 1_000}
	var mu sync.Mutex
	var wg sync.WaitGroup
	started, running := 0, 0
	for i := range 12 {
		wg.Go(func() {
			h, err := m.HoldMaking(context.Background(), "t-mk-many", fmt.Sprintf("run-%d", i), c, day)
			mu.Lock()
			defer mu.Unlock()
			if err != nil {
				t.Error(err)
			} else if h.MicroUSD > 0 {
				started++
			} else if h.Running {
				running++
			}
		})
	}
	wg.Wait()
	if started != 1 || running != 11 {
		t.Fatalf("%d started and %d were told to wait, want 1 and 11", started, running)
	}
}

// Invariant: past the ceiling the run doesn't start; another account can't go round it, and the next day is a new one
// Category: money
// Attack: a second account, a run asked for again, or one left open to take everyone's day
// Refused: everyone's sum holds the second account; the same run holds once; what never reports counts on its own day alone
func TestPastTheCeilingNothingStarts(t *testing.T) {
	ctx := context.Background()
	m := makingRig(t, "t-mk-a", "t-mk-b")
	day := time.Date(2026, 11, 23, 9, 0, 0, 0, time.UTC)
	c := meter.Making{Account: 1_000, All: 1_500, Run: 600}
	hold := func(tenant, run string, at time.Time) meter.MakingHold {
		t.Helper()
		h, err := m.HoldMaking(ctx, tenant, run, c, at)
		if err != nil {
			t.Fatal(err)
		}
		return h
	}
	if h := hold("t-mk-a", "a1", day); h != (meter.MakingHold{MicroUSD: 600}) {
		t.Fatalf("the first: %+v", h)
	}
	if h := hold("t-mk-a", "a1", day); h.MicroUSD != 600 {
		t.Fatalf("the same run asking again: %+v", h)
	}
	if h := hold("t-mk-a", "a2", day); h.MicroUSD != 400 || h.Last {
		t.Fatalf("what's left of the account's: %+v", h)
	}
	if h := hold("t-mk-a", "a3", day); h.MicroUSD != 0 || !h.Running {
		t.Fatalf("a third, while two hold it all: %+v", h)
	}
	// Each report puts the real cost in its hold's place: 900 of the account's 1,000.
	if e := ended(t, m, "t-mk-a", "a1", true, day.Add(time.Hour), 500); !e.OnKIFF || e.Counted {
		t.Fatalf("a run under the ceiling: %+v", e)
	}
	// On a plan by the time it ended, and still KIFF's: it was let start so.
	if e := ended(t, m, "t-mk-a", "a2", false, day.Add(time.Hour), 400); !e.OnKIFF || e.Counted {
		t.Fatalf("a plan bought while it went: %+v", e)
	}
	if h := hold("t-mk-a", "a4", day.Add(2*time.Hour)); h != (meter.MakingHold{MicroUSD: 100, Last: true}) {
		t.Fatalf("the last of the account's day: %+v", h)
	}
	ended(t, m, "t-mk-a", "a4", true, day.Add(3*time.Hour), 100)
	if h := hold("t-mk-a", "a5", day.Add(4*time.Hour)); h.MicroUSD != 0 || h.Running {
		t.Fatalf("past the account's: %+v", h)
	}
	// Everyone's: 500 are left of 1,500, whatever the second account's own says.
	if h := hold("t-mk-b", "b1", day.Add(4*time.Hour)); h.MicroUSD != 500 {
		t.Fatalf("a second account: %+v", h)
	}
	if h := hold("t-mk-b", "b2", day.Add(5*time.Hour)); h.MicroUSD != 0 || !h.Running {
		t.Fatalf("past everyone's: %+v", h)
	}
	// b1 never reports: tomorrow is whole again.
	if h := hold("t-mk-b", "b3", day.Add(24*time.Hour)); h.MicroUSD != 600 {
		t.Fatalf("the next day: %+v", h)
	}
	if _, err := m.HoldMaking(ctx, "t-mk-a", "", c, day); err == nil {
		t.Fatal("a run with no name can't be settled, and was let through")
	}
}

// Invariant: what a run cost KIFF is in the day's count, though its runtime let its hold go before it began
// Category: money
// Attack: a message's hold is let go, and the message then starts its run by the same name, before or after the letting go
// arrives: its cost is dropped as a second report, or charged to its person, whom KIFF said it would pay for
// Refused: a report that it never began keeps no real one out, KIFF still pays, and a real report is never taken away by one
func TestAHoldLetGoKeepsNoRealReportOut(t *testing.T) {
	ctx := context.Background()
	m := makingRig(t, "t-mk-go")
	day := time.Date(2026, 11, 25, 9, 0, 0, 0, time.UTC)
	c := meter.Making{Account: 1_000, All: 1_000_000, Run: 600}
	hold := func(run string, want int64) {
		t.Helper()
		if h, err := m.HoldMaking(ctx, "t-mk-go", run, c, day); err != nil || h.MicroUSD != want {
			t.Fatalf("%s held %+v, %v; want %d", run, h, err, want)
		}
	}
	letGo := func(run string) (meter.RunEntry, bool) {
		t.Helper()
		e, fresh, err := m.KeepRun(ctx, meter.RunReport{Tenant: "t-mk-go", Run: run, Agent: "setup", RuntimeAgent: "setup", Setup: true, Started: day, Ended: day, Status: "CANCELLED"},
			day.Add(-48*time.Hour), day.Add(48*time.Hour))
		if err != nil {
			t.Fatal(err)
		}
		return e, fresh
	}
	// Its coach's fair use is gone, so a run KIFF doesn't pay for is the person's.
	spent := int64(meter.SetupAllowanceMicroUSD)
	if e := ended(t, m, "t-mk-go", "before", false, day.Add(-24*time.Hour), spent); e.Counted {
		t.Fatalf("within fair use: %+v", e)
	}
	// Let go, then begun by the same name.
	hold("line", 600)
	letGo("line")
	hold("line", 600) // the room is back
	if e := ended(t, m, "t-mk-go", "line", false, day.Add(time.Hour), 300); !e.OnKIFF || e.Counted || e.CostMicroUSD != 300 {
		t.Fatalf("begun after it was let go: %+v", e)
	}
	// Begun, and the letting go arrives while it's at work.
	hold("late", 600)
	letGo("late")
	if e := ended(t, m, "t-mk-go", "late", false, day.Add(2*time.Hour), 200); !e.OnKIFF || e.Counted || e.CostMicroUSD != 200 {
		t.Fatalf("let go while it was at work: %+v", e)
	}
	// And after its report: nothing is taken away, by that or by a second report.
	if e, fresh := letGo("late"); fresh || e.CostMicroUSD != 200 {
		t.Fatalf("let go after its report: %+v, fresh %v", e, fresh)
	}
	if own, _, err := m.MakingSpent(ctx, "t-mk-go", day); err != nil || own != 500 {
		t.Fatalf("the day's count: %d, %v; want 500", own, err)
	}
}

// What KIFF is told by is the day's (UTC), an account's own and everyone's:
// never a run a plan paid for, nor another day's.
func TestMakingSpentIsTheDays(t *testing.T) {
	ctx := context.Background()
	m := makingRig(t, "t-ms-a", "t-ms-b")
	day := time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC)
	ended(t, m, "t-ms-a", "the day's first instant", true, day, 500_000)
	ended(t, m, "t-ms-a", "its last", true, day.Add(24*time.Hour-time.Second), 20_000)
	ended(t, m, "t-ms-a", "the day before", true, day.Add(-time.Second), 7_000)
	ended(t, m, "t-ms-a", "the day after", true, day.Add(24*time.Hour), 9_000)
	ended(t, m, "t-ms-a", "on a plan", false, day.Add(time.Hour), 11_000)
	ended(t, m, "t-ms-b", "another account's", true, day.Add(time.Hour), 3_000)
	for _, at := range []time.Time{day, day.Add(13 * time.Hour), day.Add(23 * time.Hour).In(time.FixedZone("Paris", 3600))} {
		if account, all, err := m.MakingSpent(ctx, "t-ms-a", at); err != nil || account != 520_000 || all != 523_000 {
			t.Fatalf("at %v: the account's %d, everyone's %d, %v", at, account, all, err)
		}
	}
}
