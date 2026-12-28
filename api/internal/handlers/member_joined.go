package handlers

import (
	"context"
	"log/slog"
	"strconv"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/membership"
)

// What a person wrote for themselves alone stops being theirs alone when
// somebody else comes into their account, and the app backend learned that
// only at the newcomer's first request. KIFF now sends its signed alert,
// member_joined, to the account's targets that list it, once for each time
// somebody comes in, however they do. A person's joining never waits for it.

// memberJoinsPerPass bounds one pass; what's left goes in the next.
const memberJoinsPerPass = 500

// SweepMemberJoins tells the people who joined every interval. run runs each
// pass, on one host at a time where there are several.
func SweepMemberJoins(ctx context.Context, joins membership.Joins, alerts alert.Deliverer, every time.Duration, run func(func(context.Context)), logger *slog.Logger) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		run(func(ctx context.Context) { TellMemberJoins(ctx, joins, alerts, logger) })
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}

// TellMemberJoins is one pass: it sends each join not told yet its alert,
// then marks told those whose alert reached every target that takes it, or
// the retry queue. One that didn't is sent in a later pass, and so is every
// one of a pass stopped before its mark, with the same event ids.
func TellMemberJoins(ctx context.Context, joins membership.Joins, alerts alert.Deliverer, logger *slog.Logger) int {
	if alerts == nil {
		return 0
	}
	js, err := joins.JoinsToTell(ctx, memberJoinsPerPass)
	if err != nil {
		logger.Warn("members: reading who joined failed", slog.String("err", err.Error()))
		return 0
	}
	told := make([]membership.Join, 0, len(js))
	for _, j := range js {
		err := alerts.Deliver(alert.Event{TenantID: j.TenantID, EntityID: j.Subject, EntityType: "member",
			Outcome: alert.MemberJoined, DecidedAt: j.JoinedAt.UTC(),
			EventID: "member-joined:" + j.ID + ":" + strconv.FormatInt(j.JoinedAt.UnixMicro(), 10),
			Member:  &alert.Member{Subject: j.Subject}})
		if err != nil {
			logger.Warn("members: a join's alert wasn't sent; the next pass sends it", slog.String("err", err.Error()))
			continue
		}
		told = append(told, j)
	}
	if len(told) == 0 {
		return 0
	}
	if err := joins.MarkJoinsTold(ctx, told); err != nil {
		logger.Warn("members: marking the joins told failed", slog.String("err", err.Error()))
	}
	logger.Info("members: told who joined", slog.Int("joined", len(told)), slog.Int("left", len(js)-len(told)))
	return len(told)
}
