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

// A voice call's session (auth.SessionPurposeVoice):
//
//	POST /v1/me/sessions/voice {taf, agent}   a short-lived, view-only session for one call
//
// tafs cloud asks for it with the person's own session while they start a
// call from their phone or computer, and hands it to the call. It reaches
// only the reads a spoken send needs (auth.VoiceRouteAllowed), approves
// nothing, lives at most auth.VoiceSessionTTL and no longer than the session
// it was asked on, and ends with that session. Of the account's agents, it
// asks a run grant for and reads the halt of only the taf's own. A person
// has one at a time.
//
// With the meter set up (WithVoiceHolds), the session comes with the call's
// hold, made in the same transaction: the most the call may last
// (max_seconds, asked no longer than tafs's own rules allow), the included
// seconds of it and the credits held for the rest, and the hold's key,
// answered here once. A call that couldn't last a minute is a 402
// (voice_credits, or no_plan) and makes neither.

type voiceSessionRequest struct {
	Taf   string `json:"taf"`
	Agent string `json:"agent"`
	// MaxSeconds is the longest tafs's own rules let the call last (the
	// day's minutes left); 0 or absent, the longest a call lasts.
	MaxSeconds int64 `json:"max_seconds,omitempty"`
}

// voiceSessionTx is a session store that runs the call's hold in the voice
// session's own transaction.
type voiceSessionTx interface {
	InsertVoiceSessionWithin(ctx context.Context, sess auth.DeveloperSession, now time.Time, within func(context.Context, pgx.Tx) error) error
}

// WithVoiceHolds makes each voice session's call hold from the account's
// credits and included seconds (VoiceMeter).
func (h *DeviceAuthHandler) WithVoiceHolds(v *VoiceMeter) *DeviceAuthHandler {
	h.voiceHolds = v
	return h
}

// voiceHoldAnswer is the hold, as the voice session's answer carries it:
// to tafs cloud, which keeps the key and gives the app none of it.
type voiceHoldAnswer struct {
	ID  string `json:"id"`
	Key string `json:"key"`
	// MaxSeconds is the most the call may last; IncludedSeconds of it come
	// from the period's included seconds, and HeldCredits are held for the
	// rest.
	MaxSeconds      int64 `json:"max_seconds"`
	IncludedSeconds int64 `json:"included_seconds"`
	HeldCredits     int64 `json:"held_credits"`
	// IncludedLeft are the period's included seconds left before the call,
	// and PeriodEnds when they're renewed.
	IncludedLeft     int64     `json:"included_seconds_left"`
	PeriodEnds       time.Time `json:"period_ends"`
	CreditsPerMinute int64     `json:"credits_per_minute"`
}

// voiceMinLeft is the least a voice session's parent must have left: a call
// that couldn't last a minute isn't started.
const voiceMinLeft = time.Minute

type voiceSessionResponse struct {
	AccessToken string    `json:"access_token"`
	TokenType   string    `json:"token_type"`
	SessionID   string    `json:"session_id"`
	ExpiresIn   int       `json:"expires_in"`
	ExpiresAt   time.Time `json:"expires_at"`
	Taf         string    `json:"taf"`
	Agent       string    `json:"agent"`
	// Hold is the call's hold; absent where no meter is set up.
	Hold *voiceHoldAnswer `json:"hold,omitempty"`
}

func voiceRefusal(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}

func (h *DeviceAuthHandler) voiceSession(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	// Never on a voice session (the route list refuses it before here too):
	// a call's session can't make another.
	if id.IsVoice() {
		voiceRefusal(w, http.StatusForbidden, "voice_session_scope", "a voice call's session can't start another")
		return
	}
	if id.Method != auth.MethodDeveloper {
		voiceRefusal(w, http.StatusForbidden, "device_session_required", "a voice call starts from the app on a signed-in phone or computer")
		return
	}
	parsed, perr := auth.ParseDevSessionToken(strings.TrimSpace(strings.TrimPrefix(r.Header.Get("Authorization"), "Bearer ")))
	if perr != nil {
		voiceRefusal(w, http.StatusForbidden, "device_session_required", "a voice call starts from the app on a signed-in phone or computer")
		return
	}
	now := h.clock()
	parent, err := h.sessions.GetByHash(r.Context(), parsed.Hash, now)
	if err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "session_ended"})
		return
	}
	// The parent is the request's own session: its device, account and person.
	if parent.Purpose != "" || parent.DeviceID == "" || parent.Tenant != id.Tenant || parent.Subject != id.Subject {
		voiceRefusal(w, http.StatusForbidden, "device_session_required", "a voice call starts from the app on a signed-in phone or computer")
		return
	}
	var req voiceSessionRequest
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil || !auth.ValidVoiceTaf(req.Taf) || !auth.ValidVoiceTaf(req.Agent) {
		voiceRefusal(w, http.StatusBadRequest, "invalid_taf", "name the taf the call is with and its agent")
		return
	}
	// It lives no longer than its parent, a test key's shorter lifetime
	// included.
	expires := now.Add(auth.VoiceSessionTTL)
	for _, end := range []time.Time{parent.ExpiresAt,
		parent.CreatedAt.Add(h.keys.SessionLifetime(h.sessionTTL, parent.Tenant, parent.DevicePublicKey, parent.ApprovalPublicKey))} {
		if end.Before(expires) {
			expires = end
		}
	}
	if expires.Sub(now) < voiceMinLeft {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "session_ended"})
		return
	}
	gen, err := auth.NewDevSessionToken()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not mint a session"})
		return
	}
	sess := auth.DeveloperSession{
		ID:           ulid.MustNew(ulid.Timestamp(now), ulid.DefaultEntropy()).String(),
		Subject:      parent.Subject,
		Tenant:       parent.Tenant,
		Label:        auth.VoiceSessionLabel,
		TokenHash:    gen.Hash,
		CreatedAt:    now,
		ExpiresAt:    expires,
		DeviceID:     parent.DeviceID,
		ApprovalMode: auth.ApprovalModeView,
		Purpose:      auth.SessionPurposeVoice,
		TafID:        req.Taf,
		AgentID:      req.Agent,
		ParentID:     parent.ID,
	}
	var grant VoiceHoldGrant
	insert := func() error { return h.sessions.InsertVoiceSession(r.Context(), sess, now) }
	if h.voiceHolds != nil {
		store, ok := h.sessions.(voiceSessionTx)
		if !ok {
			h.logger.ErrorContext(r.Context(), "voice session: the session store can't hold a call")
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not hold the call"})
			return
		}
		insert = func() error {
			return store.InsertVoiceSessionWithin(r.Context(), sess, now, func(ctx context.Context, tx pgx.Tx) error {
				var err error
				grant, err = h.voiceHolds.Hold(ctx, tx, VoiceHoldAsk{Tenant: sess.Tenant, Taf: req.Taf, Agent: req.Agent,
					Subject: sess.Subject, Session: sess.ID, Want: max(req.MaxSeconds, 0)}, now)
				return err
			})
		}
	}
	if err := insert(); err != nil {
		var refused errVoiceRefused
		if errors.As(err, &refused) {
			if refused.cap.Why == meter.WhyVoiceNoPlan {
				voiceRefusal(w, http.StatusPaymentRequired, meter.WhyVoiceNoPlan, "a voice call needs a plan")
				return
			}
			// A Company account whose calls go past its credits has its own
			// code at the spend limit, so the app says what lets the calls go
			// on: raising the limit, not letting calls past the credits.
			if refused.limit {
				voiceRefusal(w, http.StatusPaymentRequired, meter.WhyCompanyLimit, "the company's monthly spend limit is reached")
				return
			}
			// On Company's plan the credits ran out with voice into the spend
			// limit off (on, it's company_limit above): spend_limit says a
			// billing admin can let calls go on, so the app's words say who,
			// and never promise a setting another plan doesn't have.
			if refused.company {
				writeJSON(w, http.StatusPaymentRequired, map[string]any{"error": meter.WhyVoiceCredits,
					"message": "not enough included minutes or credits left for a minute's call", "spend_limit": true})
				return
			}
			voiceRefusal(w, http.StatusPaymentRequired, meter.WhyVoiceCredits, "not enough included minutes or credits left for a minute's call")
			return
		}
		if errors.Is(err, auth.ErrVoiceSessionOpen) {
			voiceRefusal(w, http.StatusConflict, "voice_session_open", "a voice call is already open on another device; end it first")
			return
		}
		if errors.Is(err, auth.ErrTestTenantKey) {
			writeTestTenantKey(w, err)
			return
		}
		h.logger.ErrorContext(r.Context(), "voice session: insert failed", slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not persist the session"})
		return
	}
	resp := voiceSessionResponse{AccessToken: gen.Plaintext, TokenType: "Bearer", SessionID: sess.ID,
		ExpiresIn: int(expires.Sub(now).Seconds()), ExpiresAt: expires.UTC(), Taf: req.Taf, Agent: req.Agent}
	if grant.Key != "" {
		g := grant.Hold
		resp.Hold = &voiceHoldAnswer{ID: g.ID, Key: grant.Key, MaxSeconds: g.MaxSeconds, IncludedSeconds: g.IncludedSeconds,
			HeldCredits: g.HeldCredits, IncludedLeft: grant.Cap.IncludedLeft, PeriodEnds: g.PeriodEnd,
			CreditsPerMinute: meter.VoiceCreditsPerMinute}
	}
	writeJSON(w, http.StatusCreated, resp)
}
