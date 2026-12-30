package tooloutcome

import (
	"context"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5"
)

// HandWatch gives back the room of sends that a connection handed to a person who declined them, or let them run out. The gateway
// records such an end on the agent's own read of the hand, or on its own question to the connection, which no agent's key comes
// with; so the room comes back by the record (handEnded), whoever it was that asked.
type HandWatch struct {
	Outcomes *Postgres
	Releases EffectReleaser
	Logger   *slog.Logger
	// Batch is how many one pass takes. Zero: 50.
	Batch int
}

// RunOnce does one pass, and returns how many rooms came back. A release is one per draw, however often it's asked for.
func (w *HandWatch) RunOnce(ctx context.Context) (int, error) {
	p := w.Outcomes
	if has, err := p.column(ctx, "held_end", &p.hasEnd); err != nil || !has {
		return 0, err
	}
	n := w.Batch
	if n <= 0 {
		n = 50
	}
	rows, err := p.pool.Query(ctx, `SELECT i.tenant_id, i.key FROM gateway.invocations i
		WHERE i.state='forwarded' AND i.connection_held <> '' AND i.held_end IN ('declined','expired')
		  AND EXISTS (SELECT 1 FROM cloud_meta.mandate_draws d WHERE d.tenant_id=i.tenant_id AND d.proposal_id=i.key
		      AND NOT EXISTS (SELECT 1 FROM cloud_meta.mandate_effect_releases r WHERE r.tenant_id=d.tenant_id AND r.mandate_id=d.mandate_id
		          AND r.proposal_id=d.proposal_id AND r.quantity_key=d.quantity_key))
		ORDER BY i.updated_at DESC LIMIT $1`, n)
	if err != nil {
		return 0, err
	}
	type call struct{ tenant, key string }
	owed, err := pgx.CollectRows(rows, func(r pgx.CollectableRow) (call, error) {
		var c call
		return c, r.Scan(&c.tenant, &c.key)
	})
	if err != nil {
		return 0, err
	}
	released := 0
	for _, c := range owed {
		e, found, err := p.handEnded(ctx, c.tenant, c.key)
		if err != nil {
			return released, err
		}
		if !found {
			continue
		}
		rs, err := w.Releases.ReleaseEffects(ctx, e)
		if err != nil {
			w.log(ctx, "tooloutcome: the room of a handed send that wasn't sent didn't come back", c.key, err) // the next pass asks again
			continue
		}
		if len(rs) > 0 {
			released++
		}
	}
	return released, nil
}

// Run passes every interval until ctx ends.
func (w *HandWatch) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if _, err := w.RunOnce(ctx); err != nil {
			w.log(ctx, "tooloutcome: the watch over handed sends failed", "", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

func (w *HandWatch) log(ctx context.Context, msg, key string, err error) {
	if w.Logger != nil {
		w.Logger.WarnContext(ctx, msg, slog.String("proposal", key), slog.String("err", err.Error()))
	}
}
