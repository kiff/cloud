package auth

import (
	"context"
	"errors"
	"net/http"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A voice session is the credential a voice call acts with: a short-lived
// developer session that tafs cloud asks for on the person's own session
// (its parent) while they start a call, for one taf and its agent. It is view-only, so
// nothing it signs approves, and it reaches only the reads a spoken send
// needs, plus its own sign-out. It lives as long as a call can, and ends with
// its parent: a sign-out, a removed device or a revoked parent ends it at its
// next use.
const (
	// SessionPurposeVoice is DeveloperSession.Purpose for a voice session.
	SessionPurposeVoice = "voice"

	// VoiceSessionTTL is how long a voice session lives at most from its
	// making or its last renewal: a long call's relay renews it through the
	// call's hold while the call is open (RenewVoiceSession).
	VoiceSessionTTL = 11 * time.Minute

	// VoiceSessionLabel is the label a voice session is stored with.
	VoiceSessionLabel = "Voice call"
)

// voiceTaf is the shape of a taf id a voice session may name.
var voiceTaf = regexp.MustCompile(`^[A-Za-z0-9_-]{1,128}$`)

// ValidVoiceTaf reports whether taf is an id a voice session may be bound to.
func ValidVoiceTaf(taf string) bool { return voiceTaf.MatchString(taf) }

// voiceRoutes are the only routes a voice session reaches: who it is, the
// reads tafs cloud makes on the person's behalf while it takes a spoken
// send, reads whether the taf's agent is stopped, or reads the taf's
// conversation, results and held records, and its own sign-out. It never
// stops or starts an agent itself. Everything else is refused, so a route
// added later is closed to a voice session until it's listed here.
var voiceRoutes = []string{
	"GET /v1/me",
	"GET /v1/me/access",
	"GET /v1/me/agents",
	"GET /v1/me/mandates",
	"GET /v1/me/card-exceptions",
	"GET /v1/me/did-this-happen",
	"GET /v1/me/agent-drafts",
	// The run grant a send's run carries: it names the person and the
	// agent, and each of the run's calls checks their access again. The
	// handler holds a voice session's grant to its own taf's agent, and
	// it ends when the voice session does.
	"POST /v1/me/run-grants",
	"GET /v1/me/usage/credits/runs",
	"GET /v1/halt",
	// Its own sign-out: the relay ends the session when the call ends. A
	// voice session never signs out everywhere (the handler refuses it).
	"POST /v1/auth/device/logout",
}

// VoiceRouteAllowed reports whether r may be served to the voice session id.
// Of the account's agents it reads the halt of only its taf's; the run-grant
// handler holds its grant to that agent too.
func VoiceRouteAllowed(r *http.Request, id Identity) bool {
	path := strings.TrimRight(r.URL.Path, "/")
	if r.Method == http.MethodPost && path == "/v1/auth/device/logout" && strings.EqualFold(strings.TrimSpace(r.URL.Query().Get("all")), "true") {
		return false
	}
	if r.Method == http.MethodGet {
		if rest, ok := strings.CutPrefix(path, "/v1/me/agent-drafts/"); ok && rest != "" && !strings.Contains(rest, "/") {
			return true
		}
		if rest, ok := strings.CutPrefix(path, "/v1/agents/"); ok {
			if agent, ok := strings.CutSuffix(rest, "/halt"); ok && agent != "" && agent == id.SessionAgent {
				return true
			}
		}
	}
	return slices.Contains(voiceRoutes, r.Method+" "+path)
}

// IsVoice reports whether id is a voice session.
func (id Identity) IsVoice() bool { return id.SessionPurpose == SessionPurposeVoice }

func voiceForbidden(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, map[string]string{"error": "voice_session_scope",
		"message": "a voice call's session reads what its call needs and does nothing else"})
}

// VoiceSessionRenewer renews a long call's voice session (the memory and
// Postgres stores, and a guarded one over either).
type VoiceSessionRenewer interface {
	RenewVoiceSession(ctx context.Context, id string, now, until time.Time) (DeveloperSession, error)
}

// lifeFrom is when a voice session's lifetime runs from: its last renewal,
// or its making.
func (s DeveloperSession) lifeFrom() time.Time {
	if s.RenewedAt != nil && s.RenewedAt.After(s.CreatedAt) {
		return *s.RenewedAt
	}
	return s.CreatedAt
}

// checkVoiceSession is a voice session's check on every use, beside its own
// record's: its parent must still be live, on the same account and person,
// and the session must be a voice session within its lifetime. A sign-out,
// a removed device or a revoked parent ends it here at once, whatever a
// revoke's cascade did.
func (m *Middleware) checkVoiceSession(ctx context.Context, sess DeveloperSession) (DeveloperSession, error) {
	if sess.Purpose != SessionPurposeVoice || sess.ParentID == "" || sess.AgentID == "" || sess.ExpiresAt.Sub(sess.lifeFrom()) > VoiceSessionTTL {
		return DeveloperSession{}, ErrDevSessionRevoked
	}
	parent, err := m.devSessions.GetByID(ctx, sess.ParentID, m.clock())
	switch {
	case errors.Is(err, ErrDevSessionNotFound), errors.Is(err, ErrDevSessionRevoked), errors.Is(err, ErrDevSessionExpired):
		return DeveloperSession{}, ErrDevSessionRevoked
	case err != nil:
		return DeveloperSession{}, errors.Join(ErrResolverUnavailable, err)
	}
	if parent.Purpose != "" || parent.Tenant != sess.Tenant || parent.Subject != sess.Subject || parent.DeviceID != sess.DeviceID {
		return DeveloperSession{}, ErrDevSessionRevoked
	}
	return parent, nil
}
