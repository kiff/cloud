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
)

// A hosted browser session's hold (meter.BrowserHold), asked for by planque,
// server to server, with its own connector key for the account the session's
// grant is for (planque's browser scale-out design, section 8):
//
//	POST /v1/browser/holds/check      {bounds}                 before a session joins the line: nothing is held
//	POST /v1/browser/holds            {session, bound_seconds, run?} at the session's lease: its whole bound held, or refused
//	POST /v1/browser/holds/{id}/settle {seconds}               at its close, once, with the hold's own key
//
// The account is always the key's own, never one named in the body. The
// settle is public: the hold's key (Authorization: Bearer kbh_…), answered
// once when the hold is made, is its only credential, and it must be the key
// of the hold the path names. The key is never logged. An answer planque
// doesn't get is a refusal there: no answer is never credit.
//
// run is the run the session's call was made in, as KIFF signed it into the
// call's permit (planque sends the permit's run): a run's sessions are
// charged together, rounded once with the run's AI credits, within the
// key's own account only; a session with none is rounded on its own.

// BrowserHoldStore is the meter's side of the holds.
type BrowserHoldStore interface {
	WithCreditLock(ctx context.Context, tenantID string, fn func(context.Context, pgx.Tx) error) error
	InsertBrowserHold(ctx context.Context, tx pgx.Tx, h meter.BrowserHold, keyHash []byte) error
	SettleBrowserHold(ctx context.Context, id string, keyHash []byte, seconds int64, now time.Time) (meter.BrowserHold, error)
}

// BrowserHoldsHandler serves the holds' routes, from the credits handler's
// balance, so a session, a run and a call read the same credits.
type BrowserHoldsHandler struct {
	credits *CreditsHandler
	holds   BrowserHoldStore
	logger  *slog.Logger
	now     func() time.Time
}

// NewBrowserHoldsHandler holds sessions against credits' balance in holds.
func NewBrowserHoldsHandler(credits *CreditsHandler, holds BrowserHoldStore, logger *slog.Logger) *BrowserHoldsHandler {
	if logger == nil {
		logger = slog.Default()
	}
	return &BrowserHoldsHandler{credits: credits, holds: holds, logger: logger, now: time.Now}
}

// WithClock sets the handler's clock (tests).
func (h *BrowserHoldsHandler) WithClock(now func() time.Time) *BrowserHoldsHandler {
	h.now = now
	return h
}

// Register mounts the check and the make on the authenticated mux.
func (h *BrowserHoldsHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/browser/holds/check", h.check)
	mux.HandleFunc("POST /v1/browser/holds", h.make)
}

// RegisterPublic mounts the settle, outside the sessions' middleware: the
// hold's key is its credential.
func (h *BrowserHoldsHandler) RegisterPublic(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/browser/holds/{id}/settle", h.settle)
}

func browserRefusal(w http.ResponseWriter, status int, code, detail string) {
	writeJSON(w, status, map[string]string{"error": code, "detail": detail})
}

// connector is the request's account when its key is a connector key;
// false (answered) otherwise.
func (h *BrowserHoldsHandler) connector(w http.ResponseWriter, r *http.Request) (string, bool) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || strings.TrimSpace(id.Tenant) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "unauthorized"})
		return "", false
	}
	if !id.IsConnector() {
		browserRefusal(w, http.StatusForbidden, "connector_key_required", "planque's connector key for the account asks for a browser hold")
		return "", false
	}
	return id.Tenant, true
}

// browserWhy is a refused hold's or check's reason in the balance's own
// codes, so planque says it in the same words as any credit refusal: no
// plan, the credits used up, or (Company) the spend limit reached.
func browserWhy(kind meter.BalanceKind, why string) string {
	switch {
	case why == meter.WhyNoPlan:
		return meter.WhyNoPlan
	case kind == meter.BalanceCompany:
		return meter.WhyLimit
	}
	return meter.WhyUsedUp
}

// balance is tenant's balance now and its period.
func (h *BrowserHoldsHandler) balance(ctx context.Context, tenant string) (meter.Balance, time.Time, time.Time, error) {
	t, err := h.credits.tenants.Get(ctx, tenant)
	if err != nil {
		return meter.Balance{}, time.Time{}, time.Time{}, err
	}
	return h.credits.balanceOf(ctx, t, nil)
}

func (h *BrowserHoldsHandler) unavailable(w http.ResponseWriter, r *http.Request, what string, err error) {
	h.logger.ErrorContext(r.Context(), "browser hold: "+what+" failed", slog.String("err", err.Error()))
	browserRefusal(w, http.StatusServiceUnavailable, "browser_hold_unavailable", "KIFF couldn't read the account's credits; nothing is held, so the session doesn't start")
}

// check answers whether the account's credits, open holds already taken
// off, pay for this session's bound and each of its sessions already
// waiting, each rounded as its own. Nothing is held.
func (h *BrowserHoldsHandler) check(w http.ResponseWriter, r *http.Request) {
	tenant, ok := h.connector(w, r)
	if !ok {
		return
	}
	var body struct {
		Bounds []int64 `json:"bounds"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || len(body.Bounds) == 0 || len(body.Bounds) > 1000 {
		browserRefusal(w, http.StatusBadRequest, "invalid_bounds", "send {bounds}: this session's bound, then each waiting session's, in seconds")
		return
	}
	for _, b := range body.Bounds {
		if b <= 0 || b > meter.BrowserMaxSeconds {
			browserRefusal(w, http.StatusBadRequest, meter.WhyBrowserBound, "each bound is 1 to 600 seconds")
			return
		}
	}
	b, _, _, err := h.balance(r.Context(), tenant)
	if err != nil {
		h.unavailable(w, r, "check", err)
		return
	}
	if !meter.CheckBrowser(b.Kind, body.Bounds, meter.BrowserCreditsLeft(b)) {
		why := meter.WhyBrowserCredits
		if b.Kind == meter.BalanceNone || b.Kind == "" {
			why = meter.WhyNoPlan
		}
		writeJSON(w, http.StatusPaymentRequired, map[string]any{"ok": false, "error": "browser_credits", "why": browserWhy(b.Kind, why)})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// make holds the session's whole bound against the account's credits,
// under the account's credit lock, and answers the hold's key once.
func (h *BrowserHoldsHandler) make(w http.ResponseWriter, r *http.Request) {
	tenant, ok := h.connector(w, r)
	if !ok {
		return
	}
	var body struct {
		Session string `json:"session"`
		Bound   int64  `json:"bound_seconds"`
		Run     string `json:"run"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil || !validBrowserSession(body.Session) || (body.Run != "" && !validBrowserSession(body.Run)) {
		browserRefusal(w, http.StatusBadRequest, "invalid_hold", "send {session, bound_seconds, run}: planque's session id, its longest lease and, when its call was made in a run, the permit's run")
		return
	}
	now := h.now().UTC()
	var (
		hold meter.BrowserHold
		key  string
		c    meter.BrowserCap
		kind meter.BalanceKind
	)
	err := h.holds.WithCreditLock(r.Context(), tenant, func(ctx context.Context, tx pgx.Tx) error {
		b, from, to, err := h.balance(ctx, tenant)
		if err != nil {
			return err
		}
		kind = b.Kind
		c = meter.CapBrowser(meter.BrowserCapIn{Kind: b.Kind, Bound: body.Bound, CreditsLeft: meter.BrowserCreditsLeft(b)})
		if c.Why != "" {
			return nil
		}
		var hash []byte
		if key, hash, err = meter.NewBrowserKey(); err != nil {
			return err
		}
		hold = meter.BrowserHold{ID: "bh_" + ulid.MustNew(ulid.Timestamp(now), ulid.DefaultEntropy()).String(), Tenant: tenant,
			Session: body.Session, Run: body.Run, PeriodStart: from.UTC(), PeriodEnd: to.UTC(), Made: now, Seconds: c.Seconds, HeldCredits: c.HeldCredits}
		return h.holds.InsertBrowserHold(ctx, tx, hold, hash)
	})
	switch {
	case errors.Is(err, meter.ErrBrowserHoldTaken):
		browserRefusal(w, http.StatusConflict, "browser_hold_taken", "this session has a hold already")
	case err != nil:
		h.unavailable(w, r, "make", err)
	case c.Why == meter.WhyBrowserBound:
		browserRefusal(w, http.StatusBadRequest, meter.WhyBrowserBound, "bound_seconds is 1 to 600")
	case c.Why != "":
		writeJSON(w, http.StatusPaymentRequired, map[string]any{"error": "browser_credits", "why": browserWhy(kind, c.Why)})
	default:
		writeJSON(w, http.StatusCreated, map[string]any{"id": hold.ID, "key": key, "bound_seconds": hold.Seconds,
			"held_credits": hold.HeldCredits})
	}
}

// validBrowserSession is planque's session id: short, plain, no spaces.
func validBrowserSession(s string) bool {
	if s == "" || len(s) > 128 {
		return false
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-' || r == ':' || r == '.') {
			return false
		}
	}
	return true
}

// settle settles the hold at the seconds its session ran, once.
func (h *BrowserHoldsHandler) settle(w http.ResponseWriter, r *http.Request) {
	var hash []byte
	if a := r.Header.Get("Authorization"); len(a) > 7 && strings.EqualFold(a[:7], "bearer ") {
		hash = meter.BrowserKeyHash(strings.TrimSpace(a[7:]))
	}
	if hash == nil {
		browserRefusal(w, http.StatusUnauthorized, "browser_hold_key_required", "only a browser session's hold key settles it")
		return
	}
	var body struct {
		Seconds *int64 `json:"seconds"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err != nil || body.Seconds == nil || *body.Seconds < 0 {
		browserRefusal(w, http.StatusBadRequest, "invalid_seconds", "send the session's seconds from lease to close, a whole number")
		return
	}
	got, err := h.holds.SettleBrowserHold(r.Context(), r.PathValue("id"), hash, *body.Seconds, h.now())
	switch {
	case errors.Is(err, meter.ErrBrowserHoldNotFound):
		browserRefusal(w, http.StatusNotFound, "browser_hold_not_found", "no browser session's hold has that id and key")
	case err != nil:
		h.logger.ErrorContext(r.Context(), "browser hold: settle failed", slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "browser hold unavailable"})
	default:
		out := map[string]any{"id": got.ID, "seconds": got.Used, "credits": got.Credits, "settled": got.Settled != nil}
		if got.Run != "" {
			out["run"] = got.Run // its seconds are charged with the run's, so the session's own credits are 0
		}
		writeJSON(w, http.StatusOK, out)
	}
}

// SweepBrowserHolds settles the holds no close came for, charges the
// browser seconds of runs whose report never came once their period ended,
// every interval, and prunes old ones hourly, until ctx ends.
func SweepBrowserHolds(ctx context.Context, m *meter.Postgres, interval time.Duration, logger *slog.Logger) {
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
		if n, err := m.SweepBrowserHolds(ctx, now); err != nil {
			logger.ErrorContext(ctx, "browser holds: sweep failed", slog.String("err", err.Error()))
		} else if n > 0 {
			logger.InfoContext(ctx, "browser holds: swept", slog.Int("holds", n))
		}
		if n, err := m.SweepRunBrowser(ctx, now); err != nil {
			logger.ErrorContext(ctx, "browser holds: runs' seconds sweep failed", slog.String("err", err.Error()))
		} else if n > 0 {
			logger.InfoContext(ctx, "browser holds: runs with no report charged alone", slog.Int("runs", n))
		}
		if now.Sub(pruned) >= time.Hour {
			if err := m.PruneBrowser(ctx, now); err != nil {
				logger.ErrorContext(ctx, "browser holds: prune failed", slog.String("err", err.Error()))
			} else {
				pruned = now
			}
		}
	}
}
