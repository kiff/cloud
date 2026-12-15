package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/oklog/ulid/v2"

	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// A phone line's claim (the phone door's design, §0b condition 7, the
// owner's rule): KIFF's meter holds the line's month in credits ({L}, the
// claim's credits argument) from the balance before KIFF sends the claim.
// A balance that can't pay {L} claims nothing, whatever the Card and the
// person said: the decision is blocked with the shortfall, before anything
// is drawn, and no permit is minted. The permit names the hold, and tafs
// cloud's relay claims only on a permit that does. The claim's outcome at
// the relay settles the hold (PhoneHoldWatch): charged when it succeeded,
// released when it didn't.

// PhoneClaimTool is the claim's tool, as classes/phone.json names it.
const PhoneClaimTool = "phone_number_claim"

// reasonPhoneCredits: the balance can't pay the line's month.
const reasonPhoneCredits = meter.WhyPhoneCredits

// PhoneHolder checks and holds a line's month against an account's credits.
type PhoneHolder interface {
	// CheckPhone says whether tenant's credits pay credits: why is "" when
	// they do, else short is how many more are needed. Nothing is held.
	CheckPhone(ctx context.Context, tenant string, credits int64) (why string, short int64, err error)
	// HoldPhone holds credits for the claim approval and operation run on,
	// under the account's credit lock: its id, or why none was made.
	HoldPhone(ctx context.Context, tenant, approval, operation string, credits int64) (id, why string, short int64, err error)
}

// WithProposalsPhoneHolds installs the meter's holds for phone lines.
// Without it, no line is claimed: a claim is blocked, fail closed.
func WithProposalsPhoneHolds(p PhoneHolder) ProposalsOption {
	return func(h *ProposalsHandler) { h.phoneHolds = p }
}

// phoneCredits reads a claim's credits: a whole number above 0, or false.
func phoneCredits(v any) (int64, bool) {
	switch n := v.(type) {
	case json.Number:
		i, err := n.Int64()
		return i, err == nil && i > 0
	case float64:
		i := int64(n)
		return i, float64(i) == n && i > 0
	case int64:
		return n, n > 0
	case int:
		return int64(n), n > 0
	case string:
		i, err := strconv.ParseInt(n, 10, 64)
		return i, err == nil && i > 0
	}
	return 0, false
}

// phoneClaimCredits reads the claim's credits from the arguments the
// permit signs, so the hold is of the month the relay is sent.
func phoneClaimCredits(args json.RawMessage) (int64, bool) {
	var a map[string]any
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	if dec.Decode(&a) != nil {
		return 0, false
	}
	return phoneCredits(a["credits"])
}

type phoneClaimKey struct{}

// withPhoneClaim marks ctx as deciding a claim whose signed arguments are args.
func withPhoneClaim(ctx context.Context, args json.RawMessage) context.Context {
	return context.WithValue(ctx, phoneClaimKey{}, args)
}

func phoneClaimOf(ctx context.Context) json.RawMessage {
	a, _ := ctx.Value(phoneClaimKey{}).(json.RawMessage)
	return a
}

// phoneShortWords is the refusal's words: what Coach and the Card say.
func phoneShortWords(short int64) string {
	return fmt.Sprintf("Add credits to get this line: %d more credits are needed for its month. Nothing was claimed.", short)
}

// phoneGate refuses a claim the balance can't pay, before the decision:
// ok false with why and the words to answer.
func (h *ProposalsHandler) phoneGate(ctx context.Context, tenant string, args json.RawMessage) (msg string, refused bool, err error) {
	credits, ok := phoneClaimCredits(args)
	if !ok {
		return "a phone line's claim names its month in credits, a whole number above 0", true, nil
	}
	if h.phoneHolds == nil {
		return "this KIFF deployment holds no credits for phone lines, so no line is claimed", true, nil
	}
	why, short, err := h.phoneHolds.CheckPhone(ctx, tenant, credits)
	if err != nil {
		return "", false, err
	}
	if why != "" {
		return phoneShortWords(short), true, nil
	}
	return "", false, nil
}

// holdPhone holds the claim's month before its permit is minted: ctx then
// mints a permit that names the hold. ok false means no permit: the reason
// is added to resp, and the relay refuses the claim without one.
func (h *ProposalsHandler) holdPhone(ctx context.Context, tenant, approval, op string, resp *proposalResponse) (context.Context, bool) {
	credits, ok := phoneClaimCredits(phoneClaimOf(ctx))
	if !ok || h.phoneHolds == nil {
		resp.Reasons = append(resp.Reasons, reasonPhoneCredits)
		return ctx, false
	}
	if approval == "" {
		approval = "op:" + op
	}
	id, why, short, err := h.phoneHolds.HoldPhone(ctx, tenant, approval, op, credits)
	if err != nil {
		h.logger.ErrorContext(ctx, "proposals: phone line not held; no permit",
			slog.String("tenant", tenant), slog.String("proposal_id", op), slog.String("err", err.Error()))
	}
	if err != nil || why != "" || id == "" {
		resp.Reasons = append(resp.Reasons, reasonPhoneCredits)
		if why != "" {
			resp.Message = phoneShortWords(short)
		}
		return ctx, false
	}
	return permit.WithHold(ctx, id), true
}

// PhoneLines are the meter's holds for phone lines, from the credits
// handler's balance, so a line, a run, a call and a session read the same
// credits. Credits is set once the credits handler is built; until then
// every check fails, so nothing is claimed.
type PhoneLines struct {
	Credits *CreditsHandler
	Holds   interface {
		WithCreditLock(ctx context.Context, tenantID string, fn func(pgx.Tx) error) error
		InsertPhoneHold(ctx context.Context, tx pgx.Tx, h meter.PhoneHold) error
	}
	Now func() time.Time
}

var errPhoneLinesUnwired = errors.New("phone lines: no credits to read")

func (l *PhoneLines) balance(ctx context.Context, tenant string) (meter.Balance, time.Time, time.Time, error) {
	if l == nil || l.Credits == nil || l.Holds == nil {
		return meter.Balance{}, time.Time{}, time.Time{}, errPhoneLinesUnwired
	}
	t, err := l.Credits.tenants.Get(ctx, tenant)
	if err != nil {
		return meter.Balance{}, time.Time{}, time.Time{}, err
	}
	return l.Credits.balanceOf(ctx, t, nil)
}

// CheckPhone implements PhoneHolder.
func (l *PhoneLines) CheckPhone(ctx context.Context, tenant string, credits int64) (string, int64, error) {
	b, _, _, err := l.balance(ctx, tenant)
	if err != nil {
		return "", 0, err
	}
	c := meter.CapPhone(b.Kind, credits, meter.PhoneCreditsLeft(b))
	return c.Why, c.Short, nil
}

// HoldPhone implements PhoneHolder.
func (l *PhoneLines) HoldPhone(ctx context.Context, tenant, approval, op string, credits int64) (string, string, int64, error) {
	if _, _, _, err := l.balance(ctx, tenant); err != nil {
		return "", "", 0, err
	}
	now := time.Now
	if l.Now != nil {
		now = l.Now
	}
	at := now().UTC()
	var (
		id string
		c  meter.PhoneCap
	)
	err := l.Holds.WithCreditLock(ctx, tenant, func(tx pgx.Tx) error {
		b, from, to, err := l.balance(ctx, tenant)
		if err != nil {
			return err
		}
		c = meter.CapPhone(b.Kind, credits, meter.PhoneCreditsLeft(b))
		if c.Why != "" {
			return nil
		}
		id = "ph_" + ulid.MustNew(ulid.Timestamp(at), ulid.DefaultEntropy()).String()
		return l.Holds.InsertPhoneHold(ctx, tx, meter.PhoneHold{ID: id, Tenant: tenant, Approval: approval, Operation: op,
			PeriodStart: from.UTC(), PeriodEnd: to.UTC(), Made: at, HeldCredits: c.HeldCredits})
	})
	if err != nil {
		return "", "", 0, err
	}
	if c.Why != "" {
		return "", c.Why, c.Short, nil
	}
	return id, "", 0, nil
}

// PhoneHoldStore is the meter's side of the watch.
type PhoneHoldStore interface {
	OpenPhoneHolds(ctx context.Context, limit int) ([]meter.PhoneHold, error)
	SettlePhoneHold(ctx context.Context, tenantID, id string, claimed bool, now time.Time) (meter.PhoneHold, error)
	SweepPhoneHolds(ctx context.Context, now time.Time) (int, error)
}

// PhoneHoldWatch settles each open hold on its claim's outcome, as the
// gateway recorded it at the relay: done, the claim succeeded and its
// month is charged; refused or never sent, it's released. A hold with no
// outcome by meter.PhoneHoldBound is released by the sweep: a line nobody
// confirmed is never charged.
type PhoneHoldWatch struct {
	Holds    PhoneHoldStore
	Outcomes tooloutcome.Reader
	Now      func() time.Time
	Logger   *slog.Logger
}

// RunOnce settles what it can, then sweeps: how many it charged and
// released.
func (w *PhoneHoldWatch) RunOnce(ctx context.Context) (charged, released int, err error) {
	now := time.Now().UTC()
	if w.Now != nil {
		now = w.Now().UTC()
	}
	open, err := w.Holds.OpenPhoneHolds(ctx, 500)
	if err != nil {
		return 0, 0, err
	}
	var errs []error
	for _, h := range open {
		got, err := w.Outcomes.Outcomes(ctx, h.Tenant, []string{h.Operation})
		if err != nil {
			errs = append(errs, err)
			continue
		}
		o, ok := got[h.Operation]
		if !ok {
			continue
		}
		var claimed bool
		switch o.Status {
		case tooloutcome.Done:
			claimed = true
		case tooloutcome.RefusedByTool, tooloutcome.NotSent:
			claimed = false
		default:
			continue // sending, or its answer lost: the sweep decides at the bound
		}
		if _, err := w.Holds.SettlePhoneHold(ctx, h.Tenant, h.ID, claimed, now); err != nil {
			errs = append(errs, err)
			continue
		}
		if claimed {
			charged++
		} else {
			released++
		}
	}
	n, err := w.Holds.SweepPhoneHolds(ctx, now)
	released += n
	if err != nil {
		errs = append(errs, err)
	}
	return charged, released, errors.Join(errs...)
}

// Run settles every interval until ctx ends.
func (w *PhoneHoldWatch) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		if _, _, err := w.RunOnce(ctx); err != nil && w.Logger != nil {
			w.Logger.ErrorContext(ctx, "phone holds: settle failed", slog.String("err", err.Error()))
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
