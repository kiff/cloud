package mandate_test

import (
	"context"
	"errors"
	"fmt"
	"reflect"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Many Cards' limits read together are each what its own reads say, on the database: more Cards than go in one message, totals of
// every window, a release, and one Card whose history is too long to read, whose other reads and whose neighbours' are whole.
func TestPostgres_LimitsReadTogetherAreEachCardsOwn(t *testing.T) {
	pool := requirePostgres(t)
	ctx := context.Background()
	tid := "limits-together"
	seedTenant(t, pool, tid)
	s := mandate.NewPostgresStore(pool)
	a := mandate.NewAuthorizer(s, nil, at(base))
	now := base.Add(time.Minute)
	windows := []mandate.Window{mandate.WindowCalendarDay, mandate.WindowRollingWeek, mandate.WindowLifetime, mandate.WindowRollingHour}
	var asks []mandate.LimitsAsk
	for i := range 130 {
		m := pgHomeCard(tid, fmt.Sprintf("card-%03d", i), 50000, 500000)
		m.Subject = fmt.Sprintf("agent-%03d", i)
		m.Aggregates = append(m.Aggregates, mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 50, Window: windows[i%4]})
		if err := s.Issue(ctx, m, "owner"); err != nil {
			t.Fatal(err)
		}
		for j := range i % 3 {
			req := pgRefund(int64(1000 + i))
			req.Subject = m.Subject
			if d, err := a.Authorize(ctx, tid, fmt.Sprintf("op-%d-%d", i, j), req); err != nil || !d.Allowed() {
				t.Fatalf("%d: %+v %v", i, d, err)
			}
		}
		asks = append(asks, mandate.LimitsAsk{Card: m, HistorySince: now.Add(-8 * 24 * time.Hour), DrawsSince: now.Add(-25 * time.Hour), Totals: m.Aggregates})
	}
	released, err := s.ReleaseEffects(ctx, mandate.NoEffectEvidence{TenantID: tid, ProposalID: "op-5-1", Subject: "agent-005", Action: pgRefund(1).Action, Source: "executor", EvidenceID: "e1", Reason: "nothing sent", At: base})
	if err != nil || len(released) == 0 {
		t.Fatalf("released %v %v", released, err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.mandate_draws(tenant_id,mandate_id,proposal_id,quantity_key,amount,drawn_at)
		SELECT $1, 'card-007', 'many-' || n, 'count', 1, $2 FROM generate_series(1, 10001) n`, tid, base); err != nil {
		t.Fatal(err)
	}
	got, err := s.ReadLimits(ctx, tid, asks, now)
	if err != nil || len(got) != len(asks) {
		t.Fatalf("%d of %d: %v", len(got), len(asks), err)
	}
	for i, ask := range asks {
		var want mandate.LimitsRead
		want.History, want.HistoryErr = s.WarningHistory(ctx, tid, ask.Card.ID, ask.HistorySince, now)
		if want.Draws, err = s.Draws(ctx, tid, ask.Card.ID, ask.DrawsSince); err != nil {
			t.Fatal(err)
		}
		if want.Releases, err = s.EffectReleases(ctx, tid, ask.Card.ID); err != nil {
			t.Fatal(err)
		}
		for _, total := range ask.Totals {
			b, err := s.LimitBalance(ctx, tid, ask.Card, total, now, "")
			want.Balances, want.BalanceErrs = append(want.Balances, b), append(want.BalanceErrs, err)
		}
		if !reflect.DeepEqual(got[i], want) {
			t.Fatalf("%s:\ntogether %+v\nby itself %+v", ask.Card.ID, got[i], want)
		}
	}
	if !errors.Is(got[7].HistoryErr, mandate.ErrWarningHistory) || len(got[7].Draws) < 10001 || len(got[5].Releases) == 0 || got[8].Balances[0].Gross == 0 {
		t.Errorf("the long history, the release or the use isn't here: %v, %d draws, %d releases, %+v", got[7].HistoryErr, len(got[7].Draws), len(got[5].Releases), got[8].Balances)
	}
}
