package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

const switchPath = "/v1/tafs/tf_1/versions/2/switch"

// brokenRequests is a record of signed requests whose reads or writes of one kind fail.
type brokenRequests struct {
	*auth.MemorySignedRequests
	seen error
	// uses is how many writes go through before each fails; below 0, all do.
	uses int
}

func (b *brokenRequests) Seen(ctx context.Context, id []byte, now time.Time) (bool, error) {
	if b.seen != nil {
		return false, b.seen
	}
	return b.MemorySignedRequests.Seen(ctx, id, now)
}

func (b *brokenRequests) Use(ctx context.Context, id []byte, now, until time.Time) (bool, error) {
	if b.uses == 0 {
		return false, errors.New("the store is down")
	}
	b.uses--
	return b.MemorySignedRequests.Use(ctx, id, now, until)
}

// saysAsk is a closer whose every ask is answered with one status.
type saysAsk struct {
	auth.AskCloser
	status string
}

func (saysAsk) Cancelled(context.Context, string, string, string, time.Time) (bool, error) {
	return false, nil
}

func (s saysAsk) AnswerAsk(context.Context, string, string, string, string, string, string, string, []byte, time.Time) (string, error) {
	return s.status, nil
}

// secondRig is a phone, a draft that waits, and the two services one fingerprint is sent to: tafs cloud, which asks KIFF
// about the switch it's sent (/v1/me/device-signature), and KIFF, which takes the Cards' confirm.
type secondRig struct {
	*draftRig
	made        *brokenRequests
	kiff, asked http.Handler
	key         *ecdsa.PrivateKey
	phone       auth.Identity
	path, body  string
	id          string
}

func newSecondRig(t *testing.T, closer auth.AskCloser) *secondRig {
	t.Helper()
	made := &brokenRequests{MemorySignedRequests: auth.NewMemorySignedRequests(), uses: -1}
	r := &secondRig{draftRig: newDraftRig(t, WithMandatesSignedRequests(made)), made: made}
	clock := func() time.Time { return r.now }
	r.kiff = auth.DefaultRoutePolicy().WithSignedRequests(made).WithClock(clock).Wrap(r.mux)
	sigs := NewDeviceSignatureHandler(made).WithAsks(closer)
	SetClock(sigs, clock)
	mux := http.NewServeMux()
	sigs.Register(mux)
	r.asked = mux
	_, deviceDER := phoneKey(t)
	key, approvalDER := phoneKey(t)
	r.key = key
	r.phone = auth.Identity{Subject: "alice", Tenant: "t1", Method: auth.MethodSession, MemberRole: membership.RoleAdmin,
		Roles: membership.IdentityRoles(membership.RoleAdmin), DeviceKey: deviceDER, DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: approvalDER}
	code, d := r.submit(agentKey(auth.SetupAgentID, ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}})
	if code != http.StatusCreated || d["status"] != "draft" {
		t.Fatalf("%d %v", code, d)
	}
	r.id = d["id"].(string)
	r.path, r.body = "/v1/me/agent-drafts/"+r.id+"/confirm", `{"version":"`+d["version"].(string)+`","after_with":true}`
	return r
}

func (r *secondRig) message(path, body string) string {
	sum := sha256.Sum256(auth.RequestMessage("t1", http.MethodPost, path, []byte(body), r.now.Format(time.RFC3339)))
	return hex.EncodeToString(sum[:])
}

// together signs two requests once, and gives the header of the first and of the second.
func (r *secondRig) together(first, second string) (string, string) {
	at := r.now.Format(time.RFC3339)
	h := "t=" + at + ",v3=" + signature(r.t, r.key, auth.RequestsMessage("t1", at, first, second)) + ",with=sha256:"
	return h + second, h + first
}

func (r *secondRig) alone(path, body string) string {
	at := r.now.Format(time.RFC3339)
	return "t=" + at + ",v1=" + signature(r.t, r.key, auth.RequestMessage("t1", http.MethodPost, path, []byte(body), at))
}

func answered(h http.Handler, id auth.Identity, path, body, header string) (int, map[string]any) {
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	if header != "" {
		req.Header.Set(auth.DeviceSignatureHeader, header)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req.WithContext(auth.WithIdentity(req.Context(), id)))
	var out map[string]any
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// switched is tafs cloud asking KIFF whether id signed the switch it was sent.
func (r *secondRig) switched(id auth.Identity, header, ask string) (int, map[string]any) {
	sum := sha256.Sum256([]byte(`{}`))
	b, _ := json.Marshal(map[string]string{"method": http.MethodPost, "uri": switchPath, "body_sha256": hex.EncodeToString(sum[:]), "signature": header, "ask": ask})
	return answered(r.asked, id, "/v1/me/device-signature", string(b), "")
}

func (r *secondRig) confirmed(body, header string) (int, any) {
	code, out := answered(r.kiff, r.phone, r.path, body, header)
	return code, out["error"]
}

// waits fails the test unless nothing of the draft was put in force.
func (r *secondRig) waits(name string) {
	r.t.Helper()
	d, err := r.drafts.Get(r.t.Context(), "t1", r.id)
	if err != nil || d.Status != agentdrafts.Draft || r.cardActive("rae-refund") {
		r.t.Fatalf("%s: the Cards are in force: %+v %v", name, d.Status, err)
	}
}

// Invariant: a version's Cards are never in force without the version one fingerprint put at work with them
// Category: authority
// Attack: the confirm sent first, alone, after a switch that was refused, or after one signed alone, with another request, or by another session
// Refused: KIFF issues nothing until it has checked the very request the confirm was signed with
func TestAPairedConfirmComesSecond(t *testing.T) {
	t.Parallel()
	first := func(r *secondRig) (string, string) {
		return r.together(r.message(switchPath, `{}`), r.message(r.path, r.body))
	}
	for name, c := range map[string]struct {
		before func(r *secondRig) string // gives the confirm's header
		closer auth.AskCloser
		code   int
		reason string
	}{
		"sent first":   {before: func(r *secondRig) string { _, confirm := first(r); return confirm }, code: http.StatusConflict, reason: "other_request_first"},
		"signed alone": {before: func(r *secondRig) string { return r.alone(r.path, r.body) }, code: http.StatusForbidden, reason: "signed_together_required"},
		"the switch wasn't what the computer asked for": {closer: saysAsk{status: asks.ClosedOther}, before: func(r *secondRig) string {
			sw, confirm := first(r)
			if code, out := r.switched(r.phone, sw, "ask_1"); code != http.StatusConflict || out["error"] != "ask_other_request" {
				r.t.Errorf("the switch: %d %v", code, out)
			}
			return confirm
		}, code: http.StatusConflict, reason: "other_request_first"},
		"the switch was signed alone": {before: func(r *secondRig) string {
			if code, out := r.switched(r.phone, r.alone(switchPath, `{}`), ""); code != http.StatusOK {
				r.t.Errorf("the switch: %d %v", code, out)
			}
			_, confirm := first(r)
			return confirm
		}, code: http.StatusConflict, reason: "other_request_first"},
		"the switch was signed with another request": {before: func(r *secondRig) string {
			sw, _ := r.together(r.message(switchPath, `{}`), r.message("/v1/me/agent-drafts/other/confirm", r.body))
			if code, out := r.switched(r.phone, sw, ""); code != http.StatusOK {
				r.t.Errorf("the switch: %d %v", code, out)
			}
			_, confirm := first(r)
			return confirm
		}, code: http.StatusConflict, reason: "other_request_first"},
		"the switch was another session's": {before: func(r *secondRig) string {
			sw, confirm := first(r)
			elsewhere := r.phone
			elsewhere.DeviceSessionID = "sess-elsewhere"
			if code, out := r.switched(elsewhere, sw, ""); code != http.StatusOK {
				r.t.Errorf("the switch: %d %v", code, out)
			}
			return confirm
		}, code: http.StatusConflict, reason: "other_request_first"},
		"KIFF can't read what was taken": {before: func(r *secondRig) string {
			sw, confirm := first(r)
			if code, out := r.switched(r.phone, sw, ""); code != http.StatusOK {
				r.t.Errorf("the switch: %d %v", code, out)
			}
			r.made.seen = errors.New("the store is down")
			return confirm
		}, code: http.StatusServiceUnavailable, reason: "signature_check_unavailable"},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newSecondRig(t, c.closer)
			if code, reason := r.confirmed(r.body, c.before(r)); code != c.code || reason != c.reason {
				t.Errorf("%d %v, want %d %s", code, reason, c.code, c.reason)
			}
			r.waits(name)
		})
	}

	r := newSecondRig(t, nil)
	sw, confirm := first(r)
	if code, out := r.switched(r.phone, sw, ""); code != http.StatusOK || out["key"] != auth.KeyCritical {
		t.Fatalf("the switch: %d %v", code, out)
	}
	r.waits("after the switch alone")
	if code, reason := r.confirmed(r.body, confirm); code != http.StatusOK || !r.cardActive("rae-refund") {
		t.Fatalf("the confirm, after its switch: %d %v", code, reason)
	}
	if code, reason := r.confirmed(r.body, confirm); code != http.StatusConflict || reason != "signature_replayed" {
		t.Fatalf("the same confirm again: %d %v", code, reason)
	}
}

// What the phone signed can't be taken out on the way: without after_with it's another request than the one signed.
func TestAfterWithIsPartOfWhatIsSigned(t *testing.T) {
	t.Parallel()
	r := newSecondRig(t, nil)
	_, confirm := r.together(r.message(switchPath, `{}`), r.message(r.path, r.body))
	bare := strings.Replace(r.body, `,"after_with":true`, "", 1)
	if code, _ := r.confirmed(bare, confirm); code != http.StatusForbidden {
		t.Fatalf("the confirm with after_with taken out: %d", code)
	}
	r.waits("after_with taken out")
}

// Coach's start sends its Cards' confirm before the request it was signed with: a confirm that doesn't say it comes
// second stands by itself, as ever.
func TestAPairedConfirmThatDoesntSaySoStandsByItself(t *testing.T) {
	t.Parallel()
	r := newSecondRig(t, nil)
	r.body = strings.Replace(r.body, `,"after_with":true`, "", 1)
	_, confirm := r.together(r.message(switchPath, `{}`), r.message(r.path, r.body))
	if code, reason := r.confirmed(r.body, confirm); code != http.StatusOK || !r.cardActive("rae-refund") {
		t.Fatalf("%d %v", code, reason)
	}
}

// A trial, and the answer to a held call, are signed on their own: neither can say it comes second.
func TestOnlyAPlainConfirmComesSecond(t *testing.T) {
	t.Parallel()
	for name, more := range map[string]string{"a trial": `,"as":"trial"`, "a held call's answer": `,"hold":{"id":"hld_1","accounting_version":1}`} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			r := newSecondRig(t, nil)
			r.body = strings.Replace(r.body, `,"after_with":true`, `,"after_with":true`+more, 1)
			sw, confirm := r.together(r.message(switchPath, `{}`), r.message(r.path, r.body))
			if code, out := r.switched(r.phone, sw, ""); code != http.StatusOK {
				t.Fatalf("the switch: %d %v", code, out)
			}
			if code, reason := r.confirmed(r.body, confirm); code != http.StatusBadRequest || !strings.Contains(reason.(string), "after_with") {
				t.Errorf("%d %v", code, reason)
			}
			r.waits(name)
		})
	}
}

// A switch KIFF couldn't record as taken isn't answered as signed: its Cards could never follow it.
func TestASwitchThatCantBeRecordedIsntAccepted(t *testing.T) {
	t.Parallel()
	r := newSecondRig(t, nil)
	sw, _ := r.together(r.message(switchPath, `{}`), r.message(r.path, r.body))
	r.made.uses = 2 // its own use and the device grant's
	if code, out := r.switched(r.phone, sw, ""); code != http.StatusServiceUnavailable || out["grant"] != nil {
		t.Fatalf("%d %v", code, out)
	}
}
