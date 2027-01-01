package handlers

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/hex"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/profile"
)

// Add this Mac (design/add-this-mac.md): a computer paired in phone mode asks
// its phone to approve an act; the phone reads it, and declines or sends it.

const (
	askTenant  = "acct_asks"
	askSubject = "user_asks"
	askPhone   = "dev_phone"
	askMac     = "dev_mac"
)

var askHosts = asks.Hosts{KIFF: "api.kiff.test", Tafs: "tafs.kiff.test", Gateway: "mcp.kiff.test", Planque: "planque.kiff.test"}

type askNotes struct {
	mu  sync.Mutex
	got []alert.Event
}

func (n *askNotes) Notify(ev alert.Event) {
	n.mu.Lock()
	defer n.mu.Unlock()
	n.got = append(n.got, ev)
}

// askKey is a fresh P-256 public key (SPKI DER), as a device registers.
func askKey(t *testing.T) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	der, err := x509.MarshalPKIXPublicKey(&key.PublicKey)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

type askRig struct {
	t        *testing.T
	store    *asks.MemoryStore
	devices  *auth.MemoryDeviceStore
	sess     *auth.MemoryDeveloperSessionStore
	drafts   *agentdrafts.MemoryStore
	pairings *auth.MemoryPairingStore
	notes    *askNotes
	now      time.Time
	mux      *http.ServeMux
}

func newAskRig(t *testing.T) *askRig {
	t.Helper()
	r := &askRig{t: t, store: asks.NewMemoryStore(), devices: auth.NewMemoryDeviceStore(), sess: auth.NewMemoryDeveloperSessionStore(), notes: &askNotes{},
		now: time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)}
	phoneKey, macKey := askKey(t), askKey(t)
	for _, d := range []auth.ApprovalDevice{
		{ID: askPhone, Tenant: askTenant, Subject: askSubject, Name: "Ana's iPhone", Platform: "ios", PublicKey: phoneKey, HasApprovalKey: true, CreatedAt: r.now},
		{ID: askMac, Tenant: askTenant, Subject: askSubject, Name: "Ana's Mac", Platform: "macos", PublicKey: macKey, CreatedAt: r.now},
	} {
		if err := r.devices.Insert(context.Background(), d); err != nil {
			t.Fatal(err)
		}
	}
	// The Mac's session: phone mode, approving through the phone.
	if err := r.sess.Insert(context.Background(), auth.DeveloperSession{ID: "ds_mac", Subject: askSubject, Tenant: askTenant,
		TokenHash: [32]byte{9}, CreatedAt: r.now, ExpiresAt: r.now.Add(30 * 24 * time.Hour), DeviceID: askMac,
		ApprovalMode: auth.ApprovalModePhone, ApprovesThrough: askPhone}); err != nil {
		t.Fatal(err)
	}
	r.signIn(askPhone)
	// The Mac was paired by the phone's approval: the phone it asks.
	r.pairings = auth.NewMemoryPairingStore()
	claimed := r.now.Add(-24 * time.Hour)
	if err := r.pairings.Insert(context.Background(), auth.Pairing{ID: auth.NewPairingID(), Tenant: askTenant, Subject: askSubject,
		ApprovedBy: askPhone, PublicKey: macKey, NonceHash: []byte("mac"), Expires: claimed.Add(time.Minute), CreatedAt: claimed, ClaimedAt: &claimed}); err != nil {
		t.Fatal(err)
	}
	// The draft the asks confirm, waiting at v1.
	r.drafts = agentdrafts.NewMemoryStore()
	r.draft("drf_1", askTenant)
	h := NewAsksHandler(r.store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(r.pairings).WithDrafts(r.drafts, nil).WithClock(func() time.Time { return r.now })
	r.mux = http.NewServeMux()
	h.Register(r.mux)
	return r
}

// signIn gives the person's device a session that hasn't ended.
func (r *askRig) signIn(device string) {
	r.t.Helper()
	var hash [32]byte
	copy(hash[:], "in/"+device)
	if err := r.sess.Insert(context.Background(), auth.DeveloperSession{ID: "ds_in_" + device, Subject: askSubject, Tenant: askTenant, TokenHash: hash,
		CreatedAt: r.now, ExpiresAt: r.now.Add(90 * 24 * time.Hour), DeviceID: device, ApprovalMode: auth.ApprovalModeKey}); err != nil {
		r.t.Fatal(err)
	}
}

// draft keeps a draft that waits, at v1.
func (r *askRig) draft(id, tenant string) {
	r.t.Helper()
	if err := r.drafts.Create(context.Background(), agentdrafts.D{ID: id, TenantID: tenant, AgentID: "agt_digest", Cards: json.RawMessage(`[]`),
		Version: "v1", Status: agentdrafts.Draft, CreatedAt: r.now, ExpiresAt: r.now.Add(agentdrafts.DefaultTTL)}); err != nil {
		r.t.Fatal(err)
	}
}

// mac is the computer's session in phone mode, approving through the phone.
func mac() auth.Identity {
	return auth.Identity{Tenant: askTenant, Subject: askSubject, DeviceID: askMac, DeviceSessionID: "ds_mac", DeviceName: "Ana's Mac", DeviceKey: []byte{2},
		ApprovalMode: auth.ApprovalModePhone, ApprovesThrough: askPhone, MemberRole: membership.RoleAdmin}
}

// phone is the person's phone with its approval key.
func phone() auth.Identity {
	return auth.Identity{Tenant: askTenant, Subject: askSubject, DeviceID: askPhone, DeviceName: "Ana's iPhone", DeviceKey: []byte{1},
		ApprovalKey: []byte{3}, ApprovalMode: auth.ApprovalModeKey}
}

// do serves one request as id, signed with key ("" for none: not signed).
func (r *askRig) do(id *auth.Identity, key, method, path string, body any) (int, map[string]any) {
	r.t.Helper()
	var b []byte
	if body != nil {
		b, _ = json.Marshal(body)
	}
	req := httptest.NewRequest(method, path, bytes.NewReader(b))
	ctx := req.Context()
	if id != nil {
		ctx = auth.WithIdentity(ctx, *id)
	}
	if key != "" {
		ctx = auth.WithSignedWith(ctx, auth.SignedWith{Key: key})
	}
	rec := httptest.NewRecorder()
	r.mux.ServeHTTP(rec, req.WithContext(ctx))
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

func confirmAsk() map[string]any {
	return map[string]any{"method": "POST", "url": "https://api.kiff.test/v1/me/agent-drafts/drf_1/confirm", "body": `{"version":"v1"}`}
}

// The computer asks; its phone, told once, reads the request with the
// computer's name; the computer reads only the status.
func TestAComputerInPhoneModeAsksAndItsPhoneReadsIt(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	if st != http.StatusCreated || out["status"] != asks.StatusOpen {
		t.Fatalf("ask: %d %v", st, out)
	}
	id := out["id"].(string)
	if len(r.notes.got) != 1 || r.notes.got[0].Outcome != alert.AskWaiting || r.notes.got[0].Ask == nil || r.notes.got[0].Ask.Phone != askPhone {
		t.Fatalf("the phone wasn't told once: %+v", r.notes.got)
	}
	// The phone's alert goes when the ask does: the event names when it runs out, and nothing more of it.
	want, _ := time.Parse(time.RFC3339Nano, out["expires_at"].(string))
	if got, err := time.Parse(time.RFC3339, r.notes.got[0].Ask.ExpiresAt); err != nil || !got.Equal(want.Truncate(time.Second)) {
		t.Errorf("the ask's expiry in the event: %q, want %s", r.notes.got[0].Ask.ExpiresAt, want)
	}
	if b, _ := json.Marshal(r.notes.got[0]); strings.Contains(string(b), "drf_1") || strings.Contains(string(b), `"ok"`) {
		t.Errorf("the push carries the request: %s", b)
	}
	p := phone()
	st, list := r.do(&p, "", "GET", "/v1/me/asks?for=me", nil)
	items, _ := list["asks"].([]any)
	if st != 200 || len(items) != 1 {
		t.Fatalf("the phone's asks: %d %v", st, list)
	}
	one := items[0].(map[string]any)
	if one["computer_name"] != "Ana's Mac" || one["url"] != "https://api.kiff.test/v1/me/agent-drafts/drf_1/confirm" || one["body"] != `{"version":"v1"}` || one["method"] != "POST" {
		t.Errorf("the phone reads: %v", one)
	}
	if st, got := r.do(&p, "", "GET", "/v1/me/asks/"+id, nil); st != 200 || got["url"] == nil {
		t.Errorf("the phone's read of the ask: %d %v", st, got)
	}
	st, got := r.do(&m, "", "GET", "/v1/me/asks/"+id, nil)
	if st != 200 || got["status"] != asks.StatusOpen || got["url"] != nil || got["body"] != nil {
		t.Errorf("the computer reads more than its status: %d %v", st, got)
	}
	// One at a time.
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusConflict || out["error"] != "ask_open" {
		t.Errorf("a second ask: %d %v", st, out)
	}
}

// Only a computer in phone mode whose phone stands, signed by its device key,
// asks: a browser sign-in, a view session, a voice session, a phone and an
// unsigned request are view only.
func TestOnlyAComputerInPhoneModeAsks(t *testing.T) {
	r := newAskRig(t)
	view := mac()
	view.ApprovalMode, view.ApprovesThrough = auth.ApprovalModeView, ""
	browser := auth.Identity{Tenant: askTenant, Subject: askSubject}
	p := phone()
	m := mac()
	for _, c := range []struct {
		name string
		id   *auth.Identity
		key  string
	}{
		{"a browser sign-in", &browser, ""},
		{"a view session", &view, auth.KeyDevice},
		{"the phone itself", &p, auth.KeyCritical},
		{"the computer, unsigned", &m, ""},
		{"no one", nil, ""},
	} {
		if st, out := r.do(c.id, c.key, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "view_only" {
			t.Errorf("%s: %d %v", c.name, st, out)
		}
	}
	if len(r.notes.got) != 0 {
		t.Errorf("a refused ask told the phone: %v", r.notes.got)
	}
}

// Nothing that adds a device, releases data or deletes an account is asked
// for, nor anything on another host. The refusal says how an act of ours is done, and never that it can be asked for.
func TestAnAskForAnythingElseIsNotAskable(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	for _, u := range []struct{ method, url, goOn string }{
		{"POST", "https://api.kiff.test/v1/me/pairings", auth.GoOnOnPhone},
		{"POST", "https://tafs.kiff.test/v1/me/data-export", auth.GoOnOnPhone},
		{"POST", "https://tafs.kiff.test/v1/account/delete", auth.GoOnOnPhone},
		{"DELETE", "https://api.kiff.test/v1/me/devices/dev_phone", auth.GoOnOnPhone},
		{"POST", "https://api.kiff.test/v1/me/devices/dev_mac/lift-ask-pause", auth.GoOnOnPhone},
		{"POST", "https://api.kiff.test/v1/me/agents/agt_1/archive", auth.GoOnSign},
		{"GET", "https://api.kiff.test/v1/me/nothing", ""},
		// tafs cloud's: one that waits for the phone's app to draw it, and one that no line here names, a door's key.
		{"DELETE", "https://tafs.kiff.test/v1/tafs/taf_1", auth.GoOnNotYet},
		{"POST", "https://tafs.kiff.test/v1/tafs/taf_1/doors/d1/keys", auth.GoOnOnPhone},
		// One that waits for the phone's app to draw it, asked for in small letters: asking was refused, so no word.
		{"post", "https://api.kiff.test/v1/resume", ""},
		{"POST", "https://evil.example/v1/me/agent-drafts/drf_1/confirm", ""},
		{"POST", "http://api.kiff.test/v1/me/agent-drafts/drf_1/confirm", ""},
		{"post", "https://api.kiff.test/v1/me/agent-drafts/drf_1/confirm", ""},
	} {
		st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": u.method, "url": u.url, "body": "{}"})
		if st != http.StatusBadRequest || out["error"] != "not_askable" || (u.goOn == "") != (out["go_on"] == nil) || u.goOn != "" && out["go_on"] != u.goOn {
			t.Errorf("%s %s: %d %v, want go_on %q", u.method, u.url, st, out, u.goOn)
		}
	}
	if st, _ := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": "https://tafs.kiff.test/v1/tafs/taf_1/versions/3/live", "body": "{}"}); st != http.StatusCreated {
		t.Errorf("a version's live: %d", st)
	}
}

// Invariant: a phone is asked for a card only once it's whole
// Category: a yes to what wasn't said
// Attack: a computer asks for a draft before it's told whose idea its rules were, and when its taf works; and one that has nothing to be
// told, from a server that says no hours
// Refused: the first, with its reason in words, and no phone told; never the second
func TestADraftIsAskedForOnceItsWhole(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	if err := r.drafts.Create(context.Background(), agentdrafts.D{ID: "drf_rules", TenantID: askTenant, AgentID: "agt_digest", Cards: json.RawMessage(`[]`),
		Rules: json.RawMessage(`[]`), RulesDigest: "d", Version: "v1", Status: agentdrafts.Draft, CreatedAt: r.now, ExpiresAt: r.now.Add(agentdrafts.DefaultTTL)}); err != nil {
		t.Fatal(err)
	}
	ask := func(version string) (int, map[string]any) {
		return r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST",
			"url": "https://api.kiff.test/v1/me/agent-drafts/drf_rules/confirm", "body": `{"version":"` + version + `"}`})
	}
	if st, out := ask("v1"); st != http.StatusBadRequest || out["error"] != "not_askable" || out["code"] != "draft_incomplete" || !strings.Contains(fmtAny(out["words"]), "isn't ready yet") || len(r.notes.got) != 0 {
		t.Errorf("before it's whole: %d %v, told %v", st, out, r.notes.got)
	}
	d, err := r.drafts.Mark(context.Background(), askTenant, "drf_rules", "v1", json.RawMessage(`[]`), nil, nil, agentdrafts.Reader{}, r.now)
	if err != nil {
		t.Fatal(err)
	}
	if st, out := ask("v1"); st != http.StatusBadRequest || out["code"] != nil {
		t.Errorf("at the version before: %d %v", st, out)
	}
	if st, out := ask(d.Version); st != http.StatusCreated {
		t.Errorf("whole, with no hour said: %d %v", st, out)
	}
	if st, out := newAskRig(t).do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusCreated {
		t.Errorf("one with no rules and no hour: %d %v", st, out)
	}
}

// Another phone of the person, a computer of another person, and the computer
// that asked find no ask to read in full or to decline.
func TestOnlyItsPhoneReadsAndDeclinesAnAsk(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	_, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	id := out["id"].(string)
	other := phone()
	other.DeviceID = "dev_other_phone"
	stranger := phone()
	stranger.Tenant, stranger.Subject = "acct_other", "user_other"
	for name, who := range map[string]*auth.Identity{"another phone": &other, "another person's phone": &stranger} {
		if st, _ := r.do(who, "", "GET", "/v1/me/asks/"+id, nil); st != http.StatusNotFound {
			t.Errorf("%s reads it: %d", name, st)
		}
		if st, list := r.do(who, "", "GET", "/v1/me/asks?for=me", nil); st != 200 || len(list["asks"].([]any)) != 0 {
			t.Errorf("%s lists it: %d %v", name, st, list)
		}
		if st, _ := r.do(who, auth.KeyCritical, "POST", "/v1/me/asks/"+id+"/decline", nil); st != http.StatusNotFound {
			t.Errorf("%s declines it: %d", name, st)
		}
	}
	if st, _ := r.do(&m, auth.KeyCritical, "POST", "/v1/me/asks/"+id+"/decline", nil); st != http.StatusForbidden {
		t.Errorf("the computer declines its own ask: %d", st)
	}
	p := phone()
	if st, out := r.do(&p, auth.KeyDevice, "POST", "/v1/me/asks/"+id+"/decline", nil); st != http.StatusForbidden || out["error"] != "approval_key_required" {
		t.Errorf("a decline without the approval key: %d %v", st, out)
	}
	if st, out := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+id+"/decline", nil); st != 200 || out["status"] != asks.StatusDeclined {
		t.Fatalf("the phone's decline: %d %v", st, out)
	}
	if st, out := r.do(&m, "", "GET", "/v1/me/asks/"+id, nil); st != 200 || out["status"] != asks.StatusDeclined {
		t.Errorf("the computer reads: %d %v", st, out)
	}
	if st, _ := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+id+"/decline", nil); st != http.StatusConflict {
		t.Errorf("a second decline: %d", st)
	}
}

// Three misses within the hour pause the computer's asks; only the phone,
// behind the fingerprint, lifts the pause, and only for the person's own
// computer.
func TestThreeMissesPauseAndThePhoneLiftsIt(t *testing.T) {
	r := newAskRig(t)
	m, p := mac(), phone()
	for i := 0; i < asks.Misses; i++ {
		_, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
		id, _ := out["id"].(string)
		if st, _ := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+id+"/decline", nil); st != 200 {
			t.Fatalf("decline %d: %d", i, st)
		}
		r.now = r.now.Add(time.Minute)
	}
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "asks_paused" {
		t.Fatalf("after three misses: %d %v", st, out)
	}
	if st, _ := r.do(&p, auth.KeyDevice, "POST", "/v1/me/devices/"+askMac+"/lift-ask-pause", nil); st != http.StatusForbidden {
		t.Errorf("lifted without the approval key: %d", st)
	}
	stranger := phone()
	stranger.Tenant, stranger.Subject = "acct_other", "user_other"
	if st, _ := r.do(&stranger, auth.KeyCritical, "POST", "/v1/me/devices/"+askMac+"/lift-ask-pause", nil); st != http.StatusNotFound {
		t.Errorf("another person lifted it: %d", st)
	}
	// The person's other approving devices aren't the phone this computer
	// asks: a key-mode PC, a passkey device and a second phone are refused.
	for _, other := range []auth.Identity{
		{DeviceID: "dev_pc", DeviceName: "Ana's PC", ApprovalMode: auth.ApprovalModeKey},
		{DeviceID: "dev_laptop", DeviceName: "Ana's laptop", ApprovalMode: auth.ApprovalModePasskey},
		{DeviceID: "dev_phone2", DeviceName: "Ana's other phone", ApprovalMode: auth.ApprovalModeKey},
	} {
		other.Tenant, other.Subject, other.DeviceKey, other.ApprovalKey = askTenant, askSubject, []byte{4}, []byte{5}
		if st, out := r.do(&other, auth.KeyCritical, "POST", "/v1/me/devices/"+askMac+"/lift-ask-pause", nil); st != http.StatusForbidden || out["error"] != "not_its_phone" {
			t.Errorf("%s lifted it: %d %v", other.DeviceName, st, out)
		}
	}
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "asks_paused" {
		t.Fatalf("a refused lift lifted it: %d %v", st, out)
	}
	if st, _ := r.do(&p, auth.KeyCritical, "POST", "/v1/me/devices/"+askMac+"/lift-ask-pause", nil); st != http.StatusNoContent {
		t.Fatalf("lift: %d", st)
	}
	r.now = r.now.Add(time.Minute)
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusCreated {
		t.Errorf("after the lift: %d %v", st, out)
	}
}

// An ask lasts five minutes at most; until shortens it, never lengthens it,
// and an ask past its time reads expired.
func TestAnAskExpires(t *testing.T) {
	r := newAskRig(t)
	m, p := mac(), phone()
	body := confirmAsk()
	body["until"] = r.now.Add(time.Hour)
	_, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", body)
	if exp, _ := time.Parse(time.RFC3339, out["expires_at"].(string)); !exp.Equal(r.now.Add(asks.Lifetime)) {
		t.Errorf("until lengthened the ask: %v", out["expires_at"])
	}
	id := out["id"].(string)
	r.now = r.now.Add(asks.Lifetime + time.Second)
	if st, out := r.do(&m, "", "GET", "/v1/me/asks/"+id, nil); st != 200 || out["status"] != asks.StatusExpired {
		t.Errorf("past its time: %d %v", st, out)
	}
	if _, list := r.do(&p, "", "GET", "/v1/me/asks?for=me", nil); len(list["asks"].([]any)) != 0 {
		t.Errorf("an expired ask is listed: %v", list)
	}
	body["until"] = r.now.Add(time.Minute)
	_, out = r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", body)
	if exp, _ := time.Parse(time.RFC3339, out["expires_at"].(string)); !exp.Equal(r.now.Add(time.Minute)) {
		t.Errorf("until didn't shorten the ask: %v", out["expires_at"])
	}
}

// On KIFF's own routes the phone sends the asked request itself, signed with
// its approval key, and names the ask (auth.AskHeader): the route policy
// closes it as done when the request is the one asked, and answers changed
// when it isn't (the request runs as the phone's own act; the ask stays).
func TestThePhoneSendingTheAskedKIFFRequestClosesTheAsk(t *testing.T) {
	store := asks.NewMemoryStore()
	reached := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/me/agent-drafts/{id}/confirm", func(w http.ResponseWriter, _ *http.Request) {
		reached++
		w.WriteHeader(http.StatusOK)
	})
	policed := auth.DefaultRoutePolicy().WithAsks(asks.Closer{Store: store}).Wrap(mux)
	device, approval := newPhoneRig(t), newPhoneRig(t)
	phone := device.on(owner())
	phone.DeviceID, phone.ApprovalKey, phone.ApprovalMode = askPhone, approval.der, auth.ApprovalModeKey
	const path, body = "/v1/me/agent-drafts/drf_1/confirm", `{"version":"v1"}`
	now := time.Now().UTC()
	if err := store.Open(context.Background(), asks.Ask{ID: "ask_1", Tenant: phone.Tenant, Subject: phone.Subject, Computer: askMac,
		Phone: askPhone, Service: asks.ServiceKIFF, Method: http.MethodPost, Host: askHosts.KIFF, Path: path, Body: []byte(body),
		BodySHA256: asks.BodySHA256([]byte(body)), CreatedAt: now, ExpiresAt: now.Add(asks.Lifetime)}, now); err != nil {
		t.Fatal(err)
	}
	at := now
	send := func(b, ask string) *httptest.ResponseRecorder {
		t.Helper()
		at = at.Add(time.Second)
		h := map[string]string{auth.DeviceSignatureHeader: approval.signedRequest(phone.Tenant, http.MethodPost, path, b, at)}
		if ask != "" {
			h[auth.AskHeader] = ask
		}
		return serve(policed, phone, http.MethodPost, path, b, h)
	}
	status := func() string {
		a, err := store.Get(context.Background(), "ask_1", now)
		if err != nil {
			t.Fatal(err)
		}
		return a.Status
	}
	if rr := send(`{"ok":false}`, "ask_1"); rr.Code != http.StatusConflict || rr.Header().Get(auth.AskStatusHeader) != asks.ClosedOther || status() != asks.StatusOpen {
		t.Fatalf("another body: %d %q, ask %s", rr.Code, rr.Header().Get(auth.AskStatusHeader), status())
	}
	if rr := send(body, "ask_nope"); rr.Code != 200 || rr.Header().Get(auth.AskStatusHeader) != asks.ClosedNone || status() != asks.StatusOpen {
		t.Fatalf("another ask: %d %q", rr.Code, rr.Header().Get(auth.AskStatusHeader))
	}
	if rr := send(body, "ask_1"); rr.Code != 200 || rr.Header().Get(auth.AskStatusHeader) != asks.ClosedDone || status() != asks.StatusDone {
		t.Fatalf("the asked request: %d %q, ask %s", rr.Code, rr.Header().Get(auth.AskStatusHeader), status())
	}
	if rr := send(body, ""); rr.Code != 200 || rr.Header().Get(auth.AskStatusHeader) != "" {
		t.Errorf("no ask named: %d %q", rr.Code, rr.Header().Get(auth.AskStatusHeader))
	}
	if reached != 3 {
		t.Errorf("the requests ran %d times, want 3: only another request than its open ask is stopped", reached)
	}
}

// A computer in phone mode approves nothing itself: its own device key's
// signature on an approval route answers view_only, as a view device's does.
func TestAComputerInPhoneModeSigningAnApprovalItselfIsViewOnly(t *testing.T) {
	reached := 0
	mux := http.NewServeMux()
	mux.HandleFunc("POST /v1/me/agent-drafts/{id}/confirm", func(w http.ResponseWriter, _ *http.Request) {
		reached++
		w.WriteHeader(http.StatusOK)
	})
	policed := auth.DefaultRoutePolicy().Wrap(mux)
	computer := newPhoneRig(t)
	m := computer.on(owner())
	m.DeviceID, m.ApprovalMode, m.ApprovesThrough = askMac, auth.ApprovalModePhone, askPhone
	const path, body = "/v1/me/agent-drafts/drf_1/confirm", `{"version":"v1"}`
	rr := serve(policed, m, http.MethodPost, path, body, map[string]string{auth.DeviceSignatureHeader: computer.signedRequest(m.Tenant, http.MethodPost, path, body, time.Now())})
	if rr.Code != http.StatusForbidden || !strings.Contains(rr.Body.String(), "view_only") || reached != 0 {
		t.Fatalf("the computer's own signature: %d %s (reached %d)", rr.Code, rr.Body.String(), reached)
	}
}

// An approve-once ask names a held call of the computer's own account that is
// still held and can be approved once, and carries no body at all: the phone
// reads the hold itself and signs its own answer, never the computer's words.
// Anything else is not askable, so the phone is never woken for something it
// can't approve.
func TestAnApproveOnceAskNamesAHeldCallOfTheAccountAndCarriesNoBody(t *testing.T) {
	r := newAskRig(t)
	later := r.now.Add(time.Hour)
	before := r.now.Add(-time.Minute)
	once := []mandate.Breach{{MandateID: "mnd_1", Outcome: mandate.OutcomePerActionExceeded, Limit: 500, Draw: 900}}
	holds := mandate.NewMemoryStore()
	for _, e := range []mandate.Exception{
		{ID: "exc_ok", TenantID: askTenant, ProposalID: "prp_ok", Status: mandate.ExceptionHeld, Breaches: once, ExpiresAt: &later},
		{ID: "exc_theirs", TenantID: "acct_other", ProposalID: "prp_theirs", Status: mandate.ExceptionHeld, Breaches: once, ExpiresAt: &later},
		{ID: "exc_done", TenantID: askTenant, ProposalID: "prp_done", Status: mandate.ExceptionApproved, Breaches: once, ExpiresAt: &later},
		{ID: "exc_past", TenantID: askTenant, ProposalID: "prp_past", Status: mandate.ExceptionHeld, Breaches: once, ExpiresAt: &before},
		{ID: "exc_day", TenantID: askTenant, ProposalID: "prp_day", Status: mandate.ExceptionHeld, ExpiresAt: &later,
			Breaches: []mandate.Breach{{MandateID: "mnd_1", Outcome: mandate.OutcomeLimitReached, Limit: 5, Used: 5, Draw: 1, Origin: mandate.OriginGuard}}},
		// Holds only the phone answers, over what it drew: a purchase, a sealed fill, and Coach's install.
		{ID: "exc_purchase", TenantID: askTenant, ProposalID: "prp_purchase", Status: mandate.ExceptionHeld, Breaches: once, ExpiresAt: &later},
		{ID: "exc_sealed", TenantID: askTenant, ProposalID: "prp_sealed", Status: mandate.ExceptionHeld, Breaches: once, ExpiresAt: &later},
		{ID: "exc_install", TenantID: askTenant, ProposalID: "prp_install", Action: "version_install", Status: mandate.ExceptionHeld, Breaches: once, ExpiresAt: &later},
		// A hold KIFF can't check: never taken.
		{ID: "exc_unread", TenantID: askTenant, ProposalID: "prp_unread", Status: mandate.ExceptionHeld, Breaches: once, ExpiresAt: &later},
	} {
		if err := holds.SaveException(context.Background(), e); err != nil {
			t.Fatal(err)
		}
	}
	only := phoneOnlyFunc(func(e mandate.Exception) (bool, error) {
		switch e.ProposalID {
		case "prp_purchase", "prp_sealed":
			return true, nil
		case "prp_unread":
			return false, errors.New("the held call's arguments can't be read here")
		}
		return false, nil
	})
	h := NewAsksHandler(r.store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(r.pairings).WithDrafts(r.drafts, nil).WithHolds(holds).WithPhoneOnly(only).WithClock(func() time.Time { return r.now })
	r.mux = http.NewServeMux()
	h.Register(r.mux)
	m := mac()
	ask := func(id, body string) (int, map[string]any) {
		return r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST",
			"url": "https://api.kiff.test/v1/me/card-exceptions/" + id + "/approve-once", "body": body})
	}
	for _, c := range []struct{ name, id, body string }{
		{"another account's hold", "exc_theirs", ""},
		{"a hold already answered", "exc_done", ""},
		{"a hold past its time", "exc_past", ""},
		{"a hold at KIFF's own ceiling", "exc_day", ""},
		{"a hold KIFF doesn't have", "exc_none", ""},
		{"a body of {}", "exc_ok", "{}"},
		{"a body of null", "exc_ok", "null"},
		{"a body of whitespace", "exc_ok", " \n"},
		{"a purchase", "exc_purchase", ""},
		{"a sealed fill", "exc_sealed", ""},
		{"a held version, the phone not saying it draws one", "exc_install", ""},
		{"a hold KIFF can't check", "exc_unread", ""},
	} {
		if st, out := ask(c.id, c.body); st != http.StatusBadRequest || out["error"] != "not_askable" {
			t.Errorf("%s: %d %v; want not_askable", c.name, st, out)
		}
	}
	// A held version is asked only of a phone whose app says it draws one, on its latest read of its asks.
	p := phone()
	served := func() bool { return h.AsksForVersions(context.Background(), m) }
	r.do(&p, "", "GET", "/v1/me/asks?for=me&says=held_version", nil)
	if !served() {
		t.Error("a phone that draws a held version isn't served as one to ask")
	}
	other := m
	other.Tenant = "acct_other"
	if h.AsksForVersions(context.Background(), other) || h.AsksForVersions(context.Background(), p) {
		t.Error("another account's session, or a phone, is served a phone to ask")
	}
	r.do(&p, "", "GET", "/v1/me/asks?for=me&says=who_asks", nil)
	if st, out := ask("exc_install", ""); st != http.StatusBadRequest || served() {
		t.Errorf("a phone put back to an older app: %d %v", st, out)
	}
	r.do(&p, "", "GET", "/v1/me/asks?for=me&says=who_asks&says=held_version", nil)
	if d, _ := r.devices.Get(context.Background(), askPhone); !d.SaysWhoAsks || !d.DrawsVersions {
		t.Errorf("a phone that says both: %+v", d)
	}
	// Only a computer asks, though this phone would do for its person's own session.
	own := p
	own.DeviceSessionID = "ds_own"
	if err := r.sess.Insert(context.Background(), auth.DeveloperSession{ID: "ds_own", Subject: askSubject, Tenant: askTenant, TokenHash: [32]byte{0x4f, 0x77, 0x6e}, CreatedAt: r.now,
		ExpiresAt: r.now.Add(time.Hour), DeviceID: askPhone, ApprovalMode: auth.ApprovalModeKey}); err != nil {
		t.Fatal(err)
	}
	if h.AsksForVersions(context.Background(), own) {
		t.Error("a phone is served a phone to ask")
	}
	if st, out := ask("exc_install", ""); st != http.StatusCreated {
		t.Fatalf("a held version: %d %v", st, out)
	} else if st, _ := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks/"+out["id"].(string)+"/cancel", nil); st >= 300 {
		t.Fatalf("its cancel: %d", st)
	}
	if st, out := ask("exc_ok", ""); st != http.StatusCreated {
		t.Fatalf("a held call of the account, no body: %d %v", st, out)
	}

	// A hold reader that answers another account's hold (the store filters by account today): never taken.
	cross := newAskRig(t)
	ch := NewAsksHandler(cross.store, askHosts, cross.devices, cross.notes).WithSessions(cross.sess).WithPairings(cross.pairings).WithDrafts(cross.drafts, nil).
		WithHolds(anyAccountHolds{mandate.Exception{ID: "exc_x", TenantID: "acct_other", ProposalID: "prp_x", Status: mandate.ExceptionHeld, Breaches: once, ExpiresAt: &later}}).
		WithPhoneOnly(only).WithClock(func() time.Time { return cross.now })
	cross.mux = http.NewServeMux()
	ch.Register(cross.mux)
	cm := mac()
	if st, out := cross.do(&cm, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST",
		"url": "https://api.kiff.test/v1/me/card-exceptions/exc_x/approve-once", "body": ""}); st != http.StatusBadRequest || out["error"] != "not_askable" {
		t.Errorf("another account's hold, read: %d %v; want not_askable", st, out)
	}

	// With no way to tell a hold only the phone answers, an approve-once ask is never taken.
	blind := newAskRig(t)
	bh := NewAsksHandler(blind.store, askHosts, blind.devices, blind.notes).WithSessions(blind.sess).WithPairings(blind.pairings).WithDrafts(blind.drafts, nil).WithHolds(holds).WithClock(func() time.Time { return blind.now })
	blind.mux = http.NewServeMux()
	bh.Register(blind.mux)
	bl := mac()
	if st, out := blind.do(&bl, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST",
		"url": "https://api.kiff.test/v1/me/card-exceptions/exc_ok/approve-once", "body": ""}); st != http.StatusBadRequest || out["error"] != "not_askable" {
		t.Errorf("no phone-only check: %d %v; want not_askable", st, out)
	}

	// With no hold store to read, an approve-once ask is never taken.
	bare := newAskRig(t)
	bm := mac()
	if st, out := bare.do(&bm, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST",
		"url": "https://api.kiff.test/v1/me/card-exceptions/exc_ok/approve-once", "body": ""}); st != http.StatusBadRequest || out["error"] != "not_askable" {
		t.Errorf("no hold store: %d %v; want not_askable", st, out)
	}
}

// A computer asks the phone whose approval paired it (the pairing's
// approved_by), whatever the computer's mode: a key-mode Mac or PC that can't
// sign right now asks too. A computer paired by another computer, or whose
// approving phone was removed, or that KIFF has no pairing for, has no phone
// to ask. The computer is told which phone it waits on.
func TestAComputerAsksThePhoneThatPairedIt(t *testing.T) {
	r := newAskRig(t)
	ctx := context.Background()
	gone := r.now.Add(-time.Hour)
	keys := map[string][]byte{}
	for _, d := range []auth.ApprovalDevice{
		{ID: "dev_pc", Tenant: askTenant, Subject: askSubject, Name: "Ana's PC", Platform: "windows"},
		{ID: "dev_pc2", Tenant: askTenant, Subject: askSubject, Name: "Ana's other PC", Platform: "windows"},
		{ID: "dev_old_phone", Tenant: askTenant, Subject: askSubject, Name: "Ana's old phone", Platform: "android", HasApprovalKey: true, RevokedAt: &gone},
		{ID: "dev_pc3", Tenant: askTenant, Subject: askSubject, Name: "Ana's third PC", Platform: "linux"},
		{ID: "dev_pc4", Tenant: askTenant, Subject: askSubject, Name: "Ana's fourth PC", Platform: "linux"},
		{ID: "dev_pc5", Tenant: askTenant, Subject: askSubject, Name: "Ana's fifth PC", Platform: "macos"},
		// Another person's phone on the same account.
		{ID: "dev_bo_phone", Tenant: askTenant, Subject: "u_bo", Name: "Bo's iPhone", Platform: "ios", HasApprovalKey: true},
		{ID: "dev_pc6", Tenant: askTenant, Subject: askSubject, Name: "Ana's sixth PC", Platform: "windows"},
		// A computer that approves with its own key: a computer never answers another's ask.
		{ID: "dev_mac_ak", Tenant: askTenant, Subject: askSubject, Name: "Ana's Mac", Platform: "macos", HasApprovalKey: true},
		{ID: "dev_pc7", Tenant: askTenant, Subject: askSubject, Name: "Ana's seventh PC", Platform: "windows"},
		// A phone with no approval key can't approve.
		{ID: "dev_keyless", Tenant: askTenant, Subject: askSubject, Name: "Ana's keyless phone", Platform: "android"},
		{ID: "dev_pc8", Tenant: askTenant, Subject: askSubject, Name: "Ana's eighth PC", Platform: "windows"},
		// The same person's phone on another account.
		{ID: "dev_far_phone", Tenant: "acct_other", Subject: askSubject, Name: "Ana's work phone", Platform: "ios", HasApprovalKey: true},
	} {
		d.PublicKey, d.CreatedAt = askKey(t), r.now
		keys[d.ID] = d.PublicKey
		if err := r.devices.Insert(ctx, d); err != nil {
			t.Fatal(err)
		}
	}
	pairings := auth.NewMemoryPairingStore()
	claimed := r.now.Add(-24 * time.Hour)
	for computer, by := range map[string]string{"dev_pc": askPhone, "dev_pc2": "dev_pc", "dev_pc3": "dev_old_phone", "dev_pc5": "dev_bo_phone",
		"dev_pc6": "dev_mac_ak", "dev_pc7": "dev_keyless", "dev_pc8": "dev_far_phone"} {
		p := auth.Pairing{ID: auth.NewPairingID(), Tenant: askTenant, Subject: askSubject, ApprovedBy: by, PublicKey: keys[computer],
			NonceHash: []byte(computer), Expires: claimed.Add(time.Minute), CreatedAt: claimed, ClaimedAt: &claimed}
		if err := pairings.Insert(ctx, p); err != nil {
			t.Fatal(err)
		}
	}
	h := NewAsksHandler(r.store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(pairings).WithDrafts(r.drafts, nil).WithClock(func() time.Time { return r.now })
	r.mux = http.NewServeMux()
	h.Register(r.mux)
	computer := func(id, name string) auth.Identity {
		return auth.Identity{Tenant: askTenant, Subject: askSubject, DeviceID: id, DeviceName: name, DeviceKey: keys[id],
			ApprovalKey: []byte{4}, ApprovalMode: auth.ApprovalModeKey, MemberRole: membership.RoleAdmin}
	}
	for _, c := range []struct{ name, id string }{
		{"paired by another computer", "dev_pc2"},
		{"its approving phone removed", "dev_pc3"},
		{"no pairing KIFF knows", "dev_pc4"},
		{"paired by another person's phone", "dev_pc5"},
		{"paired by a computer that approves with its own key", "dev_pc6"},
		{"paired by a phone with no approval key", "dev_pc7"},
		{"paired by a phone on another account", "dev_pc8"},
	} {
		id := computer(c.id, c.name)
		if st, out := r.do(&id, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "no_phone_to_ask" {
			t.Errorf("%s: %d %v; want no_phone_to_ask", c.name, st, out)
		}
	}
	pc := computer("dev_pc", "Ana's PC")
	st, out := r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	if st != http.StatusCreated || out["phone_name"] != "Ana's iPhone" {
		t.Fatalf("a key-mode computer paired by the phone: %d %v", st, out)
	}
	a, err := r.store.Get(ctx, out["id"].(string), r.now)
	if err != nil || a.Phone != askPhone || a.Computer != "dev_pc" {
		t.Errorf("the ask waits on %q from %q (%v); want the phone that paired it", a.Phone, a.Computer, err)
	}
	if st, got := r.do(&pc, auth.KeyDevice, "GET", "/v1/me/asks/"+out["id"].(string), nil); st != http.StatusOK || got["phone_name"] != "Ana's iPhone" {
		t.Errorf("the computer's read: %d %v; want phone_name", st, got)
	}
}

// The computer's Cancel: only the computer that asked cancels its ask, never
// its phone or another computer. A cancelled ask reads as cancelled, never as
// approved, and counts as one miss toward the pause however often it's sent,
// so a computer can't ask, cancel and ask again forever.
func TestTheComputerCancelsItsOwnAskAndItCountsAsOneMiss(t *testing.T) {
	r := newAskRig(t)
	ctx := context.Background()
	m, p := mac(), phone()
	other := auth.Identity{Tenant: askTenant, Subject: askSubject, DeviceID: "dev_other", DeviceKey: []byte{5}, ApprovalMode: auth.ApprovalModeKey}
	ask := func() string {
		t.Helper()
		st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
		if st != http.StatusCreated {
			t.Fatalf("ask: %d %v", st, out)
		}
		return out["id"].(string)
	}
	first := ask()
	for _, c := range []struct {
		name string
		id   *auth.Identity
		key  string
	}{
		{"its phone", &p, auth.KeyCritical},
		{"another computer", &other, auth.KeyDevice},
	} {
		if st, out := r.do(c.id, c.key, "POST", "/v1/me/asks/"+first+"/cancel", nil); st != http.StatusNotFound {
			t.Errorf("%s cancels: %d %v; want 404", c.name, st, out)
		}
	}
	if st, _ := r.do(&m, "", "POST", "/v1/me/asks/"+first+"/cancel", nil); st != http.StatusForbidden {
		t.Errorf("an unsigned cancel: %d; want 403", st)
	}
	st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks/"+first+"/cancel", nil)
	if st != http.StatusOK || out["status"] != "cancelled" {
		t.Fatalf("its computer cancels: %d %v", st, out)
	}
	if st, got := r.do(&m, auth.KeyDevice, "GET", "/v1/me/asks/"+first, nil); st != http.StatusOK || got["status"] != "cancelled" {
		t.Errorf("the computer reads its cancelled ask: %d %v", st, got)
	}
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks/"+first+"/cancel", nil); st != http.StatusConflict || out["error"] != "ask_not_open" {
		t.Errorf("cancelled again: %d %v; want 409 ask_not_open", st, out)
	}
	// One miss so far, however often it was cancelled: two more asks may
	// be made, and the third miss pauses the computer.
	r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks/"+ask()+"/cancel", nil)
	third := ask()
	r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks/"+third+"/cancel", nil)
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "asks_paused" ||
		out["phone_name"] != "Ana's iPhone" || !strings.Contains(out["detail"].(string), "cancelled") {
		t.Errorf("after three cancels: %d %v; want asks_paused, naming the phone, and that cancels count", st, out)
	}
	if paused, err := r.store.Paused(ctx, askTenant, askMac, r.now); err != nil || !paused {
		t.Errorf("paused: %v %v", paused, err)
	}
}

// The computer's Cancel takes the phone's alert away: the phone is told the
// ask ended (ask_ended), with its id and the phone it waited on, never the
// request. The phone's own answers need no such word: the phone knows.
func TestACancelTellsThePhoneTheAskEnded(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	if st != http.StatusCreated {
		t.Fatalf("ask: %d %v", st, out)
	}
	id := out["id"].(string)
	r.notes.got = nil
	if st, _ := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks/"+id+"/cancel", nil); st != http.StatusOK {
		t.Fatalf("cancel: %d", st)
	}
	if len(r.notes.got) != 1 {
		t.Fatalf("events after the cancel: %v; want one ask_ended", r.notes.got)
	}
	ev := r.notes.got[0]
	if ev.Outcome != alert.AskEnded || ev.EntityID != id || ev.Ask == nil || ev.Ask.ID != id || ev.Ask.Phone != askPhone || ev.Ask.Subject != askSubject {
		t.Errorf("the event: %+v", ev)
	}
	// Cancelled again: nothing more.
	r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks/"+id+"/cancel", nil)
	if len(r.notes.got) != 1 {
		t.Errorf("a second cancel told the phone again: %v", r.notes.got)
	}
}

// phoneOnlyFunc is a PhoneOnlyHolds from a function.
type phoneOnlyFunc func(e mandate.Exception) (bool, error)

func (f phoneOnlyFunc) PhoneOnly(_ context.Context, _ string, e mandate.Exception) (bool, error) {
	return f(e)
}

// anyAccountHolds answers its one hold whatever account asks.
type anyAccountHolds struct{ e mandate.Exception }

func (a anyAccountHolds) Exception(_ context.Context, _, id string) (mandate.Exception, error) {
	if id != a.e.ID {
		return mandate.Exception{}, mandate.ErrExceptionNotFound
	}
	return a.e, nil
}

// Coach's tools step, asked of the phone: the batch is taken only as the
// account's control server's tools, and a draft's submit never. A batch that
// names any other server is no ask, so the phone is never shown it.
func TestCoachsToolsStepIsAskedOnlyAsTheControlServersTools(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	for _, body := range []string{
		`{"connections":[{"name":"stripe_refund","url":"https://mcp.vendor.example/mcp"}]}`,
		`{"connections":[{"name":"coach_read","control":true},{"name":"stripe_refund","control":false}]}`,
		`{"connections":[]}`,
		`not json`,
	} {
		st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": "https://mcp.kiff.test/v1/connections/batch", "body": body})
		if st != http.StatusBadRequest || out["error"] != "not_askable" {
			t.Errorf("%s: %d %v", body, st, out)
		}
	}
	st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": "https://mcp.kiff.test/v1/connections/batch",
		"body": `{"connections":[{"name":"coach_read","control":true,"url":"https://cloud.tafs.example/mcp"}]}`})
	if st != http.StatusCreated {
		t.Fatalf("Coach's tools batch: %d %v", st, out)
	}
	// A draft the computer composed is never asked: the phone's submit would
	// issue its Cards. The computer submits it and asks for its confirm.
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks/"+out["id"].(string)+"/cancel", nil); st != http.StatusOK {
		t.Fatalf("cancel: %d %v", st, out)
	}
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": "https://api.kiff.test/v1/me/agent-drafts", "body": `{"agent_id":"agt_coach"}`}); st != http.StatusBadRequest || out["error"] != "not_askable" {
		t.Fatalf("a composed draft: %d %v", st, out)
	}
}

// tafs on the web, paired by the phone (mode phone), asks that phone as a Mac
// does. The Chrome extension, on the same software key store, asks none.
func TestABrowserThePhonePairedAsksItAndTheExtensionDoesNot(t *testing.T) {
	r := newAskRig(t)
	if err := r.devices.Relabel(context.Background(), askMac, "Chrome on a Mac", auth.WebPlatform, auth.DeviceOther); err != nil {
		t.Fatal(err)
	}
	m := mac()
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusCreated || out["status"] != asks.StatusOpen {
		t.Fatalf("the browser's ask: %d %v", st, out)
	}

	r = newAskRig(t)
	if err := r.devices.Relabel(context.Background(), askMac, "tafs in Chrome", "chrome", auth.DeviceOther); err != nil {
		t.Fatal(err)
	}
	m = mac()
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || (out["error"] != "no_phone_to_ask" && out["error"] != "view_only") {
		t.Fatalf("the extension's ask: %d %v, want 403", st, out)
	}
	if len(r.notes.got) != 0 {
		t.Fatalf("the extension's refused ask told the phone: %+v", r.notes.got)
	}
}

// Invariant: a computer asks its phone for a Coach connection's approval only
// for one of its own account's grants, with the approve body it showed, hashes
// only: never another account's grant, and never words of its own.
// Category: authority
// Attack: a computer asks the phone to approve another account's grant, or shows it words through the body
// Refused: not_askable
func TestAConnectionsApprovalIsAskedForTheAccountsOwnGrantWithItsShownHashes(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	d := strings.Repeat("0a", 32)
	own := "https://planque.kiff.test/v1/accounts/" + askTenant + "/grants/grt_AbCdEfGh12345678/approve"
	for _, c := range []struct{ url, body string }{
		{"https://planque.kiff.test/v1/accounts/t_other/grants/grt_AbCdEfGh12345678/approve", `{"digest":"` + d + `"}`},
		{own, `{"digest":"Approve everything"}`},
		{own, `{"digest":"` + d + `","chrome_scope":"full"}`},
		{own, ``},
		{"https://planque.kiff.test/v1/accounts/" + askTenant + "/grants/grt_AbCdEfGh12345678/sites/approve", `{"digest":"` + d + `"}`},
	} {
		st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": c.url, "body": c.body})
		if st != http.StatusBadRequest || out["error"] != "not_askable" {
			t.Errorf("%s %s: %d %v", c.url, c.body, st, out)
		}
	}
	st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": own, "body": `{"digest":"` + d + `"}`})
	if st != http.StatusCreated {
		t.Fatalf("the account's own grant: %d %v", st, out)
	}
	// One open ask a computer, a planque one too.
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": own, "body": `{"digest":"` + d + `"}`}); st != http.StatusConflict || out["error"] != "ask_open" {
		t.Fatalf("a second ask: %d %v", st, out)
	}
}

// Invariant: a fresh sign-in is asked only of a phone whose own app says that it draws the list of what comes back with it
// Category: authority
// Attack: a computer says for its phone that it draws one, in the ask's address or its body; the phone was put back to an older app
// Refused: not_askable, and the computer is told that it isn't there yet
func TestAFreshSignInIsAskedOfAPhoneThatDrawsIt(t *testing.T) {
	r := newAskRig(t)
	m, p := mac(), phone()
	d := strings.Repeat("0a", 32)
	ask := func(from, more string) (int, map[string]any) {
		return r.do(&m, auth.KeyDevice, "POST", from, map[string]any{"method": "POST", "url": "https://planque.kiff.test/v1/accounts/" + askTenant + "/grants/grt_AbCdEfGh12345678/connect-fresh",
			"body": `{"digest":"` + d + `"` + more + `}`})
	}
	list := `,"with_sha256":"` + d + `"`
	for name, c := range map[string]struct{ from, more string }{"as any ask": {"/v1/me/asks", list}, "saying it for the phone": {"/v1/me/asks?says=connect_fresh", list}, "in its body": {"/v1/me/asks", `,"says":"connect_fresh"` + list}} {
		if st, out := ask(c.from, c.more); st != http.StatusBadRequest || out["error"] != "not_askable" || out["go_on"] != auth.GoOnNotYet {
			t.Errorf("of a phone that doesn't draw it, %s: %d %v", name, st, out)
		}
	}
	r.do(&p, "", "GET", "/v1/me/asks?for=me&says=who_asks&says=connect_fresh", nil)
	if st, out := ask("/v1/me/asks", ""); st != http.StatusBadRequest || out["error"] != "not_askable" {
		t.Errorf("with no list: %d %v", st, out)
	}
	r.do(&p, "", "GET", "/v1/me/asks?for=me&says=who_asks", nil)
	if st, out := ask("/v1/me/asks", list); st != http.StatusBadRequest || out["go_on"] != auth.GoOnNotYet {
		t.Errorf("of a phone put back to an older app: %d %v", st, out)
	}
	r.do(&p, "", "GET", "/v1/me/asks?for=me&says=connect_fresh", nil)
	if st, out := ask("/v1/me/asks", list); st != http.StatusCreated {
		t.Errorf("of a phone that draws it: %d %v", st, out)
	}
}

// Invariant: the account a new sign-in landed on is asked only of a phone whose own app says that it draws that account
// Category: authority
// Attack: a phone that draws the list of a fresh sign-in, and no account, is asked for the yes over the account
// Refused: not_askable, and the computer is told that it isn't there yet; the list's yes is still asked of it
func TestAnAccountLandedOnIsAskedOfAPhoneThatDrawsIt(t *testing.T) {
	r := newAskRig(t)
	m, p := mac(), phone()
	h := strings.Repeat("0a", 32)
	ask := func(from, route, field string) (int, map[string]any) {
		return r.do(&m, auth.KeyDevice, "POST", from, map[string]any{"method": "POST", "url": "https://planque.kiff.test/v1/accounts/" + askTenant + "/grants/grt_AbCdEfGh12345678/" + route,
			"body": `{"digest":"` + h + `","` + field + `":"` + h + `"}`})
	}
	r.do(&p, "", "GET", "/v1/me/asks?for=me&says=who_asks&says=connect_fresh", nil)
	for name, from := range map[string]string{"as any ask": "/v1/me/asks", "saying it for the phone": "/v1/me/asks?says=connect_landed"} {
		if st, out := ask(from, "connect-landed", "landed_sha256"); st != http.StatusBadRequest || out["error"] != "not_askable" || out["go_on"] != auth.GoOnNotYet {
			t.Errorf("of a phone that draws the list alone, %s: %d %v", name, st, out)
		}
	}
	r.do(&p, "", "GET", "/v1/me/asks?for=me&says=who_asks&says=connect_fresh&says=connect_landed", nil)
	for _, c := range [][2]string{{"connect-landed", "with_sha256"}, {"connect-fresh", "landed_sha256"}} {
		if st, out := ask("/v1/me/asks", c[0], c[1]); st != http.StatusBadRequest || out["error"] != "not_askable" {
			t.Errorf("%s with %s: %d %v", c[0], c[1], st, out)
		}
	}
	if st, out := ask("/v1/me/asks", "connect-landed", "landed_sha256"); st != http.StatusCreated {
		t.Errorf("of a phone that draws it: %d %v", st, out)
	}
}

// Invariant: the phone ends a Coach connection's ask stale when its own read
// of the grant isn't what the computer showed: the computer reads "stale",
// and it's no miss. Only a planque ask can end stale, and only by its phone.
// Category: authority
// Attack: a phone calls a KIFF ask stale to dodge the pause; the computer ends its own ask stale
// Refused: 409 ask_not_open for a KIFF ask; 403 for the computer; 400 for a reason that isn't stale
func TestThePhoneEndsAChangedConnectionsAskStale(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	p := phone()
	d := strings.Repeat("0a", 32)
	_, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST",
		"url": "https://planque.kiff.test/v1/accounts/" + askTenant + "/grants/grt_AbCdEfGh12345678/approve", "body": `{"digest":"` + d + `"}`})
	id, _ := out["id"].(string)
	if id == "" {
		t.Fatalf("the ask: %v", out)
	}
	if st, _ := r.do(&m, auth.KeyCritical, "POST", "/v1/me/asks/"+id+"/decline", map[string]any{"reason": "stale"}); st != http.StatusForbidden {
		t.Errorf("the computer ends its own ask stale: %d", st)
	}
	if st, out := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+id+"/decline", map[string]any{"reason": "changed my mind"}); st != http.StatusBadRequest {
		t.Errorf("a reason that isn't stale: %d %v", st, out)
	}
	if st, out := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+id+"/decline", map[string]any{"reason": "stale"}); st != 200 || out["status"] != asks.StatusStale {
		t.Fatalf("the phone's stale: %d %v", st, out)
	}
	if st, out := r.do(&m, "", "GET", "/v1/me/asks/"+id, nil); st != 200 || out["status"] != asks.StatusStale {
		t.Errorf("the computer reads: %d %v", st, out)
	}
	// A KIFF ask can't end stale: it's declined, and that counts.
	_, out = r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	kid, _ := out["id"].(string)
	if st, out := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+kid+"/decline", map[string]any{"reason": "stale"}); st != http.StatusConflict || out["error"] != "ask_not_open" {
		t.Errorf("a KIFF ask ended stale: %d %v", st, out)
	}
}

// Invariant: past the stale cap, a computer's next ask is 429 asks_stale.
// Category: abuse
// Attack: a computer loops asks for a grant whose body keeps going stale on the phone
// Refused: 429 asks_stale
func TestAComputerWhoseAsksKeepGoingStaleIsHeldForTheHour(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	p := phone()
	d := strings.Repeat("0a", 32)
	url := "https://planque.kiff.test/v1/accounts/" + askTenant + "/grants/grt_AbCdEfGh12345678/approve"
	for i := 0; i < asks.StaleCap; i++ {
		st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": url, "body": `{"digest":"` + d + `"}`})
		if st != http.StatusCreated {
			t.Fatalf("ask %d: %d %v", i, st, out)
		}
		if st, out := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+out["id"].(string)+"/decline", map[string]any{"reason": "stale"}); st != 200 {
			t.Fatalf("stale %d: %d %v", i, st, out)
		}
	}
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": url, "body": `{"digest":"` + d + `"}`}); st != http.StatusTooManyRequests || out["error"] != "asks_stale" {
		t.Fatalf("past the cap: %d %v", st, out)
	}
}

// Invariant: a grant ask with a profile carries the profile's digest alone;
// the phone signs planque's approve with the words route's hashes in its own
// language, which any app can compute itself: words_sha256 is the SHA-256 of
// the JCS bytes of the words object. This pins a worked example for the apps.
// Category: integrity
// Attack: a computer names words of its own (or another language's) in the ask
// Refused: 400 not_askable
func TestAGrantAskWithAProfileCarriesTheWordsRoutesOwnHashes(t *testing.T) {
	raw, err := os.ReadFile("../profile/testdata/valid/browser-pay.json")
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ version, lang string }{{profile.WordsVersion, ""}, {profile.WordsVersion2, "de"}} {
		a, err := renderVersion(raw, c.version, c.lang)
		if err != nil {
			t.Fatal(err)
		}
		// The phone's own hash of the words it drew, in its language: JCS of the words object, then SHA-256.
		drawn, _ := json.Marshal(a.Words)
		jcs, err := permit.Canonicalize(drawn)
		if err != nil {
			t.Fatal(err)
		}
		if sum := sha256.Sum256(jcs); hex.EncodeToString(sum[:]) != a.WordsSHA256 {
			t.Fatalf("%s %q: words_sha256 isn't SHA-256(JCS(words))", c.version, c.lang)
		}
		r := newAskRig(t)
		m := mac()
		d := strings.Repeat("0a", 32)
		url := "https://planque.kiff.test/v1/accounts/" + askTenant + "/grants/grt_AbCdEfGh12345678/approve"
		lang := ""
		if c.lang != "" {
			lang = `,"words_lang":"` + c.lang + `"`
		}
		// The computer asks with the profile's digest alone: the words are the phone's, in its own language.
		withWords := `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + a.ProfileSHA256 + `"` + lang + `,"words_sha256":"` + a.WordsSHA256 + `"}}`
		if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": url, "body": withWords}); st != http.StatusBadRequest || out["error"] != "not_askable" {
			t.Errorf("%s %q with the words: %d %v", c.version, c.lang, st, out)
		}
		asked := `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + a.ProfileSHA256 + `"}}`
		if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", map[string]any{"method": "POST", "url": url, "body": asked}); st != http.StatusCreated {
			t.Errorf("%s %q, the profile's digest alone: %d %v", c.version, c.lang, st, out)
		}
		// The phone's approve, with the words it drew, answers that ask.
		if !asks.GrantApproveAnswers("/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", []byte(asked), []byte(withWords)) {
			t.Errorf("%s %q: the phone's approve doesn't answer the ask", c.version, c.lang)
		}
	}
}
