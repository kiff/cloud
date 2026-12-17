package mandate_test

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// A revision keeps a total's extra room only on the total that measures the
// same thing over the same window: room granted per day isn't room per hour,
// room on attempts isn't room on effects, and room on an amount isn't room on
// a count.
func TestARevisionKeepsExtraRoomOnlyOnTheSameTotal(t *testing.T) {
	ctx := context.Background()
	for name, c := range map[string]struct {
		change func(*mandate.Aggregate)
		kept   bool
	}{
		"limit changed":   {func(a *mandate.Aggregate) { a.Limit = 400000 }, true},
		"window changed":  {func(a *mandate.Aggregate) { a.Window = mandate.WindowRollingHour }, false},
		"measure changed": {func(a *mandate.Aggregate) { a.Measure = mandate.MeasureAttempts }, false},
		// A count over the same window and measure isn't the sum it replaces:
		// room granted on the amount never lands on a number of calls.
		"quantity changed": {func(a *mandate.Aggregate) { a.Quantity = mandate.Quantity{Kind: mandate.KindCount}; a.Limit = 20 }, false},
	} {
		t.Run(name, func(t *testing.T) {
			s := mandate.NewMemoryStore()
			s.SetClock(at(base))
			m := homeCard("a", 50000, 500000)
			m.Aggregates[0].Window = mandate.WindowCalendarDay
			m.Aggregates[0].Measure = mandate.MeasureEffects
			if err := s.Issue(ctx, m, "owner"); err != nil {
				t.Fatal(err)
			}
			req := mandate.RoomRequest{ID: "grant-1", Quantity: m.Aggregates[0].Quantity.Key(), Measure: mandate.MeasureEffects, Window: mandate.WindowCalendarDay, Amount: 10000, Duration: mandate.RoomPermanent}
			if _, err := s.GrantRoom(ctx, tenantID, "a", req, "owner", base); err != nil {
				t.Fatal(err)
			}
			revised := homeCard("a", 50000, 500000)
			revised.Aggregates[0].Window = mandate.WindowCalendarDay
			revised.Aggregates[0].Measure = mandate.MeasureEffects
			c.change(&revised.Aggregates[0])
			if err := s.Issue(ctx, revised, "owner"); err != nil {
				t.Fatal(err)
			}
			ms, err := s.List(ctx, tenantID)
			if err != nil || len(ms) != 1 {
				t.Fatal(ms, err)
			}
			if got := len(ms[0].Aggregates[0].ExtraRoom) > 0; got != c.kept {
				t.Fatalf("room kept = %v, want %v: %+v", got, c.kept, ms[0].Aggregates[0])
			}
		})
	}
}
