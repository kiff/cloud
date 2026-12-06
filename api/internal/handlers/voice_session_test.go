package handlers_test

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
)

type voiceMintRig struct {
	t        *testing.T
	now      time.Time
	sessions *auth.MemoryDeveloperSessionStore
	devices  *auth.MemoryDeviceStore
	h        http.Handler
	phone    auth.ApprovalDevice
	token    string
	laptop   string
}

func newVoiceMintRig(t *testing.T) *voiceMintRig {
	t.Helper()
	ctx := context.Background()
	r := &voiceMintRig{t: t, now: time.Date(2026, 12, 6, 2, 0, 0, 0, time.UTC),
		sessions: auth.NewMemoryDeveloperSessionStore(), devices: auth.NewMemoryDeviceStore()}
	_, der := p256(t)
	r.phone = auth.ApprovalDevice{ID: auth.NewDeviceID(), Tenant: "tenant-1", Subject: "user-abc", Name: "tafs on Pixel", Platform: "android", PublicKey: der, CreatedAt: r.now}
	if err := r.devices.Insert(ctx, r.phone); err != nil {
		t.Fatal(err)
	}
	gen, _ := auth.NewDevSessionToken()
	r.token = gen.Plaintext
	if err := r.sessions.Insert(ctx, auth.DeveloperSession{ID: "sess-phone", Subject: "user-abc", Tenant: "tenant-1", TokenHash: gen.Hash,
		CreatedAt: r.now, ExpiresAt: r.now.Add(90 * 24 * time.Hour), DevicePublicKey: der, DeviceID: r.phone.ID, ApprovalMode: auth.ApprovalModeKey}); err != nil {
		t.Fatal(err)
	}
	_, lder := p256(t)
	laptop := auth.ApprovalDevice{ID: auth.NewDeviceID(), Tenant: "tenant-1", Subject: "user-abc", Name: "tafs on Mac", Platform: "macos", PublicKey: lder, CreatedAt: r.now}
	if err := r.devices.Insert(ctx, laptop); err != nil {
		t.Fatal(err)
	}
	lgen, _ := auth.NewDevSessionToken()
	r.laptop = lgen.Plaintext
	if err := r.sessions.Insert(ctx, auth.DeveloperSession{ID: "sess-mac", Subject: "user-abc", Tenant: "tenant-1", TokenHash: lgen.Hash,
		CreatedAt: r.now, ExpiresAt: r.now.Add(90 * 24 * time.Hour), DevicePublicKey: lder, DeviceID: laptop.ID, ApprovalMode: auth.ApprovalModeKey}); err != nil {
		t.Fatal(err)
	}
	clock := func() time.Time { return r.now }
	resolver := auth.NewMapResolver()
	mw := auth.NewMiddleware(auth.NewStubProvider(resolver), auth.NewMemoryAPIKeyStore(), resolver, auth.WithClock(clock),
		auth.WithDeveloperSessions(r.sessions), auth.WithDevices(r.devices))
	mux := http.NewServeMux()
	handlers.NewDeviceAuthHandler(r.sessions, handlers.WithDeviceStore(r.devices), handlers.WithDeviceClock(clock)).RegisterAuthenticated(mux)
	r.h = mw.Wrap(mux)
	return r
}

func (r *voiceMintRig) do(method, path, token, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	req.Header.Set("Authorization", "Bearer "+token)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	r.h.ServeHTTP(rec, req)
	return rec
}

func (r *voiceMintRig) mint(token string) (*httptest.ResponseRecorder, map[string]any) {
	rec := r.do(http.MethodPost, "/v1/me/sessions/voice", token, `{"taf":"taf_outlook","agent":"agt_outlook"}`)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec, out
}

func TestVoiceSessionMint(t *testing.T) {
	t.Parallel()
	r := newVoiceMintRig(t)
	rec, out := r.mint(r.token)
	if rec.Code != http.StatusCreated {
		t.Fatalf("mint: %d %s", rec.Code, rec.Body)
	}
	voice, _ := out["access_token"].(string)
	if !strings.HasPrefix(voice, auth.DevSessionPrefix) || out["taf"] != "taf_outlook" || out["agent"] != "agt_outlook" || out["expires_in"] != float64(660) {
		t.Fatalf("mint answer: %v", out)
	}
	parsed, _ := auth.ParseDevSessionToken(voice)
	stored, err := r.sessions.GetByHash(context.Background(), parsed.Hash, r.now)
	if err != nil {
		t.Fatal(err)
	}
	if stored.Purpose != auth.SessionPurposeVoice || stored.ParentID != "sess-phone" || stored.TafID != "taf_outlook" || stored.AgentID != "agt_outlook" ||
		stored.ApprovalMode != auth.ApprovalModeView || stored.ApprovalPublicKey != nil || stored.DeviceID != r.phone.ID ||
		stored.ExpiresAt.Sub(stored.CreatedAt) != auth.VoiceSessionTTL {
		t.Errorf("stored voice session: %+v", stored)
	}

	// No chaining: a voice session can't mint another.
	if rec, _ := r.mint(voice); rec.Code != http.StatusForbidden || !strings.Contains(rec.Body.String(), "voice_session_scope") {
		t.Errorf("a voice session minting a voice session: %d %s", rec.Code, rec.Body)
	}
	// One call at a time: another device of theirs can't open a second.
	if rec, _ := r.mint(r.laptop); rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), "voice_session_open") {
		t.Errorf("a second call from another device while one is open: %d %s", rec.Code, rec.Body)
	}
	// It signs out only itself, never everywhere.
	if rec := r.do(http.MethodPost, "/v1/auth/device/logout", voice, `{"all":true}`); rec.Code != http.StatusForbidden {
		t.Errorf("a voice session signing out everywhere: %d %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodPost, "/v1/auth/device/logout", voice, ""); rec.Code != http.StatusNoContent {
		t.Errorf("a voice session signing itself out: %d %s", rec.Code, rec.Body)
	}
	if _, err := r.sessions.GetByID(context.Background(), "sess-phone", r.now); err != nil {
		t.Errorf("the voice session's sign-out ended its parent: %v", err)
	}
	// Its call over, the next call may start, from either device.
	if rec, _ := r.mint(r.laptop); rec.Code != http.StatusCreated {
		t.Errorf("a call after the last one ended: %d %s", rec.Code, rec.Body)
	}
}

func TestVoiceSessionStartedAgainReplacesTheLast(t *testing.T) {
	t.Parallel()
	r := newVoiceMintRig(t)
	_, first := r.mint(r.token)
	old, _ := first["access_token"].(string)
	if rec, _ := r.mint(r.token); rec.Code != http.StatusCreated {
		t.Fatalf("a call started again from the same phone: %d %s", rec.Code, rec.Body)
	}
	if rec := r.do(http.MethodGet, "/v1/me", old, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("the replaced call's session still works: %d", rec.Code)
	}
}

func TestVoiceSessionNoLongerThanItsParent(t *testing.T) {
	t.Parallel()
	r := newVoiceMintRig(t)
	gen, _ := auth.NewDevSessionToken()
	if err := r.sessions.Insert(context.Background(), auth.DeveloperSession{ID: "sess-ending", Subject: "user-abc", Tenant: "tenant-1", TokenHash: gen.Hash,
		CreatedAt: r.now.Add(-time.Hour), ExpiresAt: r.now.Add(30 * time.Second), DeviceID: r.phone.ID}); err != nil {
		t.Fatal(err)
	}
	if rec, _ := r.mint(gen.Plaintext); rec.Code != http.StatusUnauthorized {
		t.Errorf("a call on a session with 30 s left: %d %s", rec.Code, rec.Body)
	}
	if err := r.sessions.Insert(context.Background(), auth.DeveloperSession{ID: "sess-5min", Subject: "user-abc", Tenant: "tenant-1", TokenHash: func() [32]byte {
		g, _ := auth.NewDevSessionToken()
		gen = g
		return g.Hash
	}(), CreatedAt: r.now.Add(-time.Hour), ExpiresAt: r.now.Add(5 * time.Minute), DeviceID: r.phone.ID}); err != nil {
		t.Fatal(err)
	}
	if rec, out := r.mint(gen.Plaintext); rec.Code != http.StatusCreated || out["expires_in"] != float64(300) {
		t.Errorf("a call on a session with 5 min left: %d %v", rec.Code, out)
	}
}

func TestVoiceSessionMintRefusals(t *testing.T) {
	t.Parallel()
	r := newVoiceMintRig(t)
	for _, body := range []string{`{}`, `{"taf":"taf_outlook"}`, `{"taf":"","agent":"agt_1"}`, `{"taf":"../x","agent":"agt_1"}`,
		`{"taf":"` + strings.Repeat("a", 129) + `","agent":"agt_1"}`, `{"taf":"taf_1","agent":"a/b"}`, `not json`} {
		if rec := r.do(http.MethodPost, "/v1/me/sessions/voice", r.token, body); rec.Code != http.StatusBadRequest {
			t.Errorf("%s: %d", body, rec.Code)
		}
	}
	// Removing the device ends a live voice session before its 11 minutes.
	_, out := r.mint(r.token)
	voice, _ := out["access_token"].(string)
	if rec := r.do(http.MethodGet, "/v1/me/devices", r.token, ""); rec.Code != http.StatusOK {
		t.Fatalf("the parent on its devices: %d", rec.Code)
	}
	if err := r.devices.Revoke(context.Background(), r.phone.ID, r.now); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(time.Minute)
	if rec := r.do(http.MethodPost, "/v1/auth/device/logout", voice, ""); rec.Code != http.StatusUnauthorized {
		t.Errorf("a voice session after its device's removal: %d", rec.Code)
	}
}
