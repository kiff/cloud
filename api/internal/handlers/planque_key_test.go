package handlers_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
)

const (
	planqueURL    = "https://planque.example"
	planqueSecret = "planque-signs-with-this"
)

type goneAccounts map[string]bool

func (g goneAccounts) Erasing(_ context.Context, id string) (bool, error) {
	if id == "unread" {
		return false, errors.New("the accounts can't be read")
	}
	return g[id], nil
}

// firstKey is an account with nothing of planque's yet, and planque asking for its key.
type firstKey struct {
	t        *testing.T
	mux      *http.ServeMux
	devices  auth.DeviceStore
	sessions auth.DeveloperSessionStore
	keys     *auth.MemoryAPIKeyStore
	h        *handlers.PlanqueKeyHandler
	now      time.Time
	n        int
}

type aDevice struct {
	id  string
	key *ecdsa.PrivateKey
	der []byte
}

func newFirstKey(t *testing.T) *firstKey {
	t.Helper()
	ctx := context.Background()
	members := membership.NewService(membership.NewMemoryStore())
	for _, a := range []string{"t1", "t2", "gone", "unread"} {
		if _, err := members.EnsureFounder(ctx, a, "alice"); err != nil {
			t.Fatal(err)
		}
	}
	for who, role := range map[string]membership.Role{"erin": membership.RoleEditor, "vic": membership.RoleViewer} {
		_, tok, err := members.CreateInvite(ctx, "t1", membership.Actor{Subject: "alice"}, membership.InviteRequest{Email: who + "@x.io", Role: role})
		if err != nil {
			t.Fatal(err)
		}
		if _, err := members.AcceptInvite(ctx, tok, membership.Actor{Subject: who}); err != nil {
			t.Fatal(err)
		}
	}
	f := &firstKey{t: t, mux: http.NewServeMux(), devices: auth.NewMemoryDeviceStore(), sessions: auth.NewMemoryDeveloperSessionStore(),
		keys: auth.NewMemoryAPIKeyStore(), now: time.Now().UTC().Truncate(time.Second)}
	f.h = &handlers.PlanqueKeyHandler{Secret: planqueSecret, URLs: []string{planqueURL + "/"}, Devices: f.devices, Members: members, Sessions: f.sessions,
		Keys: f.keys, Accounts: goneAccounts{"gone": true}, Made: auth.NewMemorySignedRequests(), Now: func() time.Time { return f.now }}
	f.h.RegisterPublic(f.mux)
	return f
}

func newP256(t *testing.T) (*ecdsa.PrivateKey, []byte) {
	t.Helper()
	k, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&k.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return k, der
}

// device is one of who's on account, signed in as change leaves its session.
func (f *firstKey) device(account, who string, change func(*auth.ApprovalDevice, *auth.DeveloperSession)) aDevice {
	f.t.Helper()
	k, der := newP256(f.t)
	_, approval := newP256(f.t)
	d := auth.ApprovalDevice{ID: auth.NewDeviceID(), Tenant: account, Subject: who, Name: "phone", Platform: "android", PublicKey: der, CreatedAt: f.now}
	s := auth.DeveloperSession{ID: "ses_" + d.ID, Subject: who, Tenant: account, TokenHash: sha256.Sum256(der), CreatedAt: f.now, ExpiresAt: f.now.Add(24 * time.Hour),
		DevicePublicKey: der, DeviceID: d.ID, ApprovalPublicKey: approval, ApprovalMode: auth.ApprovalModeKey}
	if change != nil {
		change(&d, &s)
	}
	if err := f.devices.Insert(context.Background(), d); err != nil {
		f.t.Fatal(err)
	}
	if err := f.sessions.Insert(context.Background(), s); err != nil {
		f.t.Fatal(err)
	}
	return aDevice{d.ID, k, der}
}

func (f *firstKey) message(account string) string {
	f.n++
	return strings.Join([]string{"planque.request.v1", planqueURL, account, "GET", "/v1/accounts/" + account + "/grants?n=" + strconv.Itoa(f.n),
		"e3b0c44298fc1c149afbf4c8996fb92427ae41e4649b934ca495991b7852b855", f.now.Format(time.RFC3339)}, "\n")
}

func (f *firstKey) body(account string, d aDevice, message string) []byte {
	sum := sha256.Sum256([]byte(message))
	sig, _ := ecdsa.SignASN1(rand.Reader, d.key, sum[:])
	b, _ := json.Marshal(map[string]string{"account": account, "device_id": d.id, "message": base64.StdEncoding.EncodeToString([]byte(message)),
		"signature": base64.StdEncoding.EncodeToString(sig)})
	return b
}

func (f *firstKey) send(body []byte, sign func(id, ts string) string) (int, map[string]string) {
	r := httptest.NewRequest(http.MethodPost, handlers.PlanqueKeyPath, bytes.NewReader(body))
	ts := strconv.FormatInt(f.now.Unix(), 10)
	r.Header.Set("Planque-Request-Id", "r1")
	r.Header.Set("Planque-Request-Timestamp", ts)
	r.Header.Set("Planque-Request-Signature", sign("r1", ts))
	w := httptest.NewRecorder()
	f.mux.ServeHTTP(w, r)
	var out map[string]string
	_ = json.Unmarshal(w.Body.Bytes(), &out)
	return w.Code, out
}

func signedAs(secret, prefix string, body []byte) func(id, ts string) string {
	return func(id, ts string) string {
		m := hmac.New(sha256.New, []byte(secret))
		m.Write([]byte(prefix + id + "." + ts + "."))
		m.Write(body)
		return "v1," + base64.StdEncoding.EncodeToString(m.Sum(nil))
	}
}

func (f *firstKey) ask(account string, d aDevice, message string) (int, map[string]string) {
	b := f.body(account, d, message)
	return f.send(b, signedAs(planqueSecret, "connector-key:", b))
}

func (f *firstKey) live(account string) []auth.APIKeyRecord {
	f.t.Helper()
	keys, err := f.keys.ListActive(context.Background(), account)
	if err != nil {
		f.t.Fatal(err)
	}
	return keys
}

// The phone's first look at an account that no app set up gives planque its key: planque's own, that connects tools and does
// nothing else, in the account's list beside the others.
func TestADevicesFirstSignatureGivesPlanqueItsKey(t *testing.T) {
	f := newFirstKey(t)
	phone := f.device("t1", "alice", nil)
	code, out := f.ask("t1", phone, f.message("t1"))
	if code != http.StatusCreated || out["key"] == "" {
		t.Fatalf("%d %v", code, out)
	}
	parsed, err := auth.ParseAPIKey(out["key"])
	if err != nil || parsed.Tenant != "t1" {
		t.Fatalf("%+v %v", parsed, err)
	}
	keys := f.live("t1")
	if len(keys) != 1 || keys[0].KeyHash != parsed.Hash || !slices.Equal(keys[0].Roles, []string{auth.RoleConnector}) || keys[0].Label != "planque" ||
		keys[0].Subject != "alice" || keys[0].AgentID != "" {
		t.Errorf("listed %+v", keys)
	}
	if len(f.live("t2")) != 0 {
		t.Error("another account has a key")
	}
}

// Invariant: planque is given an account's key at the signature of a device that approves, of a person who may make keys there
// Category: authority
// Attack: planque's secret with nobody's signature, or somebody's who couldn't make a key on KIFF's own route: another
// account's, a view-only computer's, an editor's, a test key's; or a signature over something else, or an old one
// Refused: each, with no key made
func TestNothingLessThanADevicesSignatureGivesPlanqueAKey(t *testing.T) {
	f := newFirstKey(t)
	test := f.device("t1", "alice", nil)
	f.h.Restriction = auth.NewKeyRestriction(func(der []byte) bool { return bytes.Equal(der, test.der) }, []string{"t1"})
	phone := f.device("t1", "alice", nil)
	view := func(mode string) func(*auth.ApprovalDevice, *auth.DeveloperSession) {
		return func(_ *auth.ApprovalDevice, s *auth.DeveloperSession) {
			s.ApprovalMode, s.ApprovalPublicKey = mode, nil
		}
	}
	signedOut := f.device("t1", "alice", nil)
	if err := f.sessions.Revoke(context.Background(), "ses_"+signedOut.id, f.now); err != nil {
		t.Fatal(err)
	}
	old := f.now.Add(-6 * time.Minute).Format(time.RFC3339)
	other := f.message("t1")
	for name, c := range map[string]struct {
		account string
		d       aDevice
		message string
		why     string
	}{
		"another account's device":        {"t1", f.device("t2", "alice", nil), other, "unknown_device"},
		"an unknown device":               {"t1", aDevice{"dev_none", phone.key, phone.der}, other, "unknown_device"},
		"another's signature":             {"t1", aDevice{phone.id, test.key, test.der}, other, "signature_invalid"},
		"an editor":                       {"t1", f.device("t1", "erin", nil), other, "not_allowed"},
		"a viewer":                        {"t1", f.device("t1", "vic", nil), other, "not_allowed"},
		"a view-only computer":            {"t1", f.device("t1", "alice", view(auth.ApprovalModeView)), other, "view_only"},
		"a computer that asks its phone":  {"t1", f.device("t1", "alice", view(auth.ApprovalModePhone)), other, "view_only"},
		"a computer's key kept on a disk": {"t1", f.device("t1", "alice", func(d *auth.ApprovalDevice, _ *auth.DeveloperSession) { d.KeyStore = auth.KeyStoreSoftware }), other, "view_only"},
		"a device that signed out":        {"t1", signedOut, other, "view_only"},
		"a test key":                      {"t1", test, other, "view_only"},
		"a message for another account":   {"t1", phone, f.message("t2"), "not_this_account"},
		"another account's path":          {"t1", phone, strings.Replace(other, "/v1/accounts/t1/", "/v1/accounts/t2/", 1), "not_this_account"},
		"a message to another service":    {"t1", phone, strings.Replace(other, planqueURL, "https://elsewhere.example", 1), "not_this_account"},
		"one of KIFF's own messages":      {"t1", phone, strings.Replace(other, "planque.request.v1", "kiff.request.v1", 1), "not_this_account"},
		"an old message":                  {"t1", phone, strings.Replace(other, f.now.Format(time.RFC3339), old, 1), "signed_at_out_of_range"},
		"an account that's being deleted": {"gone", f.device("gone", "alice", nil), f.message("gone"), "account_deleted"},
	} {
		if code, out := f.ask(c.account, c.d, c.message); code != http.StatusForbidden || out["error"] != c.why || out["key"] != "" {
			t.Errorf("%s: %d %v, want %s", name, code, out, c.why)
		}
	}
	good := f.body("t1", phone, f.message("t1"))
	for name, sign := range map[string]func(id, ts string) string{
		"nobody's":          func(string, string) string { return "" },
		"another secret's":  signedAs("another", "connector-key:", good),
		"a classing's":      signedAs(planqueSecret, "classify:", good),
		"an event's":        signedAs(planqueSecret, "", good),
		"over another body": signedAs(planqueSecret, "connector-key:", []byte("{}")),
	} {
		if code, out := f.send(good, sign); code != http.StatusUnauthorized || out["key"] != "" {
			t.Errorf("signed as %s: %d %v", name, code, out)
		}
	}
	if code, _ := f.ask("unread", f.device("unread", "alice", nil), f.message("unread")); code != http.StatusServiceUnavailable {
		t.Errorf("an account that can't be read: %d", code)
	}
	for _, a := range []string{"t1", "t2", "gone", "unread"} {
		if keys := f.live(a); len(keys) != 0 {
			t.Errorf("%s has %d keys", a, len(keys))
		}
	}
}

// Invariant: an account has one connector key, and one that was used or taken away is never followed by another by itself
// Category: authority
// Attack: the same signature sent twice, two devices at once, or a look after somebody ended planque's access
// Refused: no second key; only one that planque never got goes, as the next is made
func TestPlanqueIsGivenAnAccountsKeyOnce(t *testing.T) {
	ctx := context.Background()
	f := newFirstKey(t)
	phone, tablet := f.device("t1", "alice", nil), f.device("t1", "alice", nil)
	first := f.message("t1")
	if code, out := f.ask("t1", phone, first); code != http.StatusCreated {
		t.Fatalf("%d %v", code, out)
	}
	if code, out := f.ask("t1", phone, first); code != http.StatusForbidden || out["error"] != "signature_replayed" {
		t.Errorf("the same signature again: %d %v", code, out)
	}
	// planque never got that one: its answer was lost.
	lost := f.live("t1")[0].ID
	if code, out := f.ask("t1", tablet, f.message("t1")); code != http.StatusCreated {
		t.Fatalf("after a lost answer: %d %v", code, out)
	}
	keys := f.live("t1")
	if len(keys) != 1 || keys[0].ID == lost {
		t.Fatalf("after a lost answer: %+v", keys)
	}
	if err := f.keys.Touch(ctx, keys[0].ID, f.now); err != nil {
		t.Fatal(err)
	}
	refused := func(when string) {
		t.Helper()
		if code, out := f.ask("t1", tablet, f.message("t1")); code != http.StatusForbidden || out["error"] != "key_before" {
			t.Errorf("%s: %d %v", when, code, out)
		}
	}
	refused("while it's in use")
	if err := f.keys.Revoke(ctx, keys[0].ID, f.now); err != nil {
		t.Fatal(err)
	}
	refused("once somebody took it away")
	if keys := f.live("t1"); len(keys) != 0 {
		t.Errorf("it came back: %+v", keys)
	}

	both := newFirstKey(t)
	var wg sync.WaitGroup
	for range 8 {
		b := both.body("t1", both.device("t1", "alice", nil), both.message("t1"))
		wg.Go(func() { both.send(b, signedAs(planqueSecret, "connector-key:", b)) })
	}
	wg.Wait()
	if keys := both.live("t1"); len(keys) != 1 {
		t.Errorf("%d keys, of eight devices at once", len(keys))
	}
}
