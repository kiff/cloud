package handlers

import (
	"context"
	"errors"
	"log/slog"
	"time"

	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/operatoraudit"
	"github.com/kiff/cloud/api/internal/tenant"
)

// RateSweepSubject is who the audit log names for a rate ended on its date.
const RateSweepSubject = "kiff:rate-sweep"

// RateSweep ends each open rate whose end date has come: Stripe's coupon
// stops by its own months, but KIFF ends the rate on the date it was set
// for, whatever Stripe counts. For each, the audit entry first; then off the
// subscription and the coupon deleted; then the end recorded, at its date.
// One Stripe or the audit refuses is tried again on the next sweep; the
// others still end.
type RateSweep struct {
	Rates   billing.DiscountStore
	Stripe  OpsDiscountStripe
	Tenants tenant.Store
	Audit   operatoraudit.Store
	Logger  *slog.Logger
	Now     func() time.Time
}

// Sweep ends the rates due now, and says how many it ended.
func (s RateSweep) Sweep(ctx context.Context) (int, error) {
	now := time.Now
	if s.Now != nil {
		now = s.Now
	}
	due, err := s.Rates.Due(ctx, now().UTC())
	if err != nil {
		return 0, err
	}
	var errs []error
	ended := 0
	for _, d := range due {
		if err := s.end(ctx, d); err != nil {
			errs = append(errs, err)
			if s.Logger != nil {
				s.Logger.ErrorContext(ctx, "rates: a rate past its end is still on; tried again next sweep",
					slog.String("tenant", d.TenantID), slog.String("discount", d.ID), slog.String("err", err.Error()))
			}
			continue
		}
		ended++
	}
	return ended, errors.Join(errs...)
}

func (s RateSweep) end(ctx context.Context, d billing.Discount) error {
	t, err := s.Tenants.Get(ctx, d.TenantID)
	if err != nil && !errors.Is(err, tenant.ErrNotFound) {
		return err
	}
	if err := s.Audit.Record(ctx, operatoraudit.Entry{OperatorSubject: RateSweepSubject, Action: operatoraudit.ActionDiscountEnd, TargetTenantID: d.TenantID,
		Reason: "its end date", Metadata: map[string]any{"discount": d.ID}}); err != nil {
		return err
	}
	if err := EndDiscountWithStripe(ctx, s.Stripe, t, d); err != nil {
		return err
	}
	return s.Rates.End(ctx, d.ID, d.EndsAt)
}

// Run sweeps every interval until ctx ends, starting now.
func (s RateSweep) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if n, err := s.Sweep(ctx); err != nil && s.Logger != nil {
			s.Logger.WarnContext(ctx, "rates: sweep", slog.Int("ended", n), slog.String("err", err.Error()))
		} else if n > 0 && s.Logger != nil {
			s.Logger.InfoContext(ctx, "rates: ended on their date", slog.Int("ended", n))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
