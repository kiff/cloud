package handlers_test

import (
	"bytes"
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/membership"
)

// cameToRig is one person's phone and computer before KIFF's own route policy, with an act of KIFF's that answers as asked.
type cameToRig struct {
	t        *testing.T
	store    *asks.MemoryStore
	kiff     http.Handler
	phone    auth.Identity
	computer auth.Identity
	key      *ecdsa.PrivateKey
	now, at  time.Time
	act      http.HandlerFunc
	logged   bytes.Buffer
}

func newCameToRig(t *testing.T) *cameToRig {
	r := &cameToRig{t: t, store: asks.NewMemoryStore(), now: time.Now().UTC()}
	r.at = r.now
	logger := slog.New(slog.NewJSONHandler(&r.logged, &slog.HandlerOptions{Level: slog.LevelDebug}))
	closer := asks.Closer{Store: r.store}
	mux := http.NewServeMux()
	handlers.NewDeviceSignatureHandler(nil).WithLogger(logger).WithAsks(closer).Register(mux)
	handlers.NewAsksHandler(r.store, asks.Hosts{KIFF: "api.kiff.test", Tafs: "tafs.kiff.test"}, auth.NewMemoryDeviceStore(), nil).
		WithClock(func() time.Time { return r.now }).Register(mux)
	mux.HandleFunc("POST /v1/me/mandates", func(w http.ResponseWriter, req *http.Request) { r.act(w, req) })
	r.kiff = auth.DefaultRoutePolicy().WithAsks(closer).Wrap(mux)
	deviceKey, deviceDER := p256(t)
	_ = deviceKey
	key, approvalDER := p256(t)
	r.key = key
	r.phone = auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: deviceDER, DeviceSessionID: "sess-phone", DeviceID: "dev_phone", ApprovalKey: approvalDER, ApprovalMode: auth.ApprovalModeKey}
	_, computerDER := p256(t)
	r.computer = auth.Identity{Subject: "user-abc", Tenant: "tenant-1", Method: auth.MethodDeveloper, MemberRole: membership.RoleAdmin,
		DeviceKey: computerDER, DeviceSessionID: "sess-pc", DeviceID: "dev_pc", ApprovalMode: auth.ApprovalModePhone, ApprovesThrough: "dev_phone"}
	return r
}

func (r *cameToRig) open(id, service, path, body string) {
	r.t.Helper()
	a := asks.Ask{ID: id, Tenant: "tenant-1", Subject: "user-abc", Computer: "dev_pc", Phone: "dev_phone", Service: service, Method: http.MethodPost,
		Host: "host.kiff.test", Path: path, Body: []byte(body), BodySHA256: asks.BodySHA256([]byte(body)), CreatedAt: r.now, ExpiresAt: r.now.Add(asks.Lifetime)}
	if err := r.store.Open(context.Background(), a, r.now); err != nil {
		r.t.Fatal(err)
	}
}

func (r *cameToRig) signature(path, body string) string {
	r.t.Helper()
	r.at = r.at.Add(time.Second)
	ts := r.at.Format(time.RFC3339)
	digest := sha256.Sum256(auth.RequestMessage("tenant-1", http.MethodPost, path, []byte(body), ts))
	sig, err := ecdsa.SignASN1(rand.Reader, r.key, digest[:])
	if err != nil {
		r.t.Fatal(err)
	}
	return "t=" + ts + ",v1=" + base64.StdEncoding.EncodeToString(sig)
}

func (r *cameToRig) send(who auth.Identity, method, path, body string, headers map[string]string) (int, map[string]any) {
	r.t.Helper()
	req := httptest.NewRequest(method, path, strings.NewReader(body))
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	withFakeIdentity(r.kiff, who).ServeHTTP(rec, req)
	out := map[string]any{}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	return rec.Code, out
}

// read is what the computer that asked reads of the ask.
func (r *cameToRig) read(id string) (status, cameTo any) {
	r.t.Helper()
	code, out := r.send(r.computer, http.MethodGet, "/v1/me/asks/"+id, "", nil)
	if code != http.StatusOK {
		r.t.Fatalf("the computer reads its ask: %d %v", code, out)
	}
	return out["status"], out["came_to"]
}

// Invariant: a computer is told what KIFF's own act came to, and not only that it was signed
// Category: truth
// Attack: KIFF refuses the act right after the phone's yes, and the computer says that it was approved
// Refused: the ask says refused beside done; a handler that broke is never said to have done nothing
func TestAComputerHearsWhatKIFFsOwnActCameTo(t *testing.T) {
	const path, body = "/v1/me/mandates", `{"mandate":{}}`
	for name, c := range map[string]struct {
		act  http.HandlerFunc
		want string
	}{
		"taken":         {func(w http.ResponseWriter, _ *http.Request) { w.WriteHeader(http.StatusCreated) }, asks.CameToTaken},
		"wrote nothing": {func(http.ResponseWriter, *http.Request) {}, asks.CameToTaken},
		"refused":       {func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "{}", http.StatusConflict) }, asks.CameToRefused},
		"broken":        {func(w http.ResponseWriter, _ *http.Request) { http.Error(w, "{}", http.StatusInternalServerError) }, asks.CameToUnknown},
		"panicked":      {func(http.ResponseWriter, *http.Request) { panic("broke") }, asks.CameToUnknown},
	} {
		t.Run(name, func(t *testing.T) {
			r := newCameToRig(t)
			r.open("ask_1", asks.ServiceKIFF, path, body)
			during := any(nil)
			r.act = func(w http.ResponseWriter, req *http.Request) {
				_, during = r.read("ask_1")
				c.act(w, req)
			}
			func() {
				defer func() {
					if broke := recover(); (broke != nil) != (name == "panicked") {
						t.Errorf("a handler's panic: %v", broke)
					}
				}()
				r.send(r.phone, http.MethodPost, path, body, map[string]string{"KIFF-Device-Signature": r.signature(path, body), auth.AskHeader: "ask_1"})
			}()
			if during != asks.CameToActing {
				t.Errorf("while the act runs it reads %v", during)
			}
			if status, got := r.read("ask_1"); status != asks.StatusDone || got != c.want {
				t.Errorf("the computer reads %v, %v; want done, %s", status, got, c.want)
			}
		})
	}
}

// Invariant: another service says what its act came to with the slip KIFF gave it, and only a service that says it will gets one
// Category: truth, and authority
// Attack: a computer writes its own ask's end, another phone does, a slip is used twice, or one is read in KIFF's log
// Refused: nothing is written; the slip is in no log
func TestAServiceSaysWhatItsActCameToWithItsSlip(t *testing.T) {
	const path, body = "/v1/tafs/taf_1/versions/3/switch", `{"version":3}`
	r := newCameToRig(t)
	check := func(id string, says bool) map[string]any {
		t.Helper()
		ask := map[string]any{"method": http.MethodPost, "uri": path, "body_sha256": asks.BodySHA256([]byte(body)), "signature": r.signature(path, body), "ask": id}
		if says {
			ask["says"] = true
		}
		b, _ := json.Marshal(ask)
		code, out := r.send(r.phone, http.MethodPost, "/v1/me/device-signature", string(b), nil)
		if code != http.StatusOK || out["ask"] != asks.ClosedDone {
			t.Fatalf("the check: %d %v", code, out)
		}
		return out
	}
	// A service of before asks for no slip, and its ask reads as it does today.
	r.open("ask_old", asks.ServiceTafs, path, body)
	if out := check("ask_old", false); out["slip"] != nil {
		t.Errorf("a slip nobody asked for: %v", out["slip"])
	}
	if status, got := r.read("ask_old"); status != asks.StatusDone || got != nil {
		t.Errorf("it reads %v, %v; want done alone", status, got)
	}

	r.open("ask_1", asks.ServiceTafs, path, body)
	slip, _ := check("ask_1", true)["slip"].(string)
	if len(slip) < 32 {
		t.Fatalf("the slip: %q", slip)
	}
	say := func(who auth.Identity, id, slip string, status int) int {
		code, _ := r.send(who, http.MethodPost, "/v1/asks/"+id+"/came-to", fmt.Sprintf(`{"slip":%q,"status":%d}`, slip, status), nil)
		return code
	}
	other := r.phone
	other.DeviceID, other.DeviceSessionID = "dev_other", "sess-other"
	connector := auth.Identity{Tenant: "tenant-1", Subject: "user-abc", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{auth.RoleConnector}}
	for why, code := range map[string]int{
		"the computer that asked": say(r.computer, "ask_1", slip, 200),
		"another phone":           say(other, "ask_1", slip, 200),
		"planque's key":           say(connector, "ask_1", slip, 200),
		"another ask":             say(r.phone, "ask_old", slip, 200),
		"no such slip":            say(r.phone, "ask_1", "slip_00", 200),
		"no status":               say(r.phone, "ask_1", slip, 0),
	} {
		if code < 400 || code >= 500 {
			t.Errorf("%s: %d", why, code)
		}
	}
	if _, got := r.read("ask_1"); got != asks.CameToActing {
		t.Errorf("after the refusals it reads %v", got)
	}
	if code := say(r.phone, "ask_1", slip, 409); code != http.StatusNoContent {
		t.Errorf("its own service: %d", code)
	}
	if code := say(r.phone, "ask_1", slip, 200); code != http.StatusConflict {
		t.Errorf("a second use: %d", code)
	}
	if _, got := r.read("ask_1"); got != asks.CameToRefused {
		t.Errorf("the computer reads %v; want refused", got)
	}
	if r.logged.Len() == 0 || strings.Contains(r.logged.String(), slip) {
		t.Errorf("the slip in the log, or no log read: %s", r.logged.String())
	}
}
