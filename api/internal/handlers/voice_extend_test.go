package handlers_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

// extend asks for more of the hold id with key, under the idempotency key op
// ("" sends none).
func (r *holdRig) extend(id, key, op string) (int, map[string]any) {
	req := httptest.NewRequest(http.MethodPost, "/v1/voice/holds/"+id+"/extend", strings.NewReader(""))
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	if op != "" {
		req.Header.Set("Idempotency-Key", op)
	}
	rec := httptest.NewRecorder()
	r.public.ServeHTTP(rec, req)
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if strings.Contains(rec.Body.String(), "kvh_") {
		r.t.Errorf("extend answered a hold key: %s", rec.Body)
	}
	return rec.Code, out
}

// stored is the hold id as kept: its seconds, included seconds and held
// credits, and how many extends it took.
func (r *holdRig) stored(id string) (maxSeconds, included, held, extends int64) {
	r.t.Helper()
	if err := r.pool.QueryRow(r.ctx, `SELECT max_seconds, included_seconds, held_credits,
		(SELECT count(*) FROM cloud_meta.voice_hold_extends WHERE hold_id = $1) FROM cloud_meta.voice_holds WHERE id = $1`, id).
		Scan(&maxSeconds, &included, &held, &extends); err != nil {
		r.t.Fatal(err)
	}
	return
}

// voiceSession is person i's call session as stored.
func (r *holdRig) voiceSession(i int) auth.DeveloperSession {
	r.t.Helper()
	all, err := r.sessions.ListActiveForSubject(r.ctx, fmt.Sprintf("user-%d", i), r.now.Add(-time.Hour))
	if err != nil {
		r.t.Fatal(err)
	}
	for _, s := range all {
		if s.Purpose == auth.SessionPurposeVoice {
			return s
		}
	}
	r.t.Fatalf("person %d has no voice session", i)
	return auth.DeveloperSession{}
}

// An open call's hold grows by its own key, five minutes at a time, from the
// account's credits once its included minutes are held: a retry under the
// same Idempotency-Key takes once, even two at once; each extend renews the
// call's voice session. No other key, no other account's hold, a call never
// opened or one settled is extended, and the settle charges what the call
// used of all of it.
func TestAnOpenCallsHoldExtendsFromTheCredits(t *testing.T) {
	r := newHoldRig(t, map[string]any{tenant.MetadataKeyPlan: "solo"}, 1)
	made := r.now
	code, out := r.mint(0, 600)
	if code != http.StatusCreated {
		t.Fatalf("mint: %d %v", code, out)
	}
	id, key, _ := holdOf(t, out)

	if code, out := r.extend(id, key, "e0"); code != http.StatusConflict || out["error"] != "voice_hold_not_open" {
		t.Errorf("an extend before the call opened: %d %v", code, out)
	}
	if code, out := r.send(r.public, "/v1/voice/holds/"+id+"/open", key, ``); code != http.StatusOK {
		t.Fatalf("open: %d %v", code, out)
	}
	voice, _ := out["access_token"].(string)
	for _, c := range []struct{ name, token string }{{"no key", ""}, {"the person's session", r.people[0]}, {"the call's voice session", voice}} {
		if code, out := r.extend(id, c.token, "e0"); code != http.StatusUnauthorized || out["error"] != "voice_hold_key_required" {
			t.Errorf("an extend with %s: %d %v", c.name, code, out)
		}
	}
	if code, out := r.extend(id, key, ""); code != http.StatusBadRequest || out["error"] != "idempotency_key_required" {
		t.Errorf("an extend with no Idempotency-Key: %d %v", code, out)
	}
	if code, out := r.extend(id, key, strings.Repeat("x", 129)); code != http.StatusBadRequest {
		t.Errorf("an extend with a 129-character Idempotency-Key: %d %v", code, out)
	}
	other, _, _ := meter.NewVoiceKey()
	if code, out := r.extend(id, other, "e0"); code != http.StatusNotFound || out["error"] != "voice_hold_not_found" {
		t.Errorf("an extend with another key: %d %v", code, out)
	}
	// Another account's call: its own key on this hold, and this key on its.
	them := newHoldRig(t, map[string]any{tenant.MetadataKeyPlan: "solo"}, 1)
	code, out = them.mint(0, 600)
	if code != http.StatusCreated {
		t.Fatalf("their mint: %d %v", code, out)
	}
	theirID, theirKey, _ := holdOf(t, out)
	if code, out := r.extend(id, theirKey, "e0"); code != http.StatusNotFound {
		t.Errorf("another account's key on this hold: %d %v", code, out)
	}
	if code, out := r.extend(theirID, key, "e0"); code != http.StatusNotFound {
		t.Errorf("this key on another account's hold: %d %v", code, out)
	}
	if m, inc, held, n := r.stored(id); m != 600 || inc != 600 || held != 0 || n != 0 {
		t.Fatalf("refused extends changed the hold: %d %d %d %d", m, inc, held, n)
	}

	// At 8 minutes, five more, from the credits: 100 at 20 a minute.
	r.now = made.Add(8 * time.Minute)
	code, out = r.extend(id, key, "e1")
	if code != http.StatusOK || out["max_seconds"] != float64(900) || out["held_credits"] != float64(100) || out["included_seconds"] != float64(600) {
		t.Fatalf("the first extend: %d %v", code, out)
	}
	if s := r.voiceSession(0); s.RenewedAt == nil || !s.RenewedAt.Equal(r.now) || !s.ExpiresAt.Equal(r.now.Add(auth.VoiceSessionTTL)) {
		t.Errorf("the extend didn't renew the call's session: %+v", s)
	}
	if code, out := r.extend(id, key, "e1"); code != http.StatusOK || out["max_seconds"] != float64(900) || out["held_credits"] != float64(100) {
		t.Errorf("the retried extend: %d %v", code, out)
	}
	if m, _, held, n := r.stored(id); m != 900 || held != 100 || n != 1 {
		t.Fatalf("a retry took again: max %d, held %d, %d extends", m, held, n)
	}
	// Two at once under one key: one extend.
	var wg sync.WaitGroup
	codes := make([]int, 2)
	for i := range 2 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			codes[i], _ = r.extend(id, key, "e2")
		}()
	}
	wg.Wait()
	if codes[0] != http.StatusOK || codes[1] != http.StatusOK {
		t.Errorf("two extends at once: %v", codes)
	}
	if m, _, held, n := r.stored(id); m != 1200 || held != 200 || n != 2 {
		t.Fatalf("two extends at once under one key: max %d, held %d, %d extends", m, held, n)
	}

	// The call ends at 13 minutes: 600 s included, 180 s paid, 60 credits.
	r.now = made.Add(13 * time.Minute)
	if code, out := r.send(r.public, "/v1/voice/holds/"+id+"/settle", key, `{"seconds":780}`); code != http.StatusOK || out["credits"] != float64(60) || out["seconds"] != float64(780) {
		t.Fatalf("settle: %d %v", code, out)
	}
	var charged int64
	if err := r.pool.QueryRow(r.ctx, `SELECT credits FROM cloud_meta.billable_runs WHERE tenant_id = $1 AND run_id = $2`, r.tenantID, meter.VoiceRunID(id)).Scan(&charged); err != nil || charged != 60 {
		t.Fatalf("the call's run: %v %d", err, charged)
	}
	before := r.voiceSession(0)
	r.now = made.Add(14 * time.Minute)
	if code, out := r.extend(id, key, "e3"); code != http.StatusConflict || out["error"] != "voice_hold_settled" {
		t.Errorf("an extend after the settle: %d %v", code, out)
	}
	if m, _, held, n := r.stored(id); m != 1200 || held != 200 || n != 2 {
		t.Errorf("an extend after the settle changed the hold: %d %d %d", m, held, n)
	}
	if after := r.voiceSession(0); !after.ExpiresAt.Equal(before.ExpiresAt) {
		t.Errorf("an extend after the settle renewed the session: %v → %v", before.ExpiresAt, after.ExpiresAt)
	}
}

// An extend takes what the credits pay for, up to five minutes, and one
// they can't pay a minute of is refused as voice_hold_credits, changing
// nothing: the call ends where its hold does.
func TestAnExtendTheCreditsCantPayForIsRefused(t *testing.T) {
	r := newHoldRig(t, map[string]any{tenant.MetadataKeyPlan: "solo"}, 1)
	r.includedUsed(600)
	r.used(meter.SoloIncludedCredits - 70)
	code, out := r.mint(0, 60)
	if code != http.StatusCreated {
		t.Fatalf("mint: %d %v", code, out)
	}
	id, key, hold := holdOf(t, out)
	if hold["max_seconds"] != float64(60) || hold["held_credits"] != float64(20) {
		t.Fatalf("the first hold: %v", hold)
	}
	if code, out := r.send(r.public, "/v1/voice/holds/"+id+"/open", key, ``); code != http.StatusOK {
		t.Fatalf("open: %d %v", code, out)
	}
	if code, out := r.extend(id, key, "a"); code != http.StatusOK || out["max_seconds"] != float64(210) || out["held_credits"] != float64(70) {
		t.Fatalf("50 credits more: %d %v", code, out)
	}
	if code, out := r.extend(id, key, "b"); code != http.StatusPaymentRequired || out["error"] != "voice_hold_credits" {
		t.Fatalf("no credits left: %d %v", code, out)
	}
	if m, _, held, n := r.stored(id); m != 210 || held != 70 || n != 1 {
		t.Fatalf("a refused extend changed the hold: %d %d %d", m, held, n)
	}
}

// The call's session is renewed only while it lives: an extend after it
// ended (its 11 minutes passed with no extend, or it was signed out) is
// refused as voice_session_ended and renews nothing, so the call ends.
func TestAnExtendAfterTheCallsSessionEndedRenewsNothing(t *testing.T) {
	r := newHoldRig(t, map[string]any{tenant.MetadataKeyPlan: "solo"}, 1)
	made := r.now
	code, out := r.mint(0, 600)
	if code != http.StatusCreated {
		t.Fatalf("mint: %d %v", code, out)
	}
	id, key, _ := holdOf(t, out)
	if code, out := r.send(r.public, "/v1/voice/holds/"+id+"/open", key, ``); code != http.StatusOK {
		t.Fatalf("open: %d %v", code, out)
	}
	s := r.voiceSession(0)
	r.now = made.Add(auth.VoiceSessionTTL)
	if code, out := r.extend(id, key, "late"); code != http.StatusConflict || out["error"] != "voice_session_ended" {
		t.Errorf("an extend after the session's end: %d %v", code, out)
	}
	got, _ := r.sessions.GetByID(r.ctx, s.ID, made)
	if got.RenewedAt != nil || !got.ExpiresAt.Equal(s.ExpiresAt) {
		t.Errorf("a late extend renewed the session: %+v", got)
	}

	r2 := newHoldRig(t, map[string]any{tenant.MetadataKeyPlan: "solo"}, 1)
	code, out = r2.mint(0, 600)
	if code != http.StatusCreated {
		t.Fatalf("mint: %d %v", code, out)
	}
	id2, key2, _ := holdOf(t, out)
	if code, out := r2.send(r2.public, "/v1/voice/holds/"+id2+"/open", key2, ``); code != http.StatusOK {
		t.Fatalf("open: %d %v", code, out)
	}
	if err := r2.sessions.Revoke(r2.ctx, r2.voiceSession(0).ID, r2.now); err != nil {
		t.Fatal(err)
	}
	if code, out := r2.extend(id2, key2, "x"); code != http.StatusConflict || out["error"] != "voice_session_ended" {
		t.Errorf("an extend after the call's sign-out: %d %v", code, out)
	}
}
