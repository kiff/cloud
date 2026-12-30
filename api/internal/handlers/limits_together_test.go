package handlers

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// countedReads is a store that says how its Cards' limits were read: together, or one Card at a time.
type countedReads struct {
	*mandate.MemoryStore
	fails           error
	together, alone int
}

func (c *countedReads) ReadLimits(ctx context.Context, tenant string, asks []mandate.LimitsAsk, now time.Time) ([]mandate.LimitsRead, error) {
	c.together++
	if c.fails != nil {
		return nil, c.fails
	}
	return c.MemoryStore.ReadLimits(ctx, tenant, asks, now)
}

func (c *countedReads) WarningHistory(ctx context.Context, tenant, id string, since, until time.Time) (mandate.WarningHistory, error) {
	c.alone++
	return c.MemoryStore.WarningHistory(ctx, tenant, id, since, until)
}

func (c *countedReads) Draws(ctx context.Context, tenant, id string, since time.Time) ([]mandate.Draw, error) {
	c.alone++
	return c.MemoryStore.Draws(ctx, tenant, id, since)
}

// Invariant: a list says of each Card's limits what the Card's own statement says, though it reads them all at once
// Category: truth of what's signed
// Attack: read together, one Card's use is shown on another, a refused call is no longer said to be pending, a release is lost, or a total with no balance shifts the rest by one
// Refused: word for word the same as each read by itself, for totals of every window, used, refused, released, ended and with none
func TestAListReadsEachCardsLimitsAsByItself(t *testing.T) {
	ctx := context.Background()
	now := time.Date(2026, 12, 30, 14, 0, 0, 0, time.UTC)
	s := &countedReads{MemoryStore: mandate.NewMemoryStore()}
	s.SetClock(func() time.Time { return now })
	outcomes := &refusedOutcomes{outcomes: map[string]tooloutcome.Outcome{}}
	a := mandate.NewAuthorizer(s.MemoryStore, nil, func() time.Time { return now })
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}
	count := mandate.Quantity{Kind: mandate.KindCount}
	for i := range 12 {
		m := mandate.Mandate{TenantID: "t1", ID: fmt.Sprint("card-", i), Subject: fmt.Sprint("agent-", i), Grants: []mandate.Grant{{Action: "create_coupon"}, {Action: "another"}}}
		if i != 5 { // one Card has no limit at all
			m.Aggregates = []mandate.Aggregate{
				{Quantity: mandate.Quantity{Kind: mandate.KindCount, Per: "order", Actions: []string{"another"}}, Limit: 3, Window: mandate.WindowLifetime}, // no single balance
				{Quantity: sum, Limit: int64(10000 * (i + 1)), Window: []mandate.Window{mandate.WindowCalendarDay, mandate.WindowRollingWeek, mandate.WindowLifetime}[i%3]},
				{Quantity: count, Limit: 50, Window: mandate.WindowRollingHour},
			}
		}
		if err := s.Issue(ctx, m, "owner"); err != nil {
			t.Fatal(err)
		}
		for j := range i % 4 {
			op := fmt.Sprintf("op-%d-%d", i, j)
			if d, err := a.Authorize(ctx, "t1", op, mandate.Request{Subject: m.Subject, Action: "create_coupon", Parameters: map[string]int64{"amount_cents": int64(100*i + j)}}); err != nil || !d.Allowed() {
				t.Fatal(op, d, err)
			}
			if j == 1 {
				outcomes.outcomes[op] = tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, Message: "no", At: now}
			}
		}
		if i == 6 {
			if _, err := s.ReleaseEffects(ctx, mandate.NoEffectEvidence{TenantID: "t1", ProposalID: "op-6-1", Subject: m.Subject, Action: "create_coupon", Source: "executor", EvidenceID: "e1", Reason: "nothing sent", At: now}); err != nil {
				t.Fatal(err)
			}
		}
		if i%5 == 4 {
			if err := s.Revoke(ctx, "t1", m.ID, now); err != nil {
				t.Fatal(err)
			}
		}
	}
	h := NewMandatesHandler(s, nil, WithMandatesToolOutcomes(outcomes), WithMandatesClock(func() time.Time { return now.Add(time.Minute) }))
	mux := http.NewServeMux()
	h.Register(mux)
	list := func() string {
		t.Helper()
		rr := do(t, mux, owner(), http.MethodGet, "/v1/me/mandates?include=use", nil)
		if rr.Code != http.StatusOK {
			t.Fatal(rr.Code, rr.Body)
		}
		return rr.Body.String()
	}
	s.together, s.alone = 0, 0
	together := list()
	if s.together != 1 || s.alone != 0 {
		t.Errorf("a list read its limits %d times together and %d times for one Card", s.together, s.alone)
	}
	if !strings.Contains(together, `"pending_calls":1`) || !strings.Contains(together, `"status":"per_item"`) || strings.Contains(together, `"status":"unavailable"`) {
		t.Fatalf("the Cards made here have nothing pending, or a total that can't be read: this holds nothing: %s", together)
	}
	// A store that can't read them together says the same, each by itself.
	s.fails, s.alone = errors.New("not together"), 0
	if one := list(); one != together || s.alone == 0 {
		t.Errorf("read one by one (%d):\n%s\ntogether:\n%s", s.alone, one, together)
	}
	// And a list that asks for no use reads none.
	s.fails, s.together, s.alone = nil, 0, 0
	if rr := do(t, mux, owner(), http.MethodGet, "/v1/me/mandates", nil); rr.Code != http.StatusOK || s.together != 0 || s.alone != 0 {
		t.Errorf("without its use: %d, read %d and %d", rr.Code, s.together, s.alone)
	}
}
