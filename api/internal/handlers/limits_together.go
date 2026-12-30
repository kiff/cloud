package handlers

import (
	"context"
	"log/slog"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// cardLimits is what one Card's limit lines read, where a list read it with its other Cards'.
type cardLimits struct {
	read mandate.LimitsRead
	// outcomes are its draws' calls', nil where they couldn't be read: its lines then say nothing of what's pending, as when
	// they're read for it alone (pendingDraws).
	outcomes map[string]tooloutcome.Outcome
}

func (c *cardLimits) pending() []mandate.Draw {
	if len(c.outcomes) == 0 {
		return nil
	}
	return pendingAmong(c.read.Draws, c.outcomes, c.read.Releases)
}

// limitsOf reads the limits of ms together, by Card, each as limitLines reads it by itself. A list of Cards asked its database
// eight times for each of them, one after another. nil, or a Card missing, is read by itself: a store that can't, a read that
// failed for all of them, and a Card with no limit, whose lines read nothing.
func (h *MandatesHandler) limitsOf(ctx context.Context, tenantID string, ms []mandate.Mandate, now time.Time) map[string]*cardLimits {
	rs, ok := h.store.(mandate.LimitsReader)
	if !ok {
		return nil
	}
	asks := make([]mandate.LimitsAsk, 0, len(ms))
	for _, m := range ms {
		if len(m.Aggregates) > 0 {
			asks = append(asks, limitsAsk(m, now))
		}
	}
	if len(asks) == 0 {
		return nil
	}
	read, err := rs.ReadLimits(ctx, tenantID, asks, now)
	if err != nil || len(read) != len(asks) {
		if h.logger != nil && err != nil {
			h.logger.WarnContext(ctx, "mandates: the Cards' limits weren't read together, so each is read by itself", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		}
		return nil
	}
	var ids []string
	for _, r := range read {
		for _, d := range r.Draws {
			ids = append(ids, d.ProposalID)
		}
	}
	var outcomes map[string]tooloutcome.Outcome
	if h.outcomes != nil && len(ids) > 0 {
		if outcomes, err = h.outcomes.Outcomes(ctx, tenantID, ids); err != nil {
			outcomes = nil
		}
	}
	out := make(map[string]*cardLimits, len(asks))
	for i, a := range asks {
		out[a.Card.ID] = &cardLimits{read: read[i], outcomes: outcomes}
	}
	return out
}

// limitsAsk is what m's limit lines read: its history as far back as they look, its draws from its earliest window on, and the
// balance of each total that has one, in their order (limitLines).
func limitsAsk(m mandate.Mandate, now time.Time) mandate.LimitsAsk {
	a := mandate.LimitsAsk{Card: m, HistorySince: now.Add(-historyReach(m)), DrawsSince: earliestWindow(m, now)}
	for _, agg := range m.Aggregates {
		if _, err := agg.Window.Start(now, m.Loc()); err == nil && !agg.PerItem() {
			a.Totals = append(a.Totals, agg)
		}
	}
	return a
}

// earliestWindow is when the first of m's current windows started, now where none has.
func earliestWindow(m mandate.Mandate, now time.Time) time.Time {
	first := now
	for _, agg := range m.Aggregates {
		if since, err := agg.Window.Start(now, m.Loc()); err == nil && since.Before(first) {
			first = since
		}
	}
	return first
}
