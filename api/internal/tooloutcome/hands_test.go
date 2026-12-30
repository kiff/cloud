package tooloutcome_test

import (
	"context"
	"slices"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a send that a person declined, or let run out, gives its Card's room back once, whoever it was that recorded its end
// Category: money
// Attack: KIFF asks the connection itself how it ended, with no agent there to ask for the room, and the Card stays charged for what
// was never sent; or a send that went, or still waits, gives its room back
// Refused: the watch reads the record itself; sent and waiting keep their draw, and a second pass finds nothing owed
func TestTheRoomOfASendNobodySentComesBack(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	refundTables(t, pool)
	rel := &releaser{pool: pool}
	// A gateway from before a hand's end was kept: nothing is owed, and nothing fails.
	if n, err := (&tooloutcome.HandWatch{Outcomes: tooloutcome.NewPostgres(pool), Releases: rel}).RunOnce(ctx); err != nil || n != 0 {
		t.Fatalf("with no column: %d %v", n, err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE gateway.invocations ADD COLUMN connection_held text NOT NULL DEFAULT '', ADD COLUMN held_end text NOT NULL DEFAULT ''`); err != nil {
		t.Fatal(err)
	}
	for key, end := range map[string]string{"declined": "declined", "expired": "expired", "sent": "sent", "waiting": "", "no-draw": "declined"} {
		if _, err := pool.Exec(ctx, `INSERT INTO gateway.invocations (key, tenant_id, agent_id, tool, state, tool_outcome, updated_at, connection_held, held_end)
			VALUES ($1,'t1','agent-a','browse_act','forwarded','error',$2,'held_send',$3)`, key, time.Date(2026, 12, 30, 7, 0, 0, 0, time.UTC), end); err != nil {
			t.Fatal(err)
		}
		if key == "no-draw" {
			continue
		}
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.mandate_draws VALUES ('t1','card',$1,'count')`, key); err != nil {
			t.Fatal(err)
		}
	}
	w := &tooloutcome.HandWatch{Outcomes: tooloutcome.NewPostgres(pool), Releases: rel}
	if n, err := w.RunOnce(ctx); err != nil || n != 2 {
		t.Fatalf("%d came back, %v", n, err)
	}
	var got []string
	for _, e := range rel.got {
		if e.TenantID != "t1" || e.Source != tooloutcome.SourceHandEnded || e.Subject != "agent-a" {
			t.Errorf("released on %+v", e)
		}
		got = append(got, e.ProposalID)
	}
	if slices.Sort(got); !slices.Equal(got, []string{"declined", "expired"}) {
		t.Errorf("released %v", got)
	}
	if n, err := w.RunOnce(ctx); err != nil || n != 0 || len(rel.got) != 2 {
		t.Errorf("a second pass: %d, %v, %d asked", n, err, len(rel.got))
	}
}
