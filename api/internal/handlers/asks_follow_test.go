package handlers

import (
	"context"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
)

func (r *askRig) asksHandler() *AsksHandler {
	return NewAsksHandler(r.store, askHosts, r.devices, r.notes).WithSessions(r.sess).WithPairings(r.pairings).WithDrafts(r.drafts, nil).
		WithClock(func() time.Time { return r.now })
}

// addPhone is another phone of the person's, approving since since, signed in, with an app that says who asks.
func (r *askRig) addPhone(id string, since time.Time) auth.Identity {
	r.t.Helper()
	if err := r.devices.Insert(context.Background(), auth.ApprovalDevice{ID: id, Tenant: askTenant, Subject: askSubject, Name: id, Platform: "android",
		PublicKey: askKey(r.t), HasApprovalKey: true, SaysWhoAsks: true, CreatedAt: since}); err != nil {
		r.t.Fatal(err)
	}
	r.signIn(id)
	p := phone()
	p.DeviceID, p.DeviceName = id, id
	return p
}

// asked has the Mac ask, and answers the ask.
func (r *askRig) asked() asks.Ask {
	r.t.Helper()
	m := mac()
	st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	if st != http.StatusCreated {
		r.t.Fatalf("the Mac asks: %d %v", st, out)
	}
	a, err := r.store.Get(context.Background(), out["id"].(string), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

func (r *askRig) yes(a asks.Ask) {
	r.t.Helper()
	if _, ok, err := r.store.Close(context.Background(), a.ID, a.Phone, a.Method, a.Path, a.BodySHA256, r.now); err != nil || !ok {
		r.t.Fatalf("a yes: %v %v", ok, err)
	}
}

func (r *askRig) signOut(device string) {
	r.t.Helper()
	if err := r.sess.Revoke(context.Background(), "ds_in_"+device, r.now); err != nil {
		r.t.Fatal(err)
	}
}

// Invariant: a computer asks the phone that paired it while that phone can answer, whatever other phones its person adds; once
// it's removed or signed out, the one of theirs that has approved the longest, told who asks; and that phone's yes keeps it
// Category: approval
// Attack: a phone just signed in with somebody's password takes over their computer's asks, by being new or by waiting
func TestAComputerFollowsItsPersonsPhone(t *testing.T) {
	for name, gone := range map[string]func(*askRig){
		"removed": func(r *askRig) {
			if err := r.devices.Revoke(context.Background(), askPhone, r.now); err != nil {
				t.Fatal(err)
			}
		},
		"signed out": func(r *askRig) { r.signOut(askPhone) },
	} {
		t.Run(name, func(t *testing.T) {
			r := newAskRig(t)
			r.addPhone("dev_second", r.now.Add(time.Hour))
			r.addPhone("dev_newest", r.now.Add(2*time.Hour))
			r.now = r.now.Add(3 * time.Hour)
			a := r.asked()
			if a.Phone != askPhone || a.UnpairedSince != nil {
				t.Fatalf("with its own phone there: %q, since %v", a.Phone, a.UnpairedSince)
			}
			r.yes(a)
			gone(r)
			r.now = r.now.Add(time.Minute)
			a = r.asked()
			if a.Phone != "dev_second" || a.UnpairedSince == nil {
				t.Fatalf("its phone %s: asked %q, since %v; want the longest there, told who asks", name, a.Phone, a.UnpairedSince)
			}
			r.yes(a)
			// It's that phone's now: the ask says nothing of a stranger, and an older phone come back isn't asked.
			r.addPhone("dev_older", r.now.Add(-1000*time.Hour))
			if name == "signed out" {
				if err := r.sess.Insert(context.Background(), auth.DeveloperSession{ID: "ds_back", Subject: askSubject, Tenant: askTenant, TokenHash: [32]byte{7},
					CreatedAt: r.now, ExpiresAt: r.now.Add(time.Hour), DeviceID: askPhone, ApprovalMode: auth.ApprovalModeKey}); err != nil {
					t.Fatal(err)
				}
			}
			r.now = r.now.Add(time.Minute)
			if a = r.asked(); a.Phone != "dev_second" || a.UnpairedSince != nil {
				t.Fatalf("after its yes: %q, since %v", a.Phone, a.UnpairedSince)
			}
			r.yes(a)
			// Joined again by another phone: that one.
			d, err := r.devices.Get(context.Background(), askMac)
			if err != nil {
				t.Fatal(err)
			}
			claimed := r.now.Add(time.Second)
			if err := r.pairings.Insert(context.Background(), auth.Pairing{ID: auth.NewPairingID(), Tenant: askTenant, Subject: askSubject, ApprovedBy: "dev_newest",
				PublicKey: d.PublicKey, NonceHash: []byte("again"), Expires: claimed.Add(time.Minute), CreatedAt: claimed, ClaimedAt: &claimed}); err != nil {
				t.Fatal(err)
			}
			r.now = r.now.Add(time.Minute)
			if a = r.asked(); a.Phone != "dev_newest" {
				t.Fatalf("joined again: %q", a.Phone)
			}
		})
	}
}

// Invariant: a computer's pause holds it whichever phone it asks, and the phone it asks now lifts it, alone
// Category: approval
// Attack: a computer whose asks were declined three times begins at none by outliving the phone that declined them
func TestAComputersPauseOutlivesItsPhone(t *testing.T) {
	r := newAskRig(t)
	second := r.addPhone("dev_second", r.now)
	newest := r.addPhone("dev_newest", r.now.Add(time.Hour))
	old, m := phone(), mac()
	for i := 0; i < asks.Misses; i++ {
		a := r.asked()
		if st, out := r.do(&old, auth.KeyCritical, "POST", "/v1/me/asks/"+a.ID+"/decline", nil); st != http.StatusOK {
			t.Fatalf("decline: %d %v", st, out)
		}
		r.now = r.now.Add(time.Minute)
	}
	if err := r.devices.Revoke(context.Background(), askPhone, r.now); err != nil {
		t.Fatal(err)
	}
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "asks_paused" || out["phone_name"] != "dev_second" {
		t.Fatalf("paused, its phone removed: %d %v", st, out)
	}
	h := NewDeviceAuthHandler(r.sess, WithDeviceStore(r.devices), WithDeviceAsks(r.store)).WithAsksOfThis(r.asksHandler().AsksOfThis)
	d, err := r.devices.Get(context.Background(), askMac)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct {
		id   auth.Identity
		told any
	}{{second, true}, {newest, nil}} {
		row := map[string]any{}
		h.withAskPaused(context.Background(), row, c.id, d, r.now)
		if row["ask_paused"] != c.told {
			t.Errorf("Devices on %s says %v; want %v", c.id.DeviceID, row["ask_paused"], c.told)
		}
	}
	lift := "/v1/me/devices/" + askMac + "/lift-ask-pause"
	if st, out := r.do(&newest, auth.KeyCritical, "POST", lift, nil); st != http.StatusForbidden || out["error"] != "not_its_phone" {
		t.Errorf("a phone it doesn't ask lifts it: %d %v", st, out)
	}
	if st, out := r.do(&second, auth.KeyCritical, "POST", lift, nil); st != http.StatusNoContent {
		t.Fatalf("the phone it asks lifts it: %d %v", st, out)
	}
	r.now = r.now.Add(time.Second)
	if a := r.asked(); a.Phone != "dev_second" {
		t.Errorf("after the lift: %q", a.Phone)
	}
}

// Invariant: time alone moves no computer: one whose phone's sign-in ran out asks nobody, and is told where to sign in again
// Category: approval
// Attack: a phone added with somebody's password waits for the other's sign-in to run out, and takes over their computer
func TestAComputerWaitsForItsPhoneToSignInAgain(t *testing.T) {
	r := newAskRig(t)
	second := r.addPhone("dev_second", r.now)
	d, err := r.devices.Get(context.Background(), askMac)
	if err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(89 * 24 * time.Hour)
	if err := r.sess.Insert(context.Background(), auth.DeveloperSession{ID: "ds_again", Subject: askSubject, Tenant: askTenant, TokenHash: [32]byte{8},
		CreatedAt: r.now, ExpiresAt: r.now.Add(90 * 24 * time.Hour), DeviceID: "dev_second", ApprovalMode: auth.ApprovalModeKey}); err != nil {
		t.Fatal(err)
	}
	r.now = r.now.Add(2 * 24 * time.Hour)
	m := mac()
	st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	if st != http.StatusForbidden || out["error"] != "no_phone_to_ask" || out["phone_name"] != "Ana's iPhone" || out["go_on"] != nil {
		t.Fatalf("its phone's sign-in ran out: %d %v", st, out)
	}
	if its, _, err := r.asksHandler().AsksOfThis(context.Background(), second, d); its || err != nil {
		t.Errorf("the other phone is offered its pause: %v %v", its, err)
	}
}

// Invariant: a computer that moved to another phone of its person's is told on which one to sign in again, when that one's sign-in
// ran out; a paired computer that only views asks nobody, and isn't told of a phone
// Category: approval
// Attack: a view-only computer learns the name of a phone, or asks it, by the way out made for one that asks
func TestAMovedComputerIsToldWhereToSignInAgain(t *testing.T) {
	r := newAskRig(t)
	r.addPhone("dev_second", r.now)
	if err := r.devices.Revoke(context.Background(), askPhone, r.now); err != nil {
		t.Fatal(err)
	}
	a := r.asked()
	r.now = r.now.Add(time.Minute)
	r.yes(a)
	r.now = r.now.Add(91 * 24 * time.Hour)
	m := mac() // as the middleware reads it: in phone mode, with no phone that answers
	m.ApprovalMode, m.ApprovesThrough, m.PhoneAway = auth.ApprovalModeView, "", true
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "no_phone_to_ask" || out["phone_name"] != "dev_second" {
		t.Errorf("its new phone's sign-in ran out: %d %v", st, out)
	}
	m.PhoneAway = false
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "view_only" || out["phone_name"] != nil {
		t.Errorf("a computer that only views: %d %v", st, out)
	}
}

// Invariant: a computer whose phone was signed out, of a person with no other that answers, is told which one to sign in on; a
// phone that was removed is never named, and signed in again it's asked as before
// Category: approval
// Attack: a computer goes on asking, or hears the name of, a phone that was taken off the account
func TestAComputerIsToldItsPhoneIsSignedOut(t *testing.T) {
	r := newAskRig(t)
	r.signOut(askPhone)
	m := mac()
	st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	if st != http.StatusForbidden || out["error"] != "no_phone_to_ask" || out["phone_name"] != "Ana's iPhone" || out["go_on"] != auth.GoOnAddPhone {
		t.Fatalf("its phone is signed out: %d %v", st, out)
	}
	if err := r.sess.Insert(context.Background(), auth.DeveloperSession{ID: "ds_back", Subject: askSubject, Tenant: askTenant, TokenHash: [32]byte{7},
		CreatedAt: r.now, ExpiresAt: r.now.Add(time.Hour), DeviceID: askPhone, ApprovalMode: auth.ApprovalModeKey}); err != nil {
		t.Fatal(err)
	}
	if a := r.asked(); a.Phone != askPhone {
		t.Fatalf("signed in again: asked %q", a.Phone)
	}
	r = newAskRig(t)
	r.signOut(askPhone)
	if err := r.devices.Revoke(context.Background(), askPhone, r.now); err != nil {
		t.Fatal(err)
	}
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "no_phone_to_ask" || out["phone_name"] != nil {
		t.Errorf("signed out and removed: %d %v", st, out)
	}
}

// Invariant: a computer that moved to another phone of its person's is told of that one, once it's signed out; a paired computer
// that only views isn't told of a phone
// Category: approval
// Attack: a view-only computer learns the name of a phone by the way out made for one that asks
func TestAMovedComputerIsToldItsNewPhoneIsSignedOut(t *testing.T) {
	r := newAskRig(t)
	r.addPhone("dev_second", r.now)
	if err := r.devices.Revoke(context.Background(), askPhone, r.now); err != nil {
		t.Fatal(err)
	}
	a := r.asked()
	r.now = r.now.Add(time.Minute)
	r.yes(a)
	r.signOut("dev_second")
	m := mac() // as the middleware reads it: in phone mode, with no phone that answers
	m.ApprovalMode, m.ApprovesThrough, m.PhoneAway = auth.ApprovalModeView, "", true
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "no_phone_to_ask" || out["phone_name"] != "dev_second" {
		t.Errorf("its new phone is signed out: %d %v", st, out)
	}
	m.PhoneAway = false
	if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusForbidden || out["error"] != "view_only" || out["phone_name"] != nil {
		t.Errorf("a computer that only views: %d %v", st, out)
	}
}

// Invariant: nobody hears from their computer of a phone that isn't theirs, on a shared account: neither its name nor that it's
// signed out
// Category: approval
// Attack: a member's computer, joined by a colleague's phone or by nobody's, learns the colleague's phone and that it's away
func TestAComputerNeverHearsOfAnotherMembersPhone(t *testing.T) {
	const colleague, theirs = "user_ben", "dev_bens"
	const joined, answered, neither = "joined by the colleague's phone", "last answered by the colleague's phone", "joined by its own, that's removed"
	for _, name := range []string{joined, answered, neither} {
		t.Run(name, func(t *testing.T) {
			r := newAskRig(t)
			if err := r.devices.Insert(context.Background(), auth.ApprovalDevice{ID: theirs, Tenant: askTenant, Subject: colleague, Name: "Ben's phone", Platform: "android",
				PublicKey: askKey(t), HasApprovalKey: true, SaysWhoAsks: true, CreatedAt: r.now}); err != nil {
				t.Fatal(err)
			}
			if err := r.sess.Insert(context.Background(), auth.DeveloperSession{ID: "ds_in_" + theirs, Subject: colleague, Tenant: askTenant, TokenHash: [32]byte{6},
				CreatedAt: r.now, ExpiresAt: r.now.Add(90 * 24 * time.Hour), DeviceID: theirs, ApprovalMode: auth.ApprovalModeKey}); err != nil {
				t.Fatal(err)
			}
			if name == answered {
				a := r.asked()
				r.yes(a)
				a.ID, a.Phone, a.Moved, a.Status, a.EndedAt = asks.NewID(), theirs, true, asks.StatusOpen, nil
				r.now = r.now.Add(time.Minute)
				if err := r.store.Open(context.Background(), a, r.now); err != nil {
					t.Fatal(err)
				}
				r.yes(a)
				if by, _, err := r.store.AnsweredBy(context.Background(), askTenant, askMac); err != nil || by != theirs {
					t.Fatalf("the last yes is %q's (%v); want the colleague's phone", by, err)
				}
			}
			r.signOut(theirs)
			if err := r.devices.Revoke(context.Background(), askPhone, r.now); err != nil {
				t.Fatal(err)
			}
			if name == joined {
				// Its person has a phone of their own that answers: a computer a colleague's phone joined asks nobody all the same.
				r.addPhone("dev_own", r.now)
				d, err := r.devices.Get(context.Background(), askMac)
				if err != nil {
					t.Fatal(err)
				}
				claimed := r.now.Add(time.Second)
				if err := r.pairings.Insert(context.Background(), auth.Pairing{ID: auth.NewPairingID(), Tenant: askTenant, Subject: askSubject, ApprovedBy: theirs,
					PublicKey: d.PublicKey, NonceHash: []byte("ben"), Expires: claimed.Add(time.Minute), CreatedAt: claimed, ClaimedAt: &claimed}); err != nil {
					t.Fatal(err)
				}
			}
			r.now = r.now.Add(time.Minute)
			m := mac()
			st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
			if st != http.StatusForbidden || out["error"] != "no_phone_to_ask" || out["phone_name"] != nil {
				t.Fatalf("%d %v; want no word of a phone", st, out)
			}
			if said, ok := out["detail"].(string); !ok || strings.Contains(said, "Ben") {
				t.Errorf("it says %q", said)
			}
		})
	}
}
