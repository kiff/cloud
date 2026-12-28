package handlers

import (
	"context"
	"log/slog"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/auth"
)

// A phone signed out while its alerts couldn't be taken back ("Sign out
// anyway"), or removed, or whose session ran out, kept getting the account's
// alerts: the app backend had no way to learn that its session had ended.
// KIFF now sends its signed alert, session_ended, to the account's targets
// that list it, once for each session a device signed in that has ended,
// however it ended. The app backend recorded the session's id from /v1/me
// when the phone registered, and stops that phone's alerts.

// sessionEndsPerPass bounds one pass; what's left goes in the next.
const sessionEndsPerPass = 500

// SweepSessionEnds tells the ended sessions every interval. run runs each
// pass, on one host at a time where there are several.
func SweepSessionEnds(ctx context.Context, ends auth.SessionEnds, alerts alert.Deliverer, every time.Duration, run func(func(context.Context)), logger *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		run(func(ctx context.Context) { TellSessionEnds(ctx, ends, alerts, time.Now().UTC(), logger) })
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// TellSessionEnds is one pass: it sends each session that has ended as of
// now and isn't told yet its alert, then marks told those whose alert reached
// every target that takes it, or the retry queue. One that didn't is sent in
// a later pass, and so is every one of a pass stopped before its mark, with
// the same event ids: the receiver removes nothing more the second time.
func TellSessionEnds(ctx context.Context, ends auth.SessionEnds, alerts alert.Deliverer, now time.Time, logger *slog.Logger) int {
	if alerts == nil {
		return 0
	}
	ss, err := ends.EndsToTell(ctx, now, sessionEndsPerPass)
	if err != nil {
		logger.Warn("sessions: reading the ended sessions failed", slog.String("err", err.Error()))
		return 0
	}
	ids := make([]string, 0, len(ss))
	for _, s := range ss {
		err := alerts.Deliver(alert.Event{TenantID: s.Tenant, EntityID: s.ID, EntityType: "session",
			Outcome: alert.SessionEnded, DecidedAt: s.EndedAt().UTC(), EventID: "session-ended:" + s.ID,
			Session: &alert.Session{ID: s.ID, Subject: s.Subject}})
		if err != nil {
			logger.Warn("sessions: an ended session's alert wasn't sent; the next pass sends it", slog.String("err", err.Error()))
			continue
		}
		ids = append(ids, s.ID)
	}
	if len(ids) == 0 {
		return 0
	}
	if err := ends.MarkEndsTold(ctx, ids, now); err != nil {
		logger.Warn("sessions: marking the ended sessions told failed", slog.String("err", err.Error()))
	}
	logger.Info("sessions: told the ended sessions", slog.Int("ended", len(ids)), slog.Int("left", len(ss)-len(ids)))
	return len(ids)
}
