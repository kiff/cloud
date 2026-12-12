package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/oklog/ulid/v2"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

// A voice call's hold (meter.VoiceHold), made with its voice session:
//
//	POST /v1/me/sessions/voice           makes the hold with the session, and answers its key once
//	POST /v1/voice/holds/{id}/open       tafs cloud redeemed the call: its clock starts
//	POST /v1/voice/holds/{id}/check      {seconds}  the relay's count, every 15 s
//	POST /v1/voice/holds/{id}/settle     {seconds}  the call ended: once
//	POST /v1/voice/holds/{id}/extend     (Idempotency-Key)  a few more minutes for an open call, from the credits
//
// The last three are public: the hold's key (Authorization: Bearer kvh_…)
// is their only credential, and it must be the key of the hold the path
// names. tafs cloud keeps the key in the call's record and sends only the
// relay's counts, which the relay proves with its own identity there. No
// session reaches them, a voice session included, so the app that holds a
// call's session can't count its call. The key is never logged.

// VoiceHoldStore is the meter's side of the holds.
type VoiceHoldStore interface {
	LockVoice(ctx context.Context, tx pgx.Tx, tenantID string) error
	VoiceIncludedUsed(ctx context.Context, tenantID string, periodStart time.Time) (int64, error)
	InsertVoiceHold(ctx context.Context, tx pgx.Tx, h meter.VoiceHold, keyHash []byte) error
	OpenVoiceHold(ctx context.Context, id string, keyHash []byte, now time.Time) (meter.VoiceHold, error)
	CheckVoiceHold(ctx context.Context, id string, keyHash []byte, seconds int64, now time.Time) (meter.VoiceHold, error)
	SettleVoiceHold(ctx context.Context, id string, keyHash []byte, seconds int64, now time.Time) (meter.VoiceHold, error)
	ExtendVoiceHold(ctx context.Context, id string, keyHash []byte, op string, now time.Time,
		more func(ctx context.Context, h meter.VoiceHold) (meter.VoiceCap, error)) (meter.VoiceHold, error)
}

// VoiceMeter makes a call's hold from the account's balance: the credits
// handler's, so a call and a run read the same credits.
type VoiceMeter struct {
	credits *CreditsHandler
	holds   VoiceHoldStore
}

// NewVoiceMeter holds calls against credits' balance in holds.
func NewVoiceMeter(credits *CreditsHandler, holds VoiceHoldStore) *VoiceMeter {
	return &VoiceMeter{credits: credits, holds: holds}
}

// VoiceHoldAsk is what a hold is made for.
type VoiceHoldAsk struct {
	Tenant, Taf, Agent, Subject, Session string
	// Want is the longest tafs's own rules let the call last; 0, the most.
	Want int64
}

// VoiceHoldGrant is a made hold, or why none was: its key is answered
// once, to tafs cloud.
type VoiceHoldGrant struct {
	Hold meter.VoiceHold
	Cap  meter.VoiceCap
	Key  string
}

// errVoiceRefused carries a refused hold's cap out of the session's
// transaction, which it rolls back; limit says a Company call with voice
// into the spend limit on found the limit reached, not only the credits
// used.
type errVoiceRefused struct {
	cap   meter.VoiceCap
	limit bool
}

func (e errVoiceRefused) Error() string { return "voice hold refused: " + e.cap.Why }

// Hold makes the call's hold in tx, the voice session's own: under the
// account's voice lock, from its balance (open holds' credits counted) and
// the period's included seconds (open holds' counted), the included seconds
// first and credits for the rest: on Company, past the pooled credits up to
// the spend limit only while the account's voice_into_limit is on, read
// once here. A refusal is an errVoiceRefused, and
// rolls the session back with it.
func (v *VoiceMeter) Hold(ctx context.Context, tx pgx.Tx, ask VoiceHoldAsk, now time.Time) (VoiceHoldGrant, error) {
	if err := v.holds.LockVoice(ctx, tx, ask.Tenant); err != nil {
		return VoiceHoldGrant{}, err
	}
	t, err := v.credits.tenants.Get(ctx, ask.Tenant)
	if err != nil {
		return VoiceHoldGrant{}, err
	}
	b, from, to, err := v.credits.balanceOf(ctx, t, nil)
	if err != nil {
		return VoiceHoldGrant{}, err
	}
	used, err := v.holds.VoiceIncludedUsed(ctx, ask.Tenant, from)
	if err != nil {
		return VoiceHoldGrant{}, err
	}
	intoLimit := tenant.VoiceIntoLimitOf(t).On
	c := meter.CapVoice(meter.VoiceCapIn{Kind: b.Kind, Tier: b.Tier, Want: ask.Want, IncludedUsed: used, CreditsLeft: meter.VoiceCreditsLeft(b, intoLimit)})
	if c.Why != "" {
		return VoiceHoldGrant{Cap: c}, errVoiceRefused{cap: c, limit: intoLimit && b.Kind == meter.BalanceCompany}
	}
	key, hash, err := meter.NewVoiceKey()
	if err != nil {
		return VoiceHoldGrant{}, err
	}
	h := meter.VoiceHold{
		ID: "vh_" + ulid.MustNew(ulid.Timestamp(now), ulid.DefaultEntropy()).String(), Tenant: ask.Tenant,
		Taf: ask.Taf, Agent: ask.Agent, Subject: ask.Subject, Session: ask.Session,
		PeriodStart: from.UTC(), PeriodEnd: to.UTC(), Made: now.UTC(),
		MaxSeconds: c.MaxSeconds, IncludedSeconds: c.IncludedSeconds, HeldCredits: c.HeldCredits,
	}
	if err := v.holds.InsertVoiceHold(ctx, tx, h, hash); err != nil {
		return VoiceHoldGrant{}, err
	}
	return VoiceHoldGrant{Hold: h, Cap: c, Key: key}, nil
}

// More works out an extend of the open hold h, under the account's voice
// lock the caller holds: up to meter.VoiceExtendSeconds more, the period's
// included seconds left first, then what the account's credits pay for, as
// a hold's first take is (CapVoice). Credits that can't pay for a minute
// more refuse it (errVoiceRefused), and the call ends at the hold's end.
func (v *VoiceMeter) More(ctx context.Context, h meter.VoiceHold) (meter.VoiceCap, error) {
	t, err := v.credits.tenants.Get(ctx, h.Tenant)
	if err != nil {
		return meter.VoiceCap{}, err
	}
	b, _, _, err := v.credits.balanceOf(ctx, t, nil)
	if err != nil {
		return meter.VoiceCap{}, err
	}
	used, err := v.holds.VoiceIncludedUsed(ctx, h.Tenant, h.PeriodStart)
	if err != nil {
		return meter.VoiceCap{}, err
	}
	intoLimit := tenant.VoiceIntoLimitOf(t).On
	c := meter.CapVoice(meter.VoiceCapIn{Kind: b.Kind, Tier: b.Tier, Want: meter.VoiceExtendSeconds, IncludedUsed: used, CreditsLeft: meter.VoiceCreditsLeft(b, intoLimit)})
	if c.Why != "" {
		return c, errVoiceRefused{cap: c, limit: intoLimit && b.Kind == meter.BalanceCompany}
	}
	return c, nil
}

// VoiceHoldsHandler serves a hold's open, check, settle and extend.
type VoiceHoldsHandler struct {
	holds    VoiceHoldStore
	meter    *VoiceMeter
	sessions auth.VoiceSessionRenewer
	logger   *slog.Logger
	now      func() time.Time
}

// WithExtend lets an open call's hold grow from the account's credits
// through m, and renews the call's voice session in sessions with each
// extend; without both, an extend is refused as unavailable.
func (h *VoiceHoldsHandler) WithExtend(m *VoiceMeter, sessions auth.VoiceSessionRenewer) *VoiceHoldsHandler {
	h.meter, h.sessions = m, sessions
	return h
}

// WithClock sets the handler's clock (tests).
func (h *VoiceHoldsHandler) WithClock(now func() time.Time) *VoiceHoldsHandler {
	h.now = now
	return h
}

// NewVoiceHoldsHandler serves holds' routes from holds.
func NewVoiceHoldsHandler(holds VoiceHoldStore, logger *slog.Logger) *VoiceHoldsHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &VoiceHoldsHandler{holds: holds, logger: logger, now: time.Now}
}

// RegisterPublic mounts the routes, outside the sessions' middleware: the
// hold's key is their credential.
func (h *VoiceHoldsHandler) RegisterPublic(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/voice/holds/{id}/open", h.open)
	mux.HandleFunc("POST /v1/voice/holds/{id}/check", h.check)
	mux.HandleFunc("POST /v1/voice/holds/{id}/settle", h.settle)
	mux.HandleFunc("POST /v1/voice/holds/{id}/extend", h.extend)
}

// voiceHoldView is a hold as its routes answer it: never its key.
type voiceHoldView struct {
	ID              string `json:"id"`
	MaxSeconds      int64  `json:"max_seconds"`
	IncludedSeconds int64  `json:"included_seconds"`
	HeldCredits     int64  `json:"held_credits"`
	Seconds         int64  `json:"seconds"`
	Settled         bool   `json:"settled"`
	Credits         int64  `json:"credits"`
}

func viewOfHold(v meter.VoiceHold) voiceHoldView {
	seconds := v.LastSeconds
	if v.Settled != nil {
		seconds = v.Seconds
	}
	return voiceHoldView{ID: v.ID, MaxSeconds: v.MaxSeconds, IncludedSeconds: v.IncludedSeconds, HeldCredits: v.HeldCredits,
		Seconds: seconds, Settled: v.Settled != nil, Credits: v.Credits}
}

// holdKey is the request's hold key's hash; nil (refused) for anything
// else, a session's token included.
func holdKey(r *http.Request) []byte {
	auth := r.Header.Get("Authorization")
	if len(auth) < 7 || !strings.EqualFold(auth[:7], "bearer ") {
		return nil
	}
	return meter.VoiceKeyHash(strings.TrimSpace(auth[7:]))
}

// holdSeconds reads {seconds}: a whole, non-negative count.
func holdSeconds(w http.ResponseWriter, r *http.Request) (int64, bool) {
	var body struct {
		Seconds *int64 `json:"seconds"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Seconds == nil || *body.Seconds < 0 {
		voiceRefusal(w, http.StatusBadRequest, "invalid_seconds", "send the call's seconds so far, a whole number")
		return 0, false
	}
	return *body.Seconds, true
}

func (h *VoiceHoldsHandler) answer(w http.ResponseWriter, r *http.Request, what string, v meter.VoiceHold, err error) {
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, viewOfHold(v))
	case errors.Is(err, meter.ErrVoiceHoldNotFound):
		voiceRefusal(w, http.StatusNotFound, "voice_hold_not_found", "no voice call's hold has that id and key")
	case errors.Is(err, meter.ErrVoiceHoldSettled):
		voiceRefusal(w, http.StatusConflict, "voice_hold_settled", "the call has ended and is settled")
	case errors.Is(err, meter.ErrVoiceHoldNotOpened):
		voiceRefusal(w, http.StatusConflict, "voice_hold_not_open", "the call was never opened")
	default:
		// The error's own text can carry the query, never the key; the key
		// isn't in it.
		h.logger.ErrorContext(r.Context(), "voice hold: "+what+" failed", slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "voice hold unavailable"})
	}
}

func (h *VoiceHoldsHandler) open(w http.ResponseWriter, r *http.Request) {
	key := holdKey(r)
	if key == nil {
		voiceRefusal(w, http.StatusUnauthorized, "voice_hold_key_required", "only a voice call's hold key opens it")
		return
	}
	v, err := h.holds.OpenVoiceHold(r.Context(), r.PathValue("id"), key, h.now())
	h.answer(w, r, "open", v, err)
}

func (h *VoiceHoldsHandler) check(w http.ResponseWriter, r *http.Request) {
	key := holdKey(r)
	if key == nil {
		voiceRefusal(w, http.StatusUnauthorized, "voice_hold_key_required", "only a voice call's hold key counts it")
		return
	}
	seconds, ok := holdSeconds(w, r)
	if !ok {
		return
	}
	v, err := h.holds.CheckVoiceHold(r.Context(), r.PathValue("id"), key, seconds, h.now())
	h.answer(w, r, "check", v, err)
}

func (h *VoiceHoldsHandler) settle(w http.ResponseWriter, r *http.Request) {
	key := holdKey(r)
	if key == nil {
		voiceRefusal(w, http.StatusUnauthorized, "voice_hold_key_required", "only a voice call's hold key settles it")
		return
	}
	seconds, ok := holdSeconds(w, r)
	if !ok {
		return
	}
	v, err := h.holds.SettleVoiceHold(r.Context(), r.PathValue("id"), key, seconds, h.now())
	h.answer(w, r, "settle", v, err)
}

// extend adds a few minutes to an open call's hold, by its key and an
// Idempotency-Key, so a retry takes once. Only the hold's key reaches it,
// as its other routes. Credits that can't pay for more are 402
// voice_hold_credits: the call ends when the hold does.
func (h *VoiceHoldsHandler) extend(w http.ResponseWriter, r *http.Request) {
	key := holdKey(r)
	if key == nil {
		voiceRefusal(w, http.StatusUnauthorized, "voice_hold_key_required", "only a voice call's hold key extends it")
		return
	}
	if h.meter == nil || h.sessions == nil {
		voiceRefusal(w, http.StatusServiceUnavailable, "voice_extend_unavailable", "a call's hold can't be extended here")
		return
	}
	op := strings.TrimSpace(r.Header.Get("Idempotency-Key"))
	now := h.now()
	v, err := h.holds.ExtendVoiceHold(r.Context(), r.PathValue("id"), key, op, now, h.meter.More)
	var refused errVoiceRefused
	switch {
	case errors.Is(err, meter.ErrVoiceExtendKey):
		voiceRefusal(w, http.StatusBadRequest, "idempotency_key_required", "send an Idempotency-Key of at most 128 characters with each extend")
		return
	case errors.Is(err, meter.ErrVoiceExtendEarly):
		voiceRefusal(w, http.StatusConflict, "voice_extend_early", "the call's hold still covers it: extend it as it runs low")
		return
	case errors.As(err, &refused):
		voiceRefusal(w, http.StatusPaymentRequired, "voice_hold_credits", "the account's credits pay for no more of this call")
		return
	case err != nil:
		h.answer(w, r, "extend", v, err)
		return
	}
	// The call's voice session lives on with it, renewed here only, and
	// never past a minute after the time the hold has paid for: a retried
	// extend renews it no further than the extend did. A session that ended,
	// or whose parent did, isn't renewed, and the call ends.
	if _, err := h.sessions.RenewVoiceSession(r.Context(), v.Session, now, v.CoveredUntil().Add(time.Minute)); err != nil {
		if errors.Is(err, auth.ErrDevSessionNotFound) {
			voiceRefusal(w, http.StatusConflict, "voice_session_ended", "the call's session has ended")
			return
		}
		h.answer(w, r, "extend", v, err)
		return
	}
	h.answer(w, r, "extend", v, nil)
}

// SweepVoiceHolds settles abandoned holds every interval, and prunes old
// ones hourly, until ctx ends.
func SweepVoiceHolds(ctx context.Context, m *meter.Postgres, interval time.Duration, logger *slog.Logger) {
	if m == nil {
		return
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var pruned time.Time
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now()
		if n, err := m.SweepVoiceHolds(ctx, now); err != nil {
			logger.ErrorContext(ctx, "voice holds: sweep failed", slog.String("err", err.Error()))
		} else if n > 0 {
			logger.InfoContext(ctx, "voice holds: swept", slog.Int("holds", n))
		}
		if now.Sub(pruned) >= time.Hour {
			if err := m.PruneVoice(ctx, now); err != nil {
				logger.ErrorContext(ctx, "voice holds: prune failed", slog.String("err", err.Error()))
			} else {
				pruned = now
			}
		}
	}
}
