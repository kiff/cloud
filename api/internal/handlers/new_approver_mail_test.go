package handlers_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
)

// The new-approver email says another device of the person's already
// approves. It goes for a device key KIFF hasn't seen, or a known one that
// approves for the first time, never for the same keys signing in again; a
// known device key with another approval key is told as a re-link.
type mailPhone struct{ der, key, approval string }

func newMailRig(t *testing.T) (*appRig, *fakeNotices) {
	t.Helper()
	notices := &fakeNotices{}
	return newAppRig(t, true, handlers.WithDeviceNotices(fakeEmails{"user_ana": "ana@example.com"}, notices)), notices
}

func mailPhoneOf(t *testing.T) mailPhone {
	t.Helper()
	der, k := newKey(t)
	_, a := newKey(t)
	return mailPhone{der: string(der), key: k, approval: a}
}

func (r *appRig) signIn(t *testing.T, p mailPhone, name string) {
	t.Helper()
	r.advance(time.Minute)
	if status, out := r.token(t, appBody(r.code(t), map[string]any{"public_key": p.key, "approval_public_key": p.approval, "platform": "android", "kind": "phone", "device_name": name})); status != http.StatusOK || out["approval_mode"] != auth.ApprovalModeKey {
		t.Fatalf("%s: %d %v", name, status, out)
	}
}

func mails(n *fakeNotices) []string {
	n.mu.Lock()
	defer n.mu.Unlock()
	out := make([]string, 0, len(n.sent))
	for _, s := range n.sent {
		out = append(out, s.Subject)
	}
	return out
}

func TestTheOnlyPhoneSigningInAgainSendsNoMail(t *testing.T) {
	r, notices := newMailRig(t)
	phone := mailPhoneOf(t)
	r.signIn(t, phone, "Pixel")
	r.signIn(t, phone, "Pixel")
	r.signIn(t, phone, "Pixel")
	if got := mails(notices); len(got) != 0 {
		t.Fatalf("the only phone, signing in again, was its own other device: %v", got)
	}
}

func TestANewKeyWhileAnotherApprovesSendsOneMailAndTheSameKeysNoneAfter(t *testing.T) {
	r, notices := newMailRig(t)
	r.signIn(t, mailPhoneOf(t), "Pixel")
	second := mailPhoneOf(t)
	r.signIn(t, second, "OPPO")
	if got := mails(notices); len(got) != 1 || !strings.Contains(got[0], "OPPO can approve on KIFF now") {
		t.Fatalf("a new key while another approves: %v", got)
	}
	r.signIn(t, second, "OPPO")
	r.signIn(t, second, "OPPO")
	if got := mails(notices); len(got) != 1 {
		t.Fatalf("the same keys signing in again sent more mail: %v", got)
	}
}

func TestANewKeyAfterTheOnlyPhoneWasRemovedStillSendsTheMail(t *testing.T) {
	// A browser session can remove the approving phone, with no mail, so the
	// next key to enrol must still be told: removed devices count for 30 days.
	r, notices := newMailRig(t)
	first := mailPhoneOf(t)
	r.signIn(t, first, "Pixel")
	d, err := r.devices.FindByKey(context.Background(), "t_ana", "user_ana", []byte(first.der))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.devices.Revoke(context.Background(), d.ID, r.now); err != nil {
		t.Fatal(err)
	}
	r.signIn(t, mailPhoneOf(t), "Someone's phone")
	if got := mails(notices); len(got) != 1 || !strings.Contains(got[0], "Someone's phone can approve on KIFF now") {
		t.Fatalf("a new key after the phone was removed: %v", got)
	}
}

func TestTheRemovedPhonesOwnKeysComingBackSendTheMail(t *testing.T) {
	// Someone holding the lost phone the owner removed, and the password,
	// signs in with that phone's own keys: a removed device, back, is told.
	r, notices := newMailRig(t)
	lost := mailPhoneOf(t)
	r.signIn(t, lost, "Pixel")
	d, err := r.devices.FindByKey(context.Background(), "t_ana", "user_ana", []byte(lost.der))
	if err != nil {
		t.Fatal(err)
	}
	if err := r.devices.Revoke(context.Background(), d.ID, r.now); err != nil {
		t.Fatal(err)
	}
	r.signIn(t, lost, "Pixel")
	if got := mails(notices); len(got) != 1 || !strings.Contains(got[0], "Pixel can approve on KIFF now") {
		t.Fatalf("the removed phone's own keys coming back: %v", got)
	}
	// It came back as a new device: a new id, live, and the removed one stays
	// removed, so its 30 days and its earlier sessions are never revived.
	back, err := r.devices.FindByKey(context.Background(), "t_ana", "user_ana", []byte(lost.der))
	if err != nil || back.ID == d.ID || back.IsRevoked() {
		t.Fatalf("the removed phone back: %+v %v, want a new device beside %s", back, err, d.ID)
	}
	if old, err := r.devices.Get(context.Background(), d.ID); err != nil || !old.IsRevoked() {
		t.Fatalf("the removed device after its keys came back: %+v %v", old, err)
	}
}

func TestAKnownDeviceWithAnotherApprovalKeyIsToldAsARelink(t *testing.T) {
	// Android drops the approval key when a fingerprint is added; sign-in
	// then brings the same device key with a new approval key. That's told,
	// as a signed re-link is, whether or not another device approves.
	r, notices := newMailRig(t)
	phone := mailPhoneOf(t)
	r.signIn(t, phone, "Pixel")
	_, phone.approval = newKey(t)
	r.signIn(t, phone, "Pixel")
	got := mails(notices)
	if len(got) != 1 || got[0] != "Pixel can approve again, with a new key" {
		t.Fatalf("a known device with another approval key: %v", got)
	}
	r.signIn(t, phone, "Pixel")
	if got := mails(notices); len(got) != 1 {
		t.Fatalf("the new approval key signing in again sent more mail: %v", got)
	}
}
