package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/kiff/cloud/api/internal/auth"
)

// A voice call's session (auth.SessionPurposeVoice):
//
//	POST /v1/me/sessions/voice {taf}   a short-lived, view-only session for one call
//
// tafs cloud asks for it with the person's own session while they start a
// call from their phone or computer, and hands it to the call. It reaches
// only the reads a spoken send needs (auth.VoiceRouteAllowed), approves
// nothing, lives at most auth.VoiceSessionTTL and no longer than the session
// it was asked on, and ends with that session. A person has one at a time.

type voiceSessionRequest struct {
	Taf string `json:"taf"`
}

type voiceSessionResponse struct {
	AccessToken string    `json:"access_token"`
	TokenType   string    `json:"token_type"`
	SessionID   string    `json:"session_id"`
	ExpiresIn   int       `json:"expires_in"`
	ExpiresAt   time.Time `json:"expires_at"`
	Taf         string    `json:"taf"`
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
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&req); err != nil || !auth.ValidVoiceTaf(req.Taf) {
		voiceRefusal(w, http.StatusBadRequest, "invalid_taf", "name the taf the call is with")
		return
	}
	switch _, open, err := h.sessions.LiveVoiceSession(r.Context(), parent.Tenant, parent.Subject, now); {
	case err != nil:
		h.logger.ErrorContext(r.Context(), "voice session: read open call failed", slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "try_again"})
		return
	case open:
		voiceRefusal(w, http.StatusConflict, "voice_session_open", "a voice call is already open; end it first")
		return
	}
	gen, err := auth.NewDevSessionToken()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not mint a session"})
		return
	}
	expires := now.Add(auth.VoiceSessionTTL)
	if parent.ExpiresAt.Before(expires) {
		expires = parent.ExpiresAt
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
		ParentID:     parent.ID,
	}
	if err := h.sessions.Insert(r.Context(), sess); err != nil {
		if errors.Is(err, auth.ErrTestTenantKey) {
			writeTestTenantKey(w, err)
			return
		}
		h.logger.ErrorContext(r.Context(), "voice session: insert failed", slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not persist the session"})
		return
	}
	writeJSON(w, http.StatusCreated, voiceSessionResponse{AccessToken: gen.Plaintext, TokenType: "Bearer", SessionID: sess.ID,
		ExpiresIn: int(expires.Sub(now).Seconds()), ExpiresAt: expires.UTC(), Taf: req.Taf})
}
