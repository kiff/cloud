package handlers

import (
	"context"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// A computer signed in through the browser, which no phone paired, asks its
// person's own phone, and that phone says who asks.

// browserPC signs a computer in through the browser: a device with its own
// key, a view session since since, and no pairing.
func (r *askRig) browserPC(id string, since time.Time) auth.Identity {
	r.t.Helper()
	key := askKey(r.t)
	if err := r.devices.Insert(context.Background(), auth.ApprovalDevice{ID: id, Tenant: askTenant, Subject: askSubject, Name: "Ana's laptop", Platform: "linux", PublicKey: key, CreatedAt: since}); err != nil {
		r.t.Fatal(err)
	}
	var hash [32]byte
	copy(hash[:], id)
	if err := r.sess.Insert(context.Background(), auth.DeveloperSession{ID: "ds_" + id, Subject: askSubject, Tenant: askTenant, TokenHash: hash,
		CreatedAt: since, ExpiresAt: r.now.Add(30 * 24 * time.Hour), DeviceID: id, ApprovalMode: auth.ApprovalModeView}); err != nil {
		r.t.Fatal(err)
	}
	return auth.Identity{Tenant: askTenant, Subject: askSubject, DeviceID: id, DeviceSessionID: "ds_" + id, DeviceName: "Ana's laptop", DeviceKey: key,
		ApprovalMode: auth.ApprovalModeView, MemberRole: membership.RoleAdmin}
}

// saysWho has the phone read its asks as an app that says who asks.
func (r *askRig) saysWho() {
	r.t.Helper()
	p := phone()
	if st, out := r.do(&p, "", "GET", "/v1/me/asks?for=me&says=who_asks", nil); st != http.StatusOK {
		r.t.Fatalf("the phone's read: %d %v", st, out)
	}
}

// The shared table's rows for the phone that's asked (kiff/tafs
// vectors/cards-for-the-phone.json, phones), for a browser sign-in.
func TestABrowserSignInAsksItsPersonsOwnPhone(t *testing.T) {
	eight, later := time.Date(2026, 12, 12, 8, 0, 0, 0, time.UTC), time.Date(2026, 12, 12, 8, 30, 0, 0, time.UTC)
	mine := func(id, platform string, used time.Time) auth.ApprovalDevice {
		return auth.ApprovalDevice{ID: id, Tenant: askTenant, Subject: askSubject, Name: id, Platform: platform, HasApprovalKey: true, SaysWhoAsks: true, LastUsedAt: &used}
	}
	with := func(d auth.ApprovalDevice, change func(*auth.ApprovalDevice)) auth.ApprovalDevice {
		change(&d)
		return d
	}
	for _, c := range []struct {
		name    string
		devices []auth.ApprovalDevice
		asked   string
	}{
		{"W2 one phone", []auth.ApprovalDevice{mine("dev_ph1", "android", eight)}, "dev_ph1"},
		{"W3 two phones: the one that has approved the longest, whichever was used last", []auth.ApprovalDevice{with(mine("dev_ph1", "android", later), func(d *auth.ApprovalDevice) { d.CreatedAt = later }), mine("dev_ph2", "ios", eight)}, "dev_ph2"},
		{"a phone signed out, and a newer one", []auth.ApprovalDevice{mine("dev_out", "android", eight), with(mine("dev_ph2", "ios", later), func(d *auth.ApprovalDevice) { d.CreatedAt = later })}, "dev_ph2"},
		{"W4 only another person's phone", []auth.ApprovalDevice{with(mine("dev_ph1", "android", eight), func(d *auth.ApprovalDevice) { d.Subject = "u_bo" })}, ""},
		{"another account's phone", []auth.ApprovalDevice{with(mine("dev_ph1", "android", eight), func(d *auth.ApprovalDevice) { d.Tenant = "acct_other" })}, ""},
		{"W5 the phone was removed", []auth.ApprovalDevice{with(mine("dev_ph1", "android", eight), func(d *auth.ApprovalDevice) { d.RevokedAt = &later })}, ""},
		{"W6 a phone with no approval key", []auth.ApprovalDevice{with(mine("dev_ph1", "android", eight), func(d *auth.ApprovalDevice) { d.HasApprovalKey = false })}, ""},
		{"W7 a second computer, and no phone", []auth.ApprovalDevice{mine("dev_pc2", "macos", eight)}, ""},
		{"W8 a phone whose app is older", []auth.ApprovalDevice{with(mine("dev_ph1", "android", eight), func(d *auth.ApprovalDevice) { d.SaysWhoAsks = false })}, ""},
		{"an older phone used last, and one that says it", []auth.ApprovalDevice{mine("dev_ph1", "android", eight), with(mine("dev_ph2", "ios", later), func(d *auth.ApprovalDevice) { d.SaysWhoAsks = false })}, "dev_ph1"},
		{"W10 no phone at all", nil, ""},
	} {
		t.Run(c.name, func(t *testing.T) {
			r := newAskRig(t)
			if err := r.devices.Revoke(context.Background(), askPhone, r.now); err != nil {
				t.Fatal(err)
			}
			for _, d := range c.devices {
				d.PublicKey = askKey(t)
				if d.CreatedAt.IsZero() {
					d.CreatedAt = eight
				}
				if err := r.devices.Insert(context.Background(), d); err != nil {
					t.Fatal(err)
				}
				if d.ID != "dev_out" {
					r.signIn(d.ID)
				}
			}
			pc := r.browserPC("dev_web", eight)
			st, out := r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
			if c.asked == "" {
				if st != http.StatusForbidden || out["error"] != "no_phone_to_ask" {
					t.Fatalf("%d %v; want no_phone_to_ask", st, out)
				}
				return
			}
			if st != http.StatusCreated {
				t.Fatalf("%d %v; want an ask", st, out)
			}
			if a, err := r.store.Get(context.Background(), out["id"].(string), r.now); err != nil || a.Phone != c.asked {
				t.Fatalf("asked %q (%v); want %q", a.Phone, err, c.asked)
			}
		})
	}
}

// The phone says who asks: KIFF's own name for the computer and since when it
// signed in, never a word the ask brings. A paired computer's ask has neither.
func TestThePhoneReadsWhoAsksFromKIFFsRecord(t *testing.T) {
	r := newAskRig(t)
	since := r.now.Add(-3 * time.Hour)
	pc := r.browserPC("dev_web", since)
	if st, out := r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "no_phone_to_ask" {
		t.Fatalf("a phone that never said it: %d %v", st, out)
	}
	r.saysWho()
	named := confirmAsk()
	named["computer_name"] = "tafs on iPhone"
	if st, out := r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", named); st != http.StatusBadRequest {
		t.Fatalf("a name the ask brings: %d %v; want it refused", st, out)
	}
	if st, out := r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusCreated {
		t.Fatalf("the ask: %d %v", st, out)
	}
	p := phone()
	_, out := r.do(&p, "", "GET", "/v1/me/asks?for=me&says=who_asks", nil)
	one := out["asks"].([]any)[0].(map[string]any)
	if u, _ := one["unpaired"].(map[string]any); one["computer_name"] != "Ana's laptop" || u["since"] != since.Format(time.RFC3339) {
		t.Errorf("the phone reads %v", one)
	}
	// Put back to an older app: it isn't asked by such a computer again.
	r.do(&p, "", "GET", "/v1/me/asks?for=me", nil)
	if d, _ := r.devices.Get(context.Background(), askPhone); d.SaysWhoAsks {
		t.Error("a read that doesn't say it leaves the phone as one that does")
	}
	paired := newAskRig(t)
	m := mac()
	paired.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	_, out = paired.do(&p, "", "GET", "/v1/me/asks?for=me", nil)
	if one := out["asks"].([]any)[0].(map[string]any); one["unpaired"] != nil {
		t.Errorf("a paired computer's ask says unpaired: %v", one)
	}
}

// "This wasn't me" declines, and signs that computer out in the same answer;
// it says so only when it did. A paired computer has no such answer.
func TestThisWasntMeSignsThatComputerOut(t *testing.T) {
	r := newAskRig(t)
	r.saysWho()
	pc := r.browserPC("dev_web", r.now)
	p := phone()
	notMe := map[string]any{"reason": "not_me"}
	ask := func() string {
		t.Helper()
		st, out := r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
		if st != http.StatusCreated {
			t.Fatalf("the ask: %d %v", st, out)
		}
		return out["id"].(string)
	}
	var out []string
	fail := errors.New("the store is away")
	h := NewAsksHandler(r.store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(r.pairings).WithDrafts(r.drafts, nil).WithClock(func() time.Time { return r.now }).
		WithSignOut(func(_ context.Context, id string, _ time.Time) error { out = append(out, id); return fail })
	r.mux = http.NewServeMux()
	h.Register(r.mux)
	id := ask()
	if st, got := r.do(&p, auth.KeyDevice, "POST", "/v1/me/asks/"+id+"/decline", notMe); st != http.StatusForbidden {
		t.Fatalf("with the device key alone: %d %v", st, got)
	}
	st, got := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+id+"/decline", notMe)
	if st != http.StatusOK || got["status"] != "declined" || got["signed_out"] != nil {
		t.Fatalf("a sign-out that failed: %d %v; want declined alone", st, got)
	}
	fail = nil
	r.now = r.now.Add(2 * time.Minute)
	st, got = r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+ask()+"/decline", notMe)
	if st != http.StatusOK || got["status"] != "declined" || got["signed_out"] != true || len(out) != 2 || out[1] != "dev_web" {
		t.Fatalf("%d %v, signed out %v", st, got, out)
	}
	m := mac()
	_, paired := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	if st, got := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+paired["id"].(string)+"/decline", notMe); st != http.StatusBadRequest || len(out) != 2 {
		t.Errorf("a paired computer's ask: %d %v, signed out %v", st, got, out)
	}
}

// Attack: somebody with the password asks again and again, from one computer
// and then from a new one. The misses are the person's: each closes it for
// longer, a new key begins where the last left off, and time never lifts the
// third. The phone does, and so does its signed yes.
func TestAPersonsUnpairedComputersShareOnePause(t *testing.T) {
	r := newAskRig(t)
	r.saysWho()
	p := phone()
	try := func(pc auth.Identity) (int, map[string]any) {
		t.Helper()
		return r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	}
	miss := func(pc auth.Identity) {
		t.Helper()
		st, out := try(pc)
		if st != http.StatusCreated {
			t.Fatalf("the ask: %d %v", st, out)
		}
		if st, out := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+out["id"].(string)+"/decline", nil); st != http.StatusOK {
			t.Fatalf("the decline: %d %v", st, out)
		}
	}
	one, two := r.browserPC("dev_web", r.now), r.browserPC("dev_web2", r.now)
	st, open := try(one)
	if st != http.StatusCreated {
		t.Fatalf("%d %v", st, open)
	}
	if st, out := try(two); st != http.StatusConflict || out["error"] != "ask_open" {
		t.Fatalf("a second at once, from another computer: %d %v", st, out)
	}
	r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+open["id"].(string)+"/decline", nil)
	for _, wait := range []time.Duration{time.Minute, 10 * time.Minute} {
		r.now = r.now.Add(wait - time.Second)
		if st, out := try(two); st != http.StatusTooManyRequests || out["error"] != "asks_wait" {
			t.Fatalf("within %s, from a new computer: %d %v", wait, st, out)
		}
		r.now = r.now.Add(time.Second)
		miss(two)
	}
	r.now = r.now.Add(48 * time.Hour)
	r.draft("drf_2", askTenant)
	later := confirmAsk()
	later["url"] = "https://api.kiff.test/v1/me/agent-drafts/drf_2/confirm"
	try = func(pc auth.Identity) (int, map[string]any) {
		t.Helper()
		return r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", later)
	}
	three := r.browserPC("dev_web3", r.now)
	if st, out := try(three); st != http.StatusForbidden || out["error"] != "asks_paused" {
		t.Fatalf("two days after the third: %d %v", st, out)
	}
	// The paired Mac is another matter.
	m := mac()
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", later); st != http.StatusCreated {
		t.Errorf("the paired Mac: %d %v", st, out)
	}
	if st, out := r.do(&three, auth.KeyDevice, "POST", "/v1/me/devices/dev_web3/lift-ask-pause", nil); st == http.StatusNoContent {
		t.Fatalf("the computer lifted its own pause: %v", out)
	}
	// Devices, on that phone, offers the lift: on that computer's row, and on no other phone.
	list := NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices)).WithAsks(r.store).
		WithAsksOfThis(r.asksHandler().AsksOfThis)
	web3, err := r.devices.Get(context.Background(), "dev_web3")
	if err != nil {
		t.Fatal(err)
	}
	row := map[string]any{}
	list.withAskPaused(context.Background(), row, p, web3, r.now)
	other := p
	other.DeviceID = "dev_ipad"
	none := map[string]any{}
	list.withAskPaused(context.Background(), none, other, web3, r.now)
	if row["ask_paused"] != true || len(none) != 0 {
		t.Fatalf("Devices says %v, and to another device %v", row, none)
	}
	if st, out := r.do(&p, auth.KeyCritical, "POST", "/v1/me/devices/dev_web3/lift-ask-pause", nil); st != http.StatusNoContent {
		t.Fatalf("the phone lifts it: %d %v", st, out)
	}
	r.now = r.now.Add(time.Second)
	if st, out := try(three); st != http.StatusCreated {
		t.Fatalf("after the lift: %d %v", st, out)
	}
}

// What an ask names is waiting, and this person's to answer: the same for a
// paired computer and one that isn't.
func TestADraftIsAskedOnlyWhileItWaitsAndIsTheirsToConfirm(t *testing.T) {
	r := newAskRig(t)
	r.saysWho()
	r.draft("drf_far", "acct_other")
	tafs := agents.NewMemoryStore()
	if err := tafs.Create(context.Background(), agents.Agent{TenantID: askTenant, ID: "agt_digest", Kind: agents.KindTaf, CreatedBy: "u_bo", CreatedAt: r.now}); err != nil {
		t.Fatal(err)
	}
	h := NewAsksHandler(r.store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(r.pairings).WithDrafts(r.drafts, tafs).WithClock(func() time.Time { return r.now })
	r.mux = http.NewServeMux()
	h.Register(r.mux)
	at := func(draft, body string) map[string]any {
		return map[string]any{"method": "POST", "url": "https://api.kiff.test/v1/me/agent-drafts/" + draft + "/confirm", "body": body}
	}
	role := func(id auth.Identity, m membership.Role) auth.Identity { id.MemberRole = m; return id }
	web := r.browserPC("dev_web", r.now)
	for name, pc := range map[string]auth.Identity{"paired": mac(), "browser": web} {
		for _, c := range []struct {
			name string
			id   auth.Identity
			ask  map[string]any
		}{
			{"another account's draft", pc, at("drf_far", `{"version":"v1"}`)},
			{"no such draft", pc, at("drf_none", `{"version":"v1"}`)},
			{"an earlier version", pc, at("drf_1", `{"version":"v0"}`)},
			{"no version", pc, at("drf_1", `{}`)},
			{"an editor, a taf somebody else made", role(pc, membership.RoleEditor), at("drf_1", `{"version":"v1"}`)},
			{"somebody who may not manage Cards", role(pc, membership.RoleViewer), at("drf_1", `{"version":"v1"}`)},
		} {
			if st, out := r.do(&c.id, auth.KeyDevice, "POST", "/v1/me/asks", c.ask); st != http.StatusBadRequest || out["error"] != "not_askable" {
				t.Errorf("%s, %s: %d %v; want not_askable", name, c.name, st, out)
			}
		}
	}
	r.now = r.now.Add(agentdrafts.DefaultTTL)
	if st, out := r.do(&web, auth.KeyDevice, "POST", "/v1/me/asks", at("drf_1", `{"version":"v1"}`)); st != http.StatusBadRequest {
		t.Errorf("a draft past its time: %d %v", st, out)
	}
}

// readFails is a store whose reads of one ask fail while the rest goes on.
type readFails struct{ *asks.MemoryStore }

func (readFails) Get(context.Context, string, time.Time) (asks.Ask, error) {
	return asks.Ask{}, errors.New("the store is away")
}

// readLies is one whose read says a paired computer's ask isn't.
type readLies struct{ *asks.MemoryStore }

func (s readLies) Get(ctx context.Context, id string, now time.Time) (asks.Ask, error) {
	a, err := s.MemoryStore.Get(ctx, id, now)
	a.UnpairedSince = &now
	return a, err
}

// Attack: "This wasn't me" on a paired computer's ask while the read of the
// ask fails, or answers wrongly. Its person paired that computer: nothing
// signs it out, and it stays in Devices.
func TestThisWasntMeNeverSignsAPairedComputerOut(t *testing.T) {
	for name, wrap := range map[string]func(*asks.MemoryStore) (asks.Store, int){
		"the read fails": func(s *asks.MemoryStore) (asks.Store, int) { return readFails{s}, http.StatusServiceUnavailable },
		"the read lies":  func(s *asks.MemoryStore) (asks.Store, int) { return readLies{s}, http.StatusOK },
	} {
		t.Run(name, func(t *testing.T) {
			r := newAskRig(t)
			m, p := mac(), phone()
			_, ask := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
			store, want := wrap(r.store)
			h := NewAsksHandler(store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(r.pairings).WithDrafts(r.drafts, nil).WithClock(func() time.Time { return r.now }).
				WithSignOut(NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices)).SignOutDevice)
			r.mux = http.NewServeMux()
			h.Register(r.mux)
			st, out := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+ask["id"].(string)+"/decline", map[string]any{"reason": "not_me"})
			if st != want || out["signed_out"] != nil {
				t.Errorf("%d %v; want %d and nobody signed out", st, out, want)
			}
			if d, err := r.devices.Get(context.Background(), askMac); err != nil || d.IsRevoked() {
				t.Errorf("the paired Mac is gone from Devices: %+v %v", d, err)
			}
		})
	}
}
