package handlers_test

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/notify"
	"github.com/kiff/cloud/api/internal/words"
)

// kdRig is kiff.dev's "Add a passkey" over memory stores: an account
// with an owner (ana), another admin (ben) and a member (cat), each signed in
// on kiff.dev a minute ago.
type kdRig struct {
	t        *testing.T
	now      time.Time
	passkeys auth.PasskeyStore
	mem      *auth.MemoryPasskeyStore
	flows    *auth.MemoryBrowserFlows
	devices  *auth.MemoryDeviceStore
	members  *browserMembers
	notices  *fakeNotices
	mux      *http.ServeMux
	public   *http.ServeMux
	age      time.Duration
}

const browserTenant = "ten_browser"

var browserRP = auth.RelyingParty{ID: "kiff.dev", Origins: []string{"https://app.kiff.dev"}}

type browserMembers struct {
	mu      sync.Mutex
	list    []membership.Member
	audited []string
	// failAdded makes RecordPasskeyAdded fail, as a store that can't write.
	failAdded bool
}

func (m *browserMembers) List(_ context.Context, tenantID string) ([]membership.Member, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	return append([]membership.Member(nil), m.list...), nil
}

func (m *browserMembers) RecordPasskeyAdded(_ context.Context, _ string, a membership.Actor, keyID, by string, hold *time.Time) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.failAdded {
		return errors.New("the audit store is gone")
	}
	v := "added " + a.Subject + " " + keyID + " by=" + by
	if hold != nil {
		v += " hold"
	}
	m.audited = append(m.audited, v)
	return nil
}

func (m *browserMembers) RecordPasskeyCancelled(_ context.Context, _ string, a membership.Actor, owner, keyID, how string) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.audited = append(m.audited, "cancelled "+owner+" "+keyID+" how="+how)
	return nil
}

// refusingNotices is fakeNotices that fails each email to `to` whose subject says `about`.
type refusingNotices struct {
	*fakeNotices
	to, about string
}

func (n refusingNotices) AccountNotice(ctx context.Context, to string, a notify.AccountNotice) error {
	if to == n.to && strings.Contains(a.Subject, n.about) {
		return errors.New("mail refused")
	}
	return n.fakeNotices.AccountNotice(ctx, to, a)
}

// kdNotices, when set, is the rig's notifier in place of its fakeNotices.
var kdNotices func(*fakeNotices) notify.MembershipNotifier

func newKDRig(t *testing.T, store ...auth.PasskeyStore) *kdRig {
	t.Helper()
	r := &kdRig{t: t, now: time.Date(2026, 12, 18, 12, 0, 0, 0, time.UTC), mem: auth.NewMemoryPasskeyStore(),
		flows: auth.NewMemoryBrowserFlows(), devices: auth.NewMemoryDeviceStore(), notices: &fakeNotices{}, age: time.Minute,
		members: &browserMembers{list: []membership.Member{
			{TenantID: browserTenant, Subject: "ana", Role: membership.RoleAdmin, Status: membership.StatusActive},
			{TenantID: browserTenant, Subject: "ben", Role: membership.RoleAdmin, Status: membership.StatusActive},
			{TenantID: browserTenant, Subject: "cat", Role: membership.RoleViewer, Status: membership.StatusActive},
		}}}
	notifier := func(f *fakeNotices) notify.MembershipNotifier { return f }
	if kdNotices != nil {
		notifier = kdNotices
	}
	r.passkeys = r.mem
	if len(store) > 0 {
		r.passkeys = store[0]
	}
	h := handlers.NewBrowserPasskeysHandler(handlers.BrowserPasskeysDeps{
		Passkeys: r.passkeys, Flows: r.flows, Devices: r.devices, Members: r.members,
		StepUp: &auth.StepUp{Window: auth.StepUpWindow, Now: func() time.Time { return r.now }},
		Emails: fakeEmails{"ana": "ana@example.com", "ben": "ben@example.com", "cat": "cat@example.com"}, Notices: notifier(r.notices),
		Signed: auth.NewMemorySignedRequests(), AppBaseURL: "https://app.kiff.dev", RP: browserRP, Clock: func() time.Time { return r.now }})
	r.mux, r.public = http.NewServeMux(), http.NewServeMux()
	h.RegisterAuthenticated(r.mux)
	h.RegisterPublic(r.public)
	return r
}

// as is a request by subject, signed in on kiff.dev r.age ago.
func (r *kdRig) as(subject, method, path, body string, header map[string]string) (int, map[string]any) {
	r.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range header {
		req.Header.Set(k, v)
	}
	roles := []string{"member"}
	for _, m := range r.members.list {
		if m.Subject == subject && m.Role == membership.RoleAdmin {
			roles = []string{"admin"}
		}
	}
	age := r.age
	id := auth.Identity{Subject: subject, Tenant: browserTenant, Method: auth.MethodSession, Roles: roles, FactorAge: &age}
	req = req.WithContext(auth.WithIdentity(req.Context(), id))
	w := httptest.NewRecorder()
	r.mux.ServeHTTP(w, req)
	var out map[string]any
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func (r *kdRig) cancel(token string) int {
	req := httptest.NewRequest(http.MethodPost, "/v1/passkeys/cancel", strings.NewReader(`{"token":"`+token+`"}`))
	w := httptest.NewRecorder()
	r.public.ServeHTTP(w, req)
	return w.Code
}

// sentCode is the code in the last code email to to.
func (r *kdRig) sentCode(to string) string {
	r.t.Helper()
	r.notices.mu.Lock()
	defer r.notices.mu.Unlock()
	for i := len(r.notices.sent) - 1; i >= 0; i-- {
		if r.notices.to[i] == to {
			if m := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(r.notices.sent[i].Body); m != nil {
				return m[1]
			}
		}
	}
	return ""
}

func (r *kdRig) mails() int {
	r.notices.mu.Lock()
	defer r.notices.mu.Unlock()
	return len(r.notices.sent)
}

// creation is a browser's registration answer for subject's flow, made by
// hello, on origin, with flags and the key algorithm alg (COSE: -7 ES256).
func browserCreation(hello windowsHello, subject, issuedAt, origin, rpID string, flags byte, alg int) (string, string) {
	digest := sha256.Sum256(auth.RegistrationMessage(browserTenant, subject, issuedAt))
	cd, _ := json.Marshal(map[string]any{"type": "webauthn.create", "challenge": base64.RawURLEncoding.EncodeToString(digest[:]), "origin": origin})
	x, y := make([]byte, 32), make([]byte, 32)
	hello.key.PublicKey.X.FillBytes(x)
	hello.key.PublicKey.Y.FillBytes(y)
	algBytes := []byte{0x26} // -7
	if alg == -257 {
		algBytes = []byte{0x39, 0x01, 0x00}
	}
	cose := append([]byte{0xa5, 0x01, 0x02, 0x03}, algBytes...)
	cose = append(append(append(cose, 0x20, 0x01, 0x21, 0x58, 0x20), x...), 0x22, 0x58, 0x20)
	cose = append(cose, y...)
	rp := sha256.Sum256([]byte(rpID))
	authData := append(rp[:], flags, 0, 0, 0, 0)
	authData = append(authData, make([]byte, 16)...)
	authData = binary.BigEndian.AppendUint16(authData, uint16(len(hello.credential)))
	authData = append(append(authData, hello.credential...), cose...)
	obj := []byte{0xa3, 0x63, 'f', 'm', 't', 0x64, 'n', 'o', 'n', 'e', 0x67, 'a', 't', 't', 'S', 't', 'm', 't', 0xa0, 0x68, 'a', 'u', 't', 'h', 'D', 'a', 't', 'a', 0x59}
	obj = binary.BigEndian.AppendUint16(obj, uint16(len(authData)))
	obj = append(obj, authData...)
	return base64.RawURLEncoding.EncodeToString(cd), base64.RawURLEncoding.EncodeToString(obj)
}

const createdFlags = 0x01 | 0x04 | 0x40 // UP, UV, AT

// start begins subject's add and answers its status and body.
func (r *kdRig) start(subject string) (int, map[string]any) {
	r.t.Helper()
	return r.as(subject, http.MethodPost, "/v1/me/passkeys/browser/start", "{}", nil)
}

// addBody is the add's body for a flow, with hello's creation.
func addBody(hello windowsHello, subject string, flow map[string]any, code, origin, rpID string, flags byte, alg int) string {
	cd, att := browserCreation(hello, subject, flow["issued_at"].(string), origin, rpID, flags, alg)
	b, _ := json.Marshal(map[string]string{"flow_id": flow["flow_id"].(string), "code": code, "name": "My Mac", "client_data_json": cd, "attestation_object": att})
	return string(b)
}

// addByEmail runs subject's whole email path and answers the add's status and body.
func (r *kdRig) addByEmail(subject string, hello windowsHello) (int, map[string]any) {
	r.t.Helper()
	status, flow := r.start(subject)
	if status != http.StatusOK || flow["path"] != auth.BrowserFlowEmail {
		r.t.Fatalf("start: %d %v, want 200 on the email path", status, flow)
	}
	return r.as(subject, http.MethodPost, "/v1/me/passkeys/browser", addBody(hello, subject, flow, r.sentCode(subject+"@example.com"), "https://app.kiff.dev", "kiff.dev", createdFlags, -7), nil)
}

// browserHello is a browser's authenticator for kiff.dev on app.kiff.dev.
func browserHello(t *testing.T) windowsHello {
	h := newWindowsHello(t)
	h.origin = "https://app.kiff.dev"
	return h
}

// Invariant: a person on kiff.dev with no way to sign, on an account where nobody can, adds a passkey with a recent
// sign-in and a code sent to the account's own email. That passkey approves nothing for 24 hours (/ops, a computer's
// passkey approval and a mandate alike refuse it), every owner and admin is emailed at the add with a cancel link, and
// after the hold it approves as any other.
// Category: account auth
// Attack: someone holding the mailbox (or a session made by its code) adds a passkey and approves money with it at once,
// before anyone who runs the account can see or stop it.
func TestABrowserPasskeyByEmailIsHeldForADayAndEveryAdminIsTold(t *testing.T) {
	r := newKDRig(t)
	hello := browserHello(t)
	status, out := r.addByEmail("ana", hello)
	if status != http.StatusCreated {
		t.Fatalf("add: %d %v", status, out)
	}
	pk := out["passkey"].(map[string]any)
	if pk["added_by"] != "email" || pk["approves_from"] != r.now.Add(24*time.Hour).Format(time.RFC3339) {
		t.Fatalf("served %v: want added_by email, approves_from a day on", pk)
	}
	// Told: ana (the code, then the add) and ben; never cat, a member.
	r.notices.mu.Lock()
	var told []string
	var cancelURL string
	for i, n := range r.notices.sent {
		if strings.Contains(n.Subject, "was added") {
			told = append(told, r.notices.to[i])
			cancelURL = n.URL
			if !strings.Contains(n.Body, "approves nothing until") || strings.Contains(n.Body, r.sentCodeLocked()) && r.sentCodeLocked() != "" {
				t.Errorf("added email %q: want the hold's line and no code", n.Body)
			}
		}
	}
	r.notices.mu.Unlock()
	if strings.Join(told, ",") != "ana@example.com,ben@example.com" {
		t.Fatalf("told %v: want the person and the other admin", told)
	}
	if !strings.HasPrefix(cancelURL, "https://app.kiff.dev/passkeys/cancel#") {
		t.Fatalf("cancel link %q: want the token in the fragment", cancelURL)
	}

	// Held: every verifier refuses it.
	body := `{"rate_bps":100}`
	sum := sha256.Sum256([]byte(body))
	ana := auth.Identity{Subject: "ana", Tenant: browserTenant, Method: auth.MethodSession}
	header := hello.header(t, browserTenant, http.MethodPost, "/v1/ops/accounts/x/rate", body, r.now.Add(time.Hour), "")
	if _, _, err := auth.VerifyOpsPasskey(context.Background(), r.passkeys, browserRP, ana, http.MethodPost, "/v1/ops/accounts/x/rate", hex.EncodeToString(sum[:]), header, r.now.Add(time.Hour)); err == nil {
		t.Fatal("/ops took a held passkey's approval")
	}
	computer := ana
	computer.DeviceID = "dev_linux"
	message := []byte("kiff.request.v1\nanything")
	if _, err := auth.VerifyOwnPasskey(context.Background(), r.passkeys, browserRP, computer, hello.assert(t, message), message, r.now); err == nil {
		t.Fatal("a computer's passkey approval (and so a mandate's) took a held passkey")
	}
	// After the hold, it approves.
	later := r.now.Add(24*time.Hour + time.Minute)
	header = hello.header(t, browserTenant, http.MethodPost, "/v1/ops/accounts/x/rate", body, later, "")
	if _, _, err := auth.VerifyOpsPasskey(context.Background(), r.passkeys, browserRP, ana, http.MethodPost, "/v1/ops/accounts/x/rate", hex.EncodeToString(sum[:]), header, later); err != nil {
		t.Fatalf("/ops after the hold: %v", err)
	}
	// The computer's verifier reads the same clock: refused at the hold's last
	// second, approved once it has passed.
	if _, err := auth.VerifyOwnPasskey(context.Background(), r.passkeys, browserRP, computer, hello.assert(t, message), message, r.now.Add(auth.PasskeyEmailHold-time.Second)); err == nil {
		t.Fatal("a computer's passkey approval took a held passkey a second before its hold ends")
	}
	if _, err := auth.VerifyOwnPasskey(context.Background(), r.passkeys, browserRP, computer, hello.assert(t, message), message, later); err != nil {
		t.Fatalf("a computer's passkey approval after the hold: %v", err)
	}
	if got := strings.Join(r.members.audited, ";"); !strings.Contains(got, "added ana pk_") || !strings.Contains(got, "by=email hold") {
		t.Fatalf("audit %q: want the add, by email, with its hold", got)
	}
}

// sentCodeLocked is sentCode's search without the lock (the caller holds it).
func (r *kdRig) sentCodeLocked() string {
	for i := len(r.notices.sent) - 1; i >= 0; i-- {
		if m := regexp.MustCompile(`\b(\d{6})\b`).FindStringSubmatch(r.notices.sent[i].Body); m != nil && strings.Contains(r.notices.sent[i].Subject, "code") {
			return m[1]
		}
	}
	return ""
}

// Invariant: an add is refused, and no code is sent, unless every condition holds: a person on kiff.dev, an owner or
// admin, signed in within 10 minutes, under the day limits, and, for a code, nobody on the account able to sign.
// Category: account auth
// Attack: a code sent where a key could approve instead, to a member, to a stale session, or over and over.
func TestABrowserPasskeyAddIsRefusedOutsideItsConditions(t *testing.T) {
	t.Run("a session signed in more than 10 minutes ago", func(t *testing.T) {
		r := newKDRig(t)
		r.age = 11 * time.Minute
		if status, out := r.start("ana"); status != http.StatusForbidden || out["error"] != "reauth_required" || r.mails() != 0 {
			t.Fatalf("%d %v, %d mails: want 403 reauth_required and no code", status, out, r.mails())
		}
	})
	t.Run("a member, not an admin", func(t *testing.T) {
		r := newKDRig(t)
		if status, out := r.start("cat"); status != http.StatusForbidden || out["error"] != "admins_only" || r.mails() != 0 {
			t.Fatalf("%d %v: want 403 admins_only and no code", status, out)
		}
	})
	t.Run("the person has an account passkey: it approves, and no code is sent", func(t *testing.T) {
		r := newKDRig(t)
		own := browserHello(t)
		_ = r.mem.Insert(context.Background(), auth.StoredPasskey{Passkey: auth.Passkey{Tenant: browserTenant, ID: own.credential, PublicKey: own.der}, Subject: "ana", KeyID: auth.NewPasskeyID(), CreatedAt: r.now.Add(-48 * time.Hour)})
		status, flow := r.start("ana")
		if status != http.StatusOK || flow["path"] != auth.BrowserFlowPasskey || r.mails() != 0 {
			t.Fatalf("%d %v, %d mails: want the passkey path and no code", status, flow, r.mails())
		}
		hello := browserHello(t)
		body := addBody(hello, "ana", flow, "", "https://app.kiff.dev", "kiff.dev", createdFlags, -7)
		// Without the approval: refused, whatever code.
		if status, out := r.as("ana", http.MethodPost, "/v1/me/passkeys/browser", body, nil); status != http.StatusForbidden || out["error"] != "approval_required" {
			t.Fatalf("no approval: %d %v", status, out)
		}
		// With it: added, not held.
		status, flow = r.start("ana")
		body = addBody(hello, "ana", flow, "", "https://app.kiff.dev", "kiff.dev", createdFlags, -7)
		header := own.header(t, browserTenant, http.MethodPost, "/v1/me/passkeys/browser", body, r.now, "")
		status, out := r.as("ana", http.MethodPost, "/v1/me/passkeys/browser", body, map[string]string{auth.PasskeyAssertionHeader: header})
		if status != http.StatusCreated || out["passkey"].(map[string]any)["added_by"] != "passkey" || out["passkey"].(map[string]any)["approves_from"] != nil {
			t.Fatalf("approved: %d %v: want 201, by passkey, no hold", status, out)
		}
	})
	t.Run("the person's only key is a phone's: the app adds it, and no code is sent", func(t *testing.T) {
		r := newKDRig(t)
		if err := r.devices.Insert(context.Background(), auth.ApprovalDevice{ID: "dev_phone", Tenant: browserTenant, Subject: "ana", Platform: "ios", PublicKey: browserHello(t).der, HasApprovalKey: true, CreatedAt: r.now}); err != nil {
			t.Fatal(err)
		}
		if status, out := r.start("ana"); status != http.StatusConflict || out["error"] != "use_phone" || r.mails() != 0 {
			t.Fatalf("%d %v: want 409 use_phone and no code", status, out)
		}
	})
	t.Run("another admin can sign: ask them, and no code is sent", func(t *testing.T) {
		r := newKDRig(t)
		if err := r.devices.Insert(context.Background(), auth.ApprovalDevice{ID: "dev_ben", Tenant: browserTenant, Subject: "ben", Platform: "android", PublicKey: browserHello(t).der, HasApprovalKey: true, CreatedAt: r.now}); err != nil {
			t.Fatal(err)
		}
		if status, out := r.start("ana"); status != http.StatusConflict || out["error"] != "ask_admin" || r.mails() != 0 {
			t.Fatalf("%d %v: want 409 ask_admin and no code", status, out)
		}
	})
	t.Run("someone gains a way to sign between the start and the add: the code no longer adds", func(t *testing.T) {
		for _, c := range []struct {
			name, want string
			gain       func(r *kdRig)
		}{
			{"another admin's phone", "ask_admin", func(r *kdRig) {
				if err := r.devices.Insert(context.Background(), auth.ApprovalDevice{ID: "dev_ben2", Tenant: browserTenant, Subject: "ben", Platform: "ios", PublicKey: browserHello(t).der, HasApprovalKey: true, CreatedAt: r.now}); err != nil {
					t.Fatal(err)
				}
			}},
			{"the person's own phone", "use_phone", func(r *kdRig) {
				if err := r.devices.Insert(context.Background(), auth.ApprovalDevice{ID: "dev_ana2", Tenant: browserTenant, Subject: "ana", Platform: "ios", PublicKey: browserHello(t).der, HasApprovalKey: true, CreatedAt: r.now}); err != nil {
					t.Fatal(err)
				}
			}},
			{"the person's own passkey", "approval_required", func(r *kdRig) {
				own := browserHello(t)
				_ = r.mem.Insert(context.Background(), auth.StoredPasskey{Passkey: auth.Passkey{Tenant: browserTenant, ID: own.credential, PublicKey: own.der}, Subject: "ana", KeyID: auth.NewPasskeyID(), CreatedAt: r.now.Add(-48 * time.Hour)})
			}},
		} {
			r := newKDRig(t)
			_, flow := r.start("ana")
			code := r.sentCode("ana@example.com")
			c.gain(r)
			status, out := r.as("ana", http.MethodPost, "/v1/me/passkeys/browser", addBody(browserHello(t), "ana", flow, code, "https://app.kiff.dev", "kiff.dev", createdFlags, -7), nil)
			if status < 400 || out["error"] != c.want {
				t.Fatalf("%s: %d %v, want %s", c.name, status, out, c.want)
			}
			if p, _, _ := r.mem.BrowserAdds(context.Background(), browserTenant, "ana", r.now.Add(-time.Hour)); p != 0 {
				t.Fatalf("%s: a passkey was added", c.name)
			}
		}
	})
	t.Run("three codes a day", func(t *testing.T) {
		r := newKDRig(t)
		for i := 1; i <= auth.BrowserCodesADay; i++ {
			if status, out := r.start("ana"); status != http.StatusOK {
				t.Fatalf("code %d: %d %v", i, status, out)
			}
		}
		mails := r.mails()
		if status, out := r.start("ana"); status != http.StatusTooManyRequests || out["error"] != "code_limit" || r.mails() != mails {
			t.Fatalf("a fourth code: %d %v, %d mails: want 429 code_limit and no mail", status, out, r.mails()-mails)
		}
		r.now = r.now.Add(24*time.Hour + time.Second)
		if status, _ := r.start("ana"); status != http.StatusOK {
			t.Fatalf("a day later: %d", status)
		}
	})
	t.Run("the person's own email of the add can't go: nothing is added", func(t *testing.T) {
		kdNotices = func(f *fakeNotices) notify.MembershipNotifier {
			return refusingNotices{f, "ana@example.com", "was added"}
		}
		t.Cleanup(func() { kdNotices = nil })
		r := newKDRig(t)
		_, flow := r.start("ana")
		status, out := r.as("ana", http.MethodPost, "/v1/me/passkeys/browser", addBody(browserHello(t), "ana", flow, r.sentCode("ana@example.com"), "https://app.kiff.dev", "kiff.dev", createdFlags, -7), nil)
		if status != http.StatusServiceUnavailable || out["error"] != "not_told" {
			t.Fatalf("%d %v: want 503 not_told", status, out)
		}
		if keys, _ := r.mem.ListForPerson(context.Background(), browserTenant, "ana"); len(keys) != 0 {
			t.Fatalf("kept %d passkeys no one was told of", len(keys))
		}
	})
	t.Run("one add a day per person, held and cancelled ones counted", func(t *testing.T) {
		r := newKDRig(t)
		if status, out := r.addByEmail("ana", browserHello(t)); status != http.StatusCreated {
			t.Fatalf("first: %d %v", status, out)
		}
		held, _ := r.mem.ListForPerson(context.Background(), browserTenant, "ana")
		_ = r.mem.RevokeHeld(context.Background(), browserTenant, held[0].KeyID, r.now)
		mails := r.mails()
		if status, out := r.start("ana"); status != http.StatusTooManyRequests || out["error"] != "day_limit" || r.mails() != mails {
			t.Fatalf("second: %d %v: want 429 day_limit and no code", status, out)
		}
		r.now = r.now.Add(24*time.Hour + time.Second)
		if status, _ := r.start("ana"); status != http.StatusOK {
			t.Fatalf("a day later: %d, want 200", status)
		}
	})
	t.Run("three adds a day per account", func(t *testing.T) {
		r := newKDRig(t)
		for i, s := range []string{"x1", "x2", "x3"} {
			_ = r.mem.Insert(context.Background(), auth.StoredPasskey{Passkey: auth.Passkey{Tenant: browserTenant, ID: []byte{byte(i), 9}}, Subject: s, KeyID: auth.NewPasskeyID(), CreatedAt: r.now.Add(-time.Hour), AddedBy: auth.PasskeyAddedByPasskey})
		}
		if status, out := r.start("ana"); status != http.StatusTooManyRequests || out["error"] != "account_day_limit" {
			t.Fatalf("%d %v: want 429 account_day_limit", status, out)
		}
	})
	t.Run("a test account", func(t *testing.T) {
		mem := auth.NewMemoryPasskeyStore()
		r := newKDRig(t, auth.GuardPasskeys(mem, auth.NewTestTenantGuard([]string{browserTenant}, func([]byte) bool { return false })))
		r.mem = mem
		if status, out := r.addByEmail("ana", browserHello(t)); status != http.StatusForbidden && status != http.StatusConflict && status != http.StatusUnprocessableEntity {
			t.Fatalf("%d %v: want the test account's refusal", status, out)
		}
		if keys, _ := mem.ListForPerson(context.Background(), browserTenant, "ana"); len(keys) != 0 {
			t.Fatalf("kept %d passkeys on a test account", len(keys))
		}
	})
}

// Invariant: an email code is the account's own, single use, for 10 minutes and 5 tries, for that person's flow only; a
// new start spends the old code; the creation must be for kiff.dev from app.kiff.dev, user-verified, ES256, and a
// credential on any account (held ones too) is refused.
// Category: account auth
// Attack: a code guessed, replayed or carried to another person's flow; a passkey made for another site, without user
// verification, on a weaker algorithm, or registered twice.
func TestABrowserPasskeysCodeAndCreationAreCheckedWhole(t *testing.T) {
	add := func(r *kdRig, flow map[string]any, code, origin, rpID string, flags byte, alg int, hello windowsHello) (int, map[string]any) {
		return r.as("ana", http.MethodPost, "/v1/me/passkeys/browser", addBody(hello, "ana", flow, code, origin, rpID, flags, alg), nil)
	}
	t.Run("five wrong codes spend the flow", func(t *testing.T) {
		r := newKDRig(t)
		_, flow := r.start("ana")
		code := r.sentCode("ana@example.com")
		for i := 1; i <= 5; i++ {
			status, out := add(r, flow, "000000x", "https://app.kiff.dev", "kiff.dev", createdFlags, -7, browserHello(t))
			want := "code_wrong"
			if i == 5 {
				want = "code_spent"
			}
			if status != http.StatusForbidden || out["error"] != want {
				t.Fatalf("try %d: %d %v, want %s", i, status, out, want)
			}
		}
		if status, out := add(r, flow, code, "https://app.kiff.dev", "kiff.dev", createdFlags, -7, browserHello(t)); status != http.StatusConflict || out["error"] != "flow_gone" {
			t.Fatalf("the right code after five wrong: %d %v, want flow_gone", status, out)
		}
	})
	t.Run("a code is used once", func(t *testing.T) {
		r := newKDRig(t)
		_, flow := r.start("ana")
		code := r.sentCode("ana@example.com")
		if status, out := add(r, flow, code, "https://app.kiff.dev", "kiff.dev", createdFlags, -7, browserHello(t)); status != http.StatusCreated {
			t.Fatalf("first: %d %v", status, out)
		}
		r.now = r.now.Add(25 * time.Hour) // past the day limit, so only the flow refuses
		if status, out := add(r, flow, code, "https://app.kiff.dev", "kiff.dev", createdFlags, -7, browserHello(t)); status != http.StatusConflict || out["error"] != "flow_gone" {
			t.Fatalf("again: %d %v, want flow_gone", status, out)
		}
	})
	t.Run("a new start spends the old code", func(t *testing.T) {
		r := newKDRig(t)
		_, first := r.start("ana")
		code := r.sentCode("ana@example.com")
		r.start("ana")
		if status, out := add(r, first, code, "https://app.kiff.dev", "kiff.dev", createdFlags, -7, browserHello(t)); status != http.StatusConflict {
			t.Fatalf("the old flow: %d %v, want flow_gone", status, out)
		}
	})
	t.Run("ten minutes", func(t *testing.T) {
		r := newKDRig(t)
		_, flow := r.start("ana")
		code := r.sentCode("ana@example.com")
		r.now = r.now.Add(10*time.Minute + time.Second)
		r.age = time.Minute
		if status, out := add(r, flow, code, "https://app.kiff.dev", "kiff.dev", createdFlags, -7, browserHello(t)); status != http.StatusConflict || out["error"] != "flow_gone" {
			t.Fatalf("%d %v: want flow_gone", status, out)
		}
	})
	t.Run("another person's flow", func(t *testing.T) {
		r := newKDRig(t)
		_, flow := r.start("ana")
		code := r.sentCode("ana@example.com")
		body := addBody(browserHello(t), "ben", flow, code, "https://app.kiff.dev", "kiff.dev", createdFlags, -7)
		if status, out := r.as("ben", http.MethodPost, "/v1/me/passkeys/browser", body, nil); status != http.StatusConflict || out["error"] != "flow_gone" {
			t.Fatalf("ben with ana's flow: %d %v, want flow_gone", status, out)
		}
	})
	for _, c := range []struct {
		name, origin, rp string
		flags            byte
		alg              int
	}{
		{"another origin", "https://evil.example", "kiff.dev", createdFlags, -7},
		{"kiff.dev itself, not the console", "https://kiff.dev", "kiff.dev", createdFlags, -7},
		{"another relying party", "https://app.kiff.dev", "evil.example", createdFlags, -7},
		{"no user verification", "https://app.kiff.dev", "kiff.dev", 0x01 | 0x40, -7},
		{"RS256, not ES256", "https://app.kiff.dev", "kiff.dev", createdFlags, -257},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newKDRig(t)
			_, flow := r.start("ana")
			status, out := add(r, flow, r.sentCode("ana@example.com"), c.origin, c.rp, c.flags, c.alg, browserHello(t))
			if status != http.StatusBadRequest || out["error"] != "registration_invalid" {
				t.Fatalf("%d %v: want 400 registration_invalid", status, out)
			}
			if keys, _ := r.mem.ListForPerson(context.Background(), browserTenant, "ana"); len(keys) != 0 {
				t.Fatal("kept a passkey from a refused creation")
			}
		})
	}
	t.Run("a credential on any account, held, is refused", func(t *testing.T) {
		r := newKDRig(t)
		hello := browserHello(t)
		hold := r.now.Add(time.Hour)
		_ = r.mem.Insert(context.Background(), auth.StoredPasskey{Passkey: auth.Passkey{Tenant: "ten_other", ID: hello.credential, PublicKey: hello.der}, Subject: "zed", KeyID: auth.NewPasskeyID(), CreatedAt: r.now.Add(-48 * time.Hour), HoldUntil: &hold})
		_, flow := r.start("ana")
		if status, out := add(r, flow, r.sentCode("ana@example.com"), "https://app.kiff.dev", "kiff.dev", createdFlags, -7, hello); status != http.StatusConflict || out["error"] != "passkey_registered" {
			t.Fatalf("%d %v: want 409 passkey_registered", status, out)
		}
	})
}

// Invariant: a held passkey is removed in its hold by any owner or admin, or by the email's link, which removes only that
// one passkey, once, and nothing after the hold; a member can't, and after the hold it's the person's own.
// Category: account auth
// Attack: the link used on another passkey, twice, or after the hold; a member removing an admin's key.
func TestAHeldPasskeyIsRemovedByAnAdminOrItsLinkOnly(t *testing.T) {
	r := newKDRig(t)
	if status, out := r.addByEmail("ana", browserHello(t)); status != http.StatusCreated {
		t.Fatalf("add: %d %v", status, out)
	}
	var token string
	r.notices.mu.Lock()
	for _, n := range r.notices.sent {
		if i := strings.Index(n.URL, "#"); i > 0 && strings.Contains(n.URL, "/passkeys/cancel") {
			token = n.URL[i+1:]
		}
	}
	r.notices.mu.Unlock()
	keys, _ := r.mem.ListForPerson(context.Background(), browserTenant, "ana")
	if token == "" || len(keys) != 1 {
		t.Fatalf("token %q, %d keys", token, len(keys))
	}
	// Another of the account's passkeys, not held: the link never touches it.
	other := browserHello(t)
	_ = r.mem.Insert(context.Background(), auth.StoredPasskey{Passkey: auth.Passkey{Tenant: browserTenant, ID: other.credential, PublicKey: other.der}, Subject: "ben", KeyID: auth.NewPasskeyID(), CreatedAt: r.now.Add(-48 * time.Hour)})

	// An admin sees it; a member can't remove it.
	if status, out := r.as("ben", http.MethodGet, "/v1/account/passkeys/held", "", nil); status != http.StatusOK || len(out["passkeys"].([]any)) != 1 {
		t.Fatalf("held list: %d %v", status, out)
	}
	if status, _ := r.as("cat", http.MethodDelete, "/v1/account/passkeys/held/"+keys[0].KeyID, "", nil); status != http.StatusForbidden {
		t.Fatalf("a member removing: %d, want 403", status)
	}
	if status := r.cancel("not-the-token"); status != http.StatusNotFound {
		t.Fatalf("another token: %d, want 404", status)
	}
	if status := r.cancel(token); status != http.StatusOK {
		t.Fatalf("the link: %d, want 200", status)
	}
	if status := r.cancel(token); status != http.StatusNotFound {
		t.Fatalf("the link again: %d, want 404", status)
	}
	if kept, _ := r.mem.ListForPerson(context.Background(), browserTenant, "ben"); len(kept) != 1 {
		t.Fatal("the link removed another passkey")
	}

	// After the hold the link removes nothing, and neither does an admin.
	r2 := newKDRig(t)
	r2.addByEmail("ana", browserHello(t))
	var token2 string
	r2.notices.mu.Lock()
	for _, n := range r2.notices.sent {
		if i := strings.Index(n.URL, "#"); i > 0 {
			token2 = n.URL[i+1:]
		}
	}
	r2.notices.mu.Unlock()
	held, _ := r2.mem.ListForPerson(context.Background(), browserTenant, "ana")
	r2.now = r2.now.Add(24*time.Hour + time.Second)
	if status := r2.cancel(token2); status != http.StatusNotFound {
		t.Fatalf("the link after the hold: %d, want 404", status)
	}
	if status, _ := r2.as("ben", http.MethodDelete, "/v1/account/passkeys/held/"+held[0].KeyID, "", nil); status != http.StatusNotFound {
		t.Fatalf("an admin after the hold: %d, want 404", status)
	}
	if kept, _ := r2.mem.ListForPerson(context.Background(), browserTenant, "ana"); len(kept) != 1 || kept[0].IsRevoked() {
		t.Fatal("a passkey past its hold was removed")
	}
	// In the hold, an admin removes it, audited.
	r3 := newKDRig(t)
	r3.addByEmail("ana", browserHello(t))
	held3, _ := r3.mem.ListForPerson(context.Background(), browserTenant, "ana")
	if status, _ := r3.as("ben", http.MethodDelete, "/v1/account/passkeys/held/"+held3[0].KeyID, "", nil); status != http.StatusNoContent {
		t.Fatalf("an admin in the hold: %d, want 204", status)
	}
	if got := strings.Join(r3.members.audited, ";"); !strings.Contains(got, "cancelled ana "+held3[0].KeyID+" how=admin") {
		t.Fatalf("audit %q", got)
	}
	if !bytes.Contains([]byte(strings.Join(r.members.audited, ";")), []byte("how=link")) {
		t.Fatalf("the link's cancel isn't audited: %v", r.members.audited)
	}
}

// failingInsert is a passkey store whose Insert fails with err, after the add's earlier reads pass.
type failingInsert struct {
	auth.PasskeyStore
	err error
}

func (s failingInsert) Insert(context.Context, auth.StoredPasskey) error { return s.err }

// failingRevoke is a passkey store whose Revoke fails, so a key can't be taken back.
type failingRevoke struct{ auth.PasskeyStore }

func (failingRevoke) Revoke(context.Context, string, string, string, time.Time) error {
	return errors.New("the database is gone")
}

// Invariant: on the email path the person is told of the add before it's made, so when the add then fails (a race on
// the credential, a test account's guard, a store error) they're told once, and only they, that nothing was added; a
// success never sends it, and a failure to send it adds nothing.
// Category: account auth
// Attack: the person holds an email about a passkey that doesn't exist, with a cancel link pointing at nothing, and
// looks for a key that was never added (or ignores the next real one).
func TestAnEmailPathAddThatFailsAfterItsEmailSaysNothingWasAdded(t *testing.T) {
	undone := func(r *kdRig) (to []string) {
		r.notices.mu.Lock()
		defer r.notices.mu.Unlock()
		for i, n := range r.notices.sent {
			if strings.Contains(n.Subject, "wasn't added") {
				to = append(to, r.notices.to[i])
			}
		}
		return to
	}
	for name, err := range map[string]error{
		"a race on the credential": auth.ErrPasskeyDuplicate,
		"a test account's guard":   &auth.TestTenantKeyError{Fingerprint: "x"},
		"a store error":            errors.New("the database is gone"),
	} {
		t.Run(name, func(t *testing.T) {
			mem := auth.NewMemoryPasskeyStore()
			r := newKDRig(t, failingInsert{mem, err})
			r.mem = mem
			status, out := r.addByEmail("ana", browserHello(t))
			if status < 400 {
				t.Fatalf("%d %v: want a refusal", status, out)
			}
			if got := undone(r); len(got) != 1 || got[0] != "ana@example.com" {
				t.Fatalf("undone mails to %v: want one, to the person", got)
			}
			if keys, _ := mem.ListForPerson(context.Background(), browserTenant, "ana"); len(keys) != 0 {
				t.Fatal("a passkey was kept")
			}
		})
	}
	t.Run("a race whose credential landed on this account: no undone email, the add stands", func(t *testing.T) {
		mem := auth.NewMemoryPasskeyStore()
		hello := browserHello(t)
		r := newKDRig(t, landsFirst{mem, hello, nil})
		r.mem = mem
		if status, _ := r.addByEmail("ana", hello); status != http.StatusConflict {
			t.Fatalf("%d: want 409 passkey_registered", status)
		}
		if got := undone(r); len(got) != 0 {
			t.Fatalf("undone mails %v, but the passkey is on the account", got)
		}
	})
	for name, land := range map[string]func(*auth.StoredPasskey){
		"another person's":    func(p *auth.StoredPasskey) { p.Subject = "ben" },
		"one already removed": func(p *auth.StoredPasskey) { gone := p.CreatedAt; p.RevokedAt = &gone },
	} {
		t.Run("a race whose credential is on the account as "+name+": the undone email goes", func(t *testing.T) {
			mem := auth.NewMemoryPasskeyStore()
			hello := browserHello(t)
			r := newKDRig(t, landsFirst{mem, hello, land})
			r.mem = mem
			if status, _ := r.addByEmail("ana", hello); status != http.StatusConflict {
				t.Fatalf("%d: want 409", status)
			}
			if got := undone(r); len(got) != 1 {
				t.Fatalf("undone mails %v: want one, the person's own add isn't there", got)
			}
		})
	}
	t.Run("a success never sends it", func(t *testing.T) {
		r := newKDRig(t)
		if status, out := r.addByEmail("ana", browserHello(t)); status != http.StatusCreated {
			t.Fatalf("%d %v", status, out)
		}
		if got := undone(r); len(got) != 0 {
			t.Fatalf("undone mails %v on a success", got)
		}
	})
	t.Run("the undone email can't go: logged, nothing added, nothing retried", func(t *testing.T) {
		kdNotices = func(f *fakeNotices) notify.MembershipNotifier {
			return refusingNotices{f, "ana@example.com", "wasn't added"}
		}
		t.Cleanup(func() { kdNotices = nil })
		mem := auth.NewMemoryPasskeyStore()
		r := newKDRig(t, failingInsert{mem, errors.New("the database is gone")})
		r.mem = mem
		if status, _ := r.addByEmail("ana", browserHello(t)); status != http.StatusInternalServerError {
			t.Fatalf("%d: want 500", status)
		}
		if keys, _ := mem.ListForPerson(context.Background(), browserTenant, "ana"); len(keys) != 0 {
			t.Fatal("a passkey was kept")
		}
	})
}

// landsFirst is a passkey store where the same credential lands on the account (a second tab) just before this add's
// Insert, which then finds it a duplicate.
type landsFirst struct {
	*auth.MemoryPasskeyStore
	hello windowsHello
	// change, when set, alters the key that lands first (whose it is, whether it's removed).
	change func(*auth.StoredPasskey)
}

func (s landsFirst) Insert(ctx context.Context, p auth.StoredPasskey) error {
	if bytes.Equal(p.ID, s.hello.credential) {
		hold := p.CreatedAt.Add(auth.PasskeyEmailHold)
		first := auth.StoredPasskey{Passkey: p.Passkey, Subject: p.Subject, KeyID: auth.NewPasskeyID(), CreatedAt: p.CreatedAt,
			AddedBy: auth.PasskeyAddedByEmail, HoldUntil: &hold}
		if s.change != nil {
			s.change(&first)
		}
		_ = s.MemoryPasskeyStore.Insert(ctx, first)
	}
	return s.MemoryPasskeyStore.Insert(ctx, p)
}

// Invariant: a passkey added in the browser stands only with its audit row: when the row can't be written, the key just
// inserted is removed, the person is told on the email path that nothing was added, no one else is told of the add, and
// the answer is 503 not_recorded.
// Category: account auth
// Attack: a new way to approve money writes exists with no record in the account's history of who added it or how.
func TestABrowserPasskeyAddWithNoAuditRowDoesntStand(t *testing.T) {
	mailsAbout := func(r *kdRig, subject string) (to []string) {
		r.notices.mu.Lock()
		defer r.notices.mu.Unlock()
		for i, n := range r.notices.sent {
			if strings.Contains(n.Subject, subject) {
				to = append(to, r.notices.to[i])
			}
		}
		return to
	}
	t.Run("the email path", func(t *testing.T) {
		r := newKDRig(t)
		r.members.failAdded = true
		status, out := r.addByEmail("ana", browserHello(t))
		if status != http.StatusServiceUnavailable || out["error"] != "not_recorded" {
			t.Fatalf("%d %v: want 503 not_recorded", status, out)
		}
		if keys, _ := r.mem.ListForPerson(context.Background(), browserTenant, "ana"); len(keys) != 0 {
			t.Fatalf("kept %d passkeys: want the unrecorded one removed", len(keys))
		}
		if got := mailsAbout(r, "wasn't added"); strings.Join(got, ",") != "ana@example.com" {
			t.Fatalf("undone mails to %v: want one, to the person", got)
		}
		// The person's own email of the add went before the insert; no one else is told of it.
		if got := mailsAbout(r, "was added"); strings.Join(got, ",") != "ana@example.com" {
			t.Fatalf("added mails to %v: want the person's only", got)
		}
	})
	t.Run("the key can't be taken back either: it stands, and everyone is told of the add", func(t *testing.T) {
		mem := auth.NewMemoryPasskeyStore()
		r := newKDRig(t, failingRevoke{mem})
		r.mem = mem
		r.members.failAdded = true
		status, out := r.addByEmail("ana", browserHello(t))
		if status != http.StatusInternalServerError {
			t.Fatalf("%d %v: want 500", status, out)
		}
		// The page shows the API's line, never its own "wasn't added".
		if msg, _ := out["message"].(string); !strings.HasSuffix(msg, "so it was added.") {
			t.Fatalf("message %q: want the line saying it was added", msg)
		}
		if keys, _ := mem.ListForPerson(context.Background(), browserTenant, "ana"); len(keys) != 1 {
			t.Fatalf("kept %d passkeys: the one that couldn't be removed stands", len(keys))
		}
		if got := mailsAbout(r, "wasn't added"); len(got) != 0 {
			t.Fatalf("undone mails to %v, but the passkey is on the account", got)
		}
		if got := mailsAbout(r, "was added"); strings.Join(got, ",") != "ana@example.com,ben@example.com" {
			t.Fatalf("added mails to %v: want the person and every other admin", got)
		}
	})
	t.Run("the passkey path", func(t *testing.T) {
		r := newKDRig(t)
		own := browserHello(t)
		_ = r.mem.Insert(context.Background(), auth.StoredPasskey{Passkey: auth.Passkey{Tenant: browserTenant, ID: own.credential, PublicKey: own.der}, Subject: "ana", KeyID: auth.NewPasskeyID(), CreatedAt: r.now.Add(-48 * time.Hour)})
		r.members.failAdded = true
		_, flow := r.start("ana")
		hello := browserHello(t)
		body := addBody(hello, "ana", flow, "", "https://app.kiff.dev", "kiff.dev", createdFlags, -7)
		header := own.header(t, browserTenant, http.MethodPost, "/v1/me/passkeys/browser", body, r.now, "")
		status, out := r.as("ana", http.MethodPost, "/v1/me/passkeys/browser", body, map[string]string{auth.PasskeyAssertionHeader: header})
		if status != http.StatusServiceUnavailable || out["error"] != "not_recorded" {
			t.Fatalf("%d %v: want 503 not_recorded", status, out)
		}
		if keys, _ := r.mem.ListForPerson(context.Background(), browserTenant, "ana"); len(keys) != 1 {
			t.Fatalf("kept %d passkeys: want only the one that approved", len(keys))
		}
		if got := append(mailsAbout(r, "was added"), mailsAbout(r, "wasn't added")...); len(got) != 0 {
			t.Fatalf("mails to %v: nothing was added, and no one was told of it before", got)
		}
	})
}

// Invariant: start and add answer in the language of the page that asked (Accept-Language), so a refusal reads in the
// page's language; with none named, in the person's. The emails stay in the person's language whatever the page's is.
// Category: words
func TestBrowserPasskeyAnswersInThePagesLanguage(t *testing.T) {
	fr, en := words.PasskeyBrowserFor(words.Lang("fr")), words.PasskeyBrowserFor(words.EN)
	r := newKDRig(t)
	if status, out := r.as("cat", http.MethodPost, "/v1/me/passkeys/browser/start", "{}", map[string]string{"Accept-Language": "fr-FR,fr;q=0.9"}); status != http.StatusForbidden || out["message"] != fr.AdminsOnly {
		t.Fatalf("%d %v: want the French refusal for a French page", status, out)
	}
	if status, out := r.as("cat", http.MethodPost, "/v1/me/passkeys/browser/start", "{}", nil); status != http.StatusForbidden || out["message"] != en.AdminsOnly {
		t.Fatalf("%d %v: want the person's language with no page language", status, out)
	}
	r.as("ana", http.MethodPost, "/v1/me/passkeys/browser/start", "{}", map[string]string{"Accept-Language": "fr"})
	r.notices.mu.Lock()
	defer r.notices.mu.Unlock()
	if len(r.notices.sent) == 0 {
		t.Fatal("no code email: want one, in the person's language")
	}
	for _, n := range r.notices.sent {
		if n.Subject != en.CodeSubject {
			t.Fatalf("email %q: want the person's language (%q), not the page's", n.Subject, en.CodeSubject)
		}
	}
}
