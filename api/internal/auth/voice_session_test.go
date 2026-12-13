package auth

import (
	"context"
	"crypto/elliptic"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

type voiceRig struct {
	t        *testing.T
	ctx      context.Context
	now      time.Time
	sessions *MemoryDeveloperSessionStore
	devices  *MemoryDeviceStore
	mw       *Middleware
	phone    ApprovalDevice
	parent   GeneratedDevSession
}

func newVoiceRig(t *testing.T) *voiceRig {
	t.Helper()
	r := &voiceRig{t: t, ctx: context.Background(), now: time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC),
		sessions: NewMemoryDeveloperSessionStore(), devices: NewMemoryDeviceStore()}
	_, pub := testDeviceKey(t, elliptic.P256())
	der, _ := ParseDeviceKey(pub)
	r.phone = ApprovalDevice{ID: NewDeviceID(), Tenant: "tenant-9", Subject: "human-1", Name: "tafs on Pixel", Platform: "android", PublicKey: der, CreatedAt: r.now}
	if err := r.devices.Insert(r.ctx, r.phone); err != nil {
		t.Fatal(err)
	}
	r.parent, _ = NewDevSessionToken()
	if err := r.sessions.Insert(r.ctx, DeveloperSession{ID: "sess-phone", Subject: "human-1", Tenant: "tenant-9", TokenHash: r.parent.Hash,
		CreatedAt: r.now, ExpiresAt: r.now.Add(90 * 24 * time.Hour), DevicePublicKey: der, DeviceID: r.phone.ID,
		ApprovalPublicKey: der, ApprovalMode: ApprovalModeKey}); err != nil {
		t.Fatal(err)
	}
	resolver := NewMapResolver()
	r.mw = NewMiddleware(NewStubProvider(resolver), NewMemoryAPIKeyStore(), resolver, WithClock(fixedClock(r.now)),
		WithDeveloperSessions(r.sessions), WithDevices(r.devices))
	return r
}

// voice inserts a voice session; edit adjusts it first.
func (r *voiceRig) voice(id string, edit func(*DeveloperSession)) GeneratedDevSession {
	r.t.Helper()
	gen, _ := NewDevSessionToken()
	s := DeveloperSession{ID: id, Subject: "human-1", Tenant: "tenant-9", Label: VoiceSessionLabel, TokenHash: gen.Hash,
		CreatedAt: r.now, ExpiresAt: r.now.Add(VoiceSessionTTL), DeviceID: r.phone.ID, ApprovalMode: ApprovalModeView,
		Purpose: SessionPurposeVoice, TafID: "taf_outlook", AgentID: "agt_outlook", ParentID: "sess-phone"}
	if edit != nil {
		edit(&s)
	}
	if err := r.sessions.Insert(r.ctx, s); err != nil {
		r.t.Fatal(err)
	}
	return gen
}

func (r *voiceRig) serve(method, path, token string) (Identity, *httptest.ResponseRecorder) {
	var got Identity
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(method, path, strings.NewReader("{}"))
	req.Header.Set("Authorization", "Bearer "+token)
	r.mw.Wrap(http.HandlerFunc(func(_ http.ResponseWriter, q *http.Request) { got, _ = IdentityFrom(q.Context()) })).ServeHTTP(rec, req)
	return got, rec
}

func TestVoiceSessionIsViewOnlyAndNamesItsTaf(t *testing.T) {
	t.Parallel()
	r := newVoiceRig(t)
	tok := r.voice("sess-voice", nil)
	got, rec := r.serve(http.MethodGet, "/v1/me", tok.Plaintext)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /v1/me with a voice session: %d %s", rec.Code, rec.Body)
	}
	if !got.IsVoice() || got.SessionTaf != "taf_outlook" {
		t.Errorf("identity purpose/taf = %q/%q", got.SessionPurpose, got.SessionTaf)
	}
	if !got.ViewOnly() || got.ApprovalMode != ApprovalModeView || got.ApprovalKey != nil {
		t.Errorf("a voice session must approve nothing: mode %q, key %v", got.ApprovalMode, got.ApprovalKey != nil)
	}
	if got.Subject != "human-1" || got.Tenant != "tenant-9" || got.DeviceID != r.phone.ID {
		t.Errorf("identity = %+v", got)
	}
	// Whatever its record says, it approves nothing.
	sneaky := r.voice("sess-voice-key", func(s *DeveloperSession) { s.ApprovalMode, s.ApprovalPublicKey = ApprovalModeKey, []byte{1} })
	_ = r.sessions.Revoke(r.ctx, "sess-voice", r.now)
	if got, rec := r.serve(http.MethodGet, "/v1/me", sneaky.Plaintext); rec.Code != http.StatusOK || !got.ViewOnly() || got.ApprovalKey != nil {
		t.Errorf("a voice session stored with a key: %d, view %v", rec.Code, got.ViewOnly())
	}
}

func TestVoiceSessionReachesOnlyItsRoutes(t *testing.T) {
	t.Parallel()
	r := newVoiceRig(t)
	tok := r.voice("sess-voice", nil)
	for _, c := range []struct {
		method, path string
		want         bool
	}{
		{"GET", "/v1/me", true},
		{"GET", "/v1/me/mandates?include=use", true},
		{"GET", "/v1/me/card-exceptions?status=held", true},
		{"GET", "/v1/me/agent-drafts/drf_1", true},
		{"GET", "/v1/agents/agt_outlook/halt", true},
		{"GET", "/v1/agents/agt_other/halt", false},
		{"POST", "/v1/auth/device/logout", true},
		{"POST", "/v1/auth/device/logout?all=false", true},
		{"POST", "/v1/auth/device/logout?all=true", false},
		{"POST", "/v1/me/sessions/voice", false},
		{"GET", "/v1/me/devices", false},
		{"DELETE", "/v1/me/devices/dev_1", false},
		{"POST", "/v1/me/device/approval-key", false},
		{"GET", "/v1/me/export", false},
		{"GET", "/v1/me/export/mine", false},
		{"POST", "/v1/me/mandates", false},
		{"GET", "/v1/me/agent-drafts/drf_1/trial", false},
		{"POST", "/v1/halt", false},
		{"GET", "/v1/keys", false},
	} {
		_, rec := r.serve(c.method, c.path, tok.Plaintext)
		refused := rec.Code == http.StatusForbidden && strings.Contains(rec.Body.String(), "voice_session_scope")
		if refused == c.want {
			t.Errorf("%s %s: %d %s (want reached %v)", c.method, c.path, rec.Code, rec.Body, c.want)
		}
	}
	// The person's own session is untouched by the list.
	if _, rec := r.serve(http.MethodGet, "/v1/me/devices", r.parent.Plaintext); rec.Code != http.StatusOK {
		t.Errorf("the parent session on its devices: %d", rec.Code)
	}
}

func TestVoiceSessionEndsWithItsParent(t *testing.T) {
	t.Parallel()
	ok := func(r *voiceRig, tok GeneratedDevSession) int {
		_, rec := r.serve(http.MethodGet, "/v1/me", tok.Plaintext)
		return rec.Code
	}
	t.Run("parent signed out", func(t *testing.T) {
		r := newVoiceRig(t)
		tok := r.voice("sess-voice", nil)
		if err := r.sessions.RevokeByHash(r.ctx, r.parent.Hash, r.now); err != nil {
			t.Fatal(err)
		}
		if code := ok(r, tok); code != http.StatusUnauthorized {
			t.Errorf("after the parent's sign-out: %d", code)
		}
		if s, _ := r.sessions.GetByID(r.ctx, "sess-voice", r.now); !s.IsRevoked() {
			t.Error("the sign-out didn't revoke the voice session's row")
		}
	})
	t.Run("device removed", func(t *testing.T) {
		r := newVoiceRig(t)
		tok := r.voice("sess-voice", nil)
		if err := r.devices.Revoke(r.ctx, r.phone.ID, r.now); err != nil {
			t.Fatal(err)
		}
		if code := ok(r, tok); code != http.StatusUnauthorized {
			t.Errorf("after the device's removal, before its 11 minutes: %d", code)
		}
	})
	t.Run("parent ended without a cascade", func(t *testing.T) {
		// The parent's state is read on every use: a parent past its expiry
		// ends the child even with no revoke at all.
		r := newVoiceRig(t)
		old, _ := NewDevSessionToken()
		if err := r.sessions.Insert(r.ctx, DeveloperSession{ID: "sess-old", Subject: "human-1", Tenant: "tenant-9", TokenHash: old.Hash,
			CreatedAt: r.now.Add(-2 * time.Hour), ExpiresAt: r.now.Add(-time.Minute), DeviceID: r.phone.ID}); err != nil {
			t.Fatal(err)
		}
		tok := r.voice("sess-voice", func(s *DeveloperSession) { s.ParentID = "sess-old" })
		if code := ok(r, tok); code != http.StatusUnauthorized {
			t.Errorf("a voice session whose parent expired: %d", code)
		}
	})
	t.Run("parent is someone else's", func(t *testing.T) {
		r := newVoiceRig(t)
		theirs, _ := NewDevSessionToken()
		if err := r.sessions.Insert(r.ctx, DeveloperSession{ID: "sess-theirs", Subject: "human-2", Tenant: "tenant-9", TokenHash: theirs.Hash,
			CreatedAt: r.now, ExpiresAt: r.now.Add(time.Hour)}); err != nil {
			t.Fatal(err)
		}
		tok := r.voice("sess-voice", func(s *DeveloperSession) { s.ParentID = "sess-theirs" })
		if code := ok(r, tok); code != http.StatusUnauthorized {
			t.Errorf("a voice session on another person's session: %d", code)
		}
	})
	t.Run("no parent, no agent, or longer than a call", func(t *testing.T) {
		r := newVoiceRig(t)
		orphan := r.voice("sess-orphan", func(s *DeveloperSession) { s.ParentID = "" })
		agentless := r.voice("sess-agentless", func(s *DeveloperSession) { s.AgentID = "" })
		long := r.voice("sess-long", func(s *DeveloperSession) { s.ExpiresAt = r.now.Add(time.Hour) })
		for name, tok := range map[string]GeneratedDevSession{"orphan": orphan, "agentless": agentless, "long": long} {
			if code := ok(r, tok); code != http.StatusUnauthorized {
				t.Errorf("%s: %d", name, code)
			}
		}
	})
}

func TestVoiceSessionTakesNoApprovalKey(t *testing.T) {
	t.Parallel()
	r := newVoiceRig(t)
	r.voice("sess-voice", nil)
	if _, err := r.sessions.SetApprovalKey(r.ctx, "sess-voice", []byte{1, 2}, r.now); !errors.Is(err, ErrDevSessionNotFound) {
		t.Errorf("SetApprovalKey on a voice session: %v", err)
	}
	if _, err := r.sessions.ReplaceApprovalKey(r.ctx, "sess-voice", []byte{1, 2}, r.now); !errors.Is(err, ErrDevSessionNotFound) {
		t.Errorf("ReplaceApprovalKey on a voice session: %v", err)
	}
}

func TestInsertVoiceSessionOneCallAtATime(t *testing.T) {
	t.Parallel()
	r := newVoiceRig(t)
	other, _ := NewDevSessionToken()
	if err := r.sessions.Insert(r.ctx, DeveloperSession{ID: "sess-laptop", Subject: "human-1", Tenant: "tenant-9", TokenHash: other.Hash,
		CreatedAt: r.now, ExpiresAt: r.now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	voice := func(id, parent string, at time.Time) error {
		gen, _ := NewDevSessionToken()
		return r.sessions.InsertVoiceSession(r.ctx, DeveloperSession{ID: id, Subject: "human-1", Tenant: "tenant-9", TokenHash: gen.Hash,
			CreatedAt: at, ExpiresAt: at.Add(VoiceSessionTTL), ApprovalMode: ApprovalModeView, Purpose: SessionPurposeVoice,
			TafID: "taf_outlook", AgentID: "agt_outlook", ParentID: parent}, at)
	}
	revoked := func(id string) bool { s, _ := r.sessions.GetByID(r.ctx, id, r.now); return s.IsRevoked() }
	if err := voice("v1", "sess-phone", r.now); err != nil {
		t.Fatal(err)
	}
	// Another device can't open a second call while this one lives.
	if err := voice("v2", "sess-laptop", r.now); !errors.Is(err, ErrVoiceSessionOpen) {
		t.Errorf("a second call from another device: %v", err)
	}
	// The same device starting again replaces it (a crashed call doesn't lock it out).
	if err := voice("v3", "sess-phone", r.now); err != nil || !revoked("v1") {
		t.Errorf("a call started again from the same device: %v, old ended %v", err, revoked("v1"))
	}
	// A call past its 11 minutes no longer holds the line.
	if err := voice("v4", "sess-laptop", r.now.Add(VoiceSessionTTL)); err != nil || !revoked("v3") {
		t.Errorf("a call after the last one's expiry: %v", err)
	}
	// Nor does one whose parent has ended.
	if err := r.sessions.Revoke(r.ctx, "sess-laptop", r.now); err != nil {
		t.Fatal(err)
	}
	if err := voice("v5", "sess-phone", r.now); err != nil {
		t.Errorf("a call after the other device's sign-out: %v", err)
	}
}

// A long call's voice session renewed through its hold lives on: up to
// VoiceSessionTTL from its renewal, never past its parent. A session already
// ended, revoked, or whose parent ended isn't renewed, and a renewed one
// still can't name an expiry longer than a renewal gives.
func TestAVoiceSessionRenewedLivesFromItsRenewal(t *testing.T) {
	t.Parallel()
	r := newVoiceRig(t)
	now := r.now
	resolver := NewMapResolver()
	mw := NewMiddleware(NewStubProvider(resolver), NewMemoryAPIKeyStore(), resolver, WithClock(func() time.Time { return now }),
		WithDeveloperSessions(r.sessions), WithDevices(r.devices))
	use := func(tok GeneratedDevSession) int {
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/v1/me", nil)
		req.Header.Set("Authorization", "Bearer "+tok.Plaintext)
		mw.Wrap(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {})).ServeHTTP(rec, req)
		return rec.Code
	}
	tok := r.voice("sess-voice", nil)
	late := r.voice("sess-late", nil)
	far := r.now.Add(24 * time.Hour)

	now = r.now.Add(8 * time.Minute)
	got, err := r.sessions.RenewVoiceSession(r.ctx, "sess-voice", now, far)
	if err != nil || !got.ExpiresAt.Equal(now.Add(VoiceSessionTTL)) || got.RenewedAt == nil || !got.RenewedAt.Equal(now) {
		t.Fatalf("renewed at 8 minutes: %v %+v", err, got)
	}
	now = r.now.Add(12 * time.Minute)
	if code := use(tok); code != http.StatusOK {
		t.Errorf("the renewed session at 12 minutes: %d", code)
	}
	if code := use(late); code != http.StatusUnauthorized {
		t.Errorf("the session never renewed, at 12 minutes: %d", code)
	}
	// A renewal after the session's end: it stays ended.
	if _, err := r.sessions.RenewVoiceSession(r.ctx, "sess-late", now, far); !errors.Is(err, ErrDevSessionNotFound) {
		t.Errorf("a renewal after the end: %v", err)
	}
	if s, _ := r.sessions.GetByID(r.ctx, "sess-late", now); s.RenewedAt != nil || !s.ExpiresAt.Equal(r.now.Add(VoiceSessionTTL)) {
		t.Errorf("a late renewal changed the session: %+v", s)
	}
	// A renewal only goes VoiceSessionTTL from itself.
	long := r.voice("sess-long", func(s *DeveloperSession) {
		at := now.Add(-time.Minute)
		s.RenewedAt, s.ExpiresAt = &at, at.Add(time.Hour)
	})
	if code := use(long); code != http.StatusUnauthorized {
		t.Errorf("a renewed session living an hour: %d", code)
	}
	// Not a voice session, or a revoked one: not renewed.
	if _, err := r.sessions.RenewVoiceSession(r.ctx, "sess-phone", now, far); !errors.Is(err, ErrDevSessionNotFound) {
		t.Errorf("the phone's own session renewed: %v", err)
	}
	if err := r.sessions.Revoke(r.ctx, "sess-voice", now); err != nil {
		t.Fatal(err)
	}
	if _, err := r.sessions.RenewVoiceSession(r.ctx, "sess-voice", now, far); !errors.Is(err, ErrDevSessionNotFound) {
		t.Errorf("a revoked voice session renewed: %v", err)
	}

	// Never past what the call paid for: until bounds it, and an until already
	// passed renews nothing.
	r.voice("sess-paid", nil)
	if got, err := r.sessions.RenewVoiceSession(r.ctx, "sess-paid", r.now.Add(time.Minute), r.now.Add(3*time.Minute)); err != nil || !got.ExpiresAt.Equal(r.now.Add(3*time.Minute)) {
		t.Errorf("renewed past what the call paid for: %v %v", err, got.ExpiresAt)
	}
	if _, err := r.sessions.RenewVoiceSession(r.ctx, "sess-paid", r.now.Add(2*time.Minute), r.now.Add(2*time.Minute)); !errors.Is(err, ErrDevSessionNotFound) {
		t.Errorf("renewed after what the call paid for: %v", err)
	}
	if s, _ := r.sessions.GetByID(r.ctx, "sess-paid", r.now); !s.ExpiresAt.Equal(r.now.Add(3 * time.Minute)) {
		t.Errorf("a renewal after the paid time moved the session: %v", s.ExpiresAt)
	}

	// Never past its parent: a parent ending in 5 minutes bounds it; an
	// ended parent refuses it.
	soon, _ := NewDevSessionToken()
	if err := r.sessions.Insert(r.ctx, DeveloperSession{ID: "sess-soon", Subject: "human-1", Tenant: "tenant-9", TokenHash: soon.Hash,
		CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute), DeviceID: r.phone.ID}); err != nil {
		t.Fatal(err)
	}
	r.voice("sess-child", func(s *DeveloperSession) {
		s.ParentID, s.CreatedAt, s.ExpiresAt = "sess-soon", now, now.Add(VoiceSessionTTL)
	})
	if got, err := r.sessions.RenewVoiceSession(r.ctx, "sess-child", now.Add(time.Minute), far); err != nil || !got.ExpiresAt.Equal(now.Add(5*time.Minute)) {
		t.Errorf("renewed past its parent: %v %v", err, got.ExpiresAt)
	}
	if _, err := r.sessions.RenewVoiceSession(r.ctx, "sess-child", now.Add(5*time.Minute), far); !errors.Is(err, ErrDevSessionNotFound) {
		t.Errorf("renewed with its parent ended: %v", err)
	}
}
