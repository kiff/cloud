package handlers

import (
	"context"
	"maps"
	"net/http"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
)

// ranOut has computer ask, and lets the ask run out with no answer.
func (r *askRig) ranOut(computer auth.Identity) string {
	r.t.Helper()
	st, out := r.do(&computer, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	if st != http.StatusCreated {
		r.t.Fatalf("the computer asks: %d %v", st, out)
	}
	r.now = r.now.Add(asks.Lifetime + time.Second)
	return out["id"].(string)
}

func goOn(ask, phone string) map[string]any {
	b := maps.Clone(confirmAsk())
	b["other_phone"] = map[string]any{"ask": ask, "phone": phone}
	return b
}

func (r *askRig) goesTo(computer auth.Identity, ask, phone string) asks.Ask {
	r.t.Helper()
	st, out := r.do(&computer, auth.KeyDevice, "POST", "/v1/me/asks", goOn(ask, phone))
	if st != http.StatusCreated {
		r.t.Fatalf("on to %s: %d %v", phone, st, out)
	}
	a, err := r.store.Get(r.t.Context(), out["id"].(string), r.now)
	if err != nil {
		r.t.Fatal(err)
	}
	return a
}

func (r *askRig) saysYes(a asks.Ask) {
	r.t.Helper()
	if _, ok, err := r.store.Close(r.t.Context(), a.ID, a.Phone, a.Method, a.Path, a.BodySHA256, r.now); err != nil || !ok {
		r.t.Fatalf("%s says yes: %v %v", a.Phone, ok, err)
	}
	r.now = r.now.Add(time.Second)
}

// Invariant: a computer lists its person's own phones that can say yes, once an ask ran out, each with its day and the new ones marked, and says nothing of which is likely
// Category: approval
// Attack: a colleague's phone, a phone signed out or a computer stands in the list, or the newest is put forward
// Refused: only that person's, signed in, with an approval key; in the order of their names; none while the ask still waits
func TestAnAskThatRanOutListsItsPersonsOtherPhones(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	// By name, which is neither the newest first nor the oldest.
	r.addPhone("dev_c-oldest", r.now.Add(-60*24*time.Hour))
	r.addPhone("dev_b-new", r.now.Add(-24*time.Hour))
	r.addPhone("dev_a-older", r.now.Add(-30*24*time.Hour))
	out := r.addPhone("dev_signed-out", r.now.Add(-60*24*time.Hour))
	if err := r.sess.Revoke(t.Context(), "ds_in_"+out.DeviceID, r.now); err != nil {
		t.Fatal(err)
	}
	if err := r.devices.Insert(t.Context(), auth.ApprovalDevice{ID: "dev_a_colleague", Tenant: askTenant, Subject: "user_bo", Name: "Bo's phone", Platform: "ios",
		PublicKey: askKey(t), HasApprovalKey: true, SaysWhoAsks: true, CreatedAt: r.now}); err != nil {
		t.Fatal(err)
	}
	r.signIn("dev_a_colleague")
	// Their own devices that can't answer: signed in like the others, each short of one thing.
	for id, short := range map[string]func(*auth.ApprovalDevice){
		"dev_an_ipad":        func(d *auth.ApprovalDevice) { d.Platform = "ipados" },
		"dev_a_software_key": func(d *auth.ApprovalDevice) { d.HasApprovalKey = false },
		"dev_an_old_app":     func(d *auth.ApprovalDevice) { d.SaysWhoAsks = false },
	} {
		d := auth.ApprovalDevice{ID: id, Tenant: askTenant, Subject: askSubject, Name: id, Platform: "ios",
			PublicKey: askKey(t), HasApprovalKey: true, SaysWhoAsks: true, CreatedAt: r.now.Add(-60 * 24 * time.Hour)}
		short(&d)
		if err := r.devices.Insert(t.Context(), d); err != nil {
			t.Fatal(err)
		}
		r.signIn(id)
	}
	st, sent := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
	if st != http.StatusCreated {
		t.Fatalf("the Mac asks: %d %v", st, sent)
	}
	id := sent["id"].(string)
	if _, got := r.do(&m, auth.KeyDevice, "GET", "/v1/me/asks/"+id, nil); got["other_phones"] != nil {
		t.Errorf("while it waits: %v", got["other_phones"])
	}
	r.now = r.now.Add(asks.Lifetime + time.Second)
	_, got := r.do(&m, auth.KeyDevice, "GET", "/v1/me/asks/"+id, nil)
	list, _ := got["other_phones"].([]any)
	if len(list) != 3 {
		t.Fatalf("it lists %v", got["other_phones"])
	}
	for i, want := range []struct {
		id    string
		isNew any
	}{{"dev_a-older", nil}, {"dev_b-new", true}, {"dev_c-oldest", nil}} {
		p := list[i].(map[string]any)
		if p["id"] != want.id || p["name"] != want.id || p["new"] != want.isNew || p["added_at"] == "" {
			t.Errorf("%d: %v, want %s", i, p, want.id)
		}
	}
	p := phone()
	if _, got := r.do(&p, "", "GET", "/v1/me/asks/"+id, nil); got["other_phones"] != nil {
		t.Errorf("the phone reads them: %v", got)
	}
}

// Invariant: an ask goes on only where its person sent it, and only the very ask that ran out
// Category: approval
// Attack: another request goes under the pick; a No is asked again elsewhere; a colleague's phone or another computer's ask is named
// Refused: cant_go_on, and nothing is sent
func TestOnlyTheAskThatRanOutGoesOn(t *testing.T) {
	setup := func(t *testing.T) (*askRig, auth.Identity, string) {
		r := newAskRig(t)
		r.addPhone("dev_second", r.now.Add(-60*24*time.Hour))
		if err := r.devices.Insert(t.Context(), auth.ApprovalDevice{ID: "dev_a_colleague", Tenant: askTenant, Subject: "user_bo", Name: "Bo's phone", Platform: "ios",
			PublicKey: askKey(t), HasApprovalKey: true, SaysWhoAsks: true, CreatedAt: r.now}); err != nil {
			t.Fatal(err)
		}
		r.signIn("dev_a_colleague")
		return r, mac(), ""
	}
	for name, c := range map[string]struct {
		body func(r *askRig, m auth.Identity) map[string]any
	}{
		"another request": {func(r *askRig, m auth.Identity) map[string]any {
			b := goOn(r.ranOut(m), "dev_second")
			r.draft("drf_2", askTenant)
			b["url"] = "https://api.kiff.test/v1/me/agent-drafts/drf_2/confirm"
			return b
		}},
		"a colleague's phone":          {func(r *askRig, m auth.Identity) map[string]any { return goOn(r.ranOut(m), "dev_a_colleague") }},
		"the phone that didn't answer": {func(r *askRig, m auth.Identity) map[string]any { return goOn(r.ranOut(m), askPhone) }},
		"a phone that isn't there":     {func(r *askRig, m auth.Identity) map[string]any { return goOn(r.ranOut(m), "nobody") }},
		"an ask that isn't there":      {func(r *askRig, m auth.Identity) map[string]any { return goOn("ask_none", "dev_second") }},
		"an ask of more than an hour ago": {func(r *askRig, m auth.Identity) map[string]any {
			b := goOn(r.ranOut(m), "dev_second")
			r.now = r.now.Add(asks.MissWindow)
			return b
		}},
		"an ask that was declined": {func(r *askRig, m auth.Identity) map[string]any {
			a := r.asked()
			if _, err := r.store.Decline(r.t.Context(), a.ID, askTenant, askPhone, r.now); err != nil {
				r.t.Fatal(err)
			}
			return goOn(a.ID, "dev_second")
		}},
		"an ask whose next phone said no": {func(r *askRig, m auth.Identity) map[string]any {
			first := r.ranOut(m)
			a := r.goesTo(m, first, "dev_second")
			if _, err := r.store.Decline(r.t.Context(), a.ID, askTenant, "dev_second", r.now); err != nil {
				r.t.Fatal(err)
			}
			r.addPhone("dev_third", r.now.Add(-60*24*time.Hour))
			if _, got := r.do(&m, auth.KeyDevice, "GET", "/v1/me/asks/"+first, nil); got["other_phones"] != nil {
				r.t.Errorf("after a no it still lists %v", got["other_phones"])
			}
			return goOn(first, "dev_third")
		}},
		"an ask whose next phone said yes": {func(r *askRig, m auth.Identity) map[string]any {
			first := r.ranOut(m)
			r.saysYes(r.goesTo(m, first, "dev_second"))
			r.addPhone("dev_third", r.now.Add(-60*24*time.Hour))
			return goOn(first, "dev_third")
		}},
		"an ask before the last of its chain": {func(r *askRig, m auth.Identity) map[string]any {
			first := r.ranOut(m)
			r.goesTo(m, first, "dev_second")
			r.now = r.now.Add(asks.Lifetime + time.Second)
			r.addPhone("dev_third", r.now.Add(-60*24*time.Hour))
			return goOn(first, "dev_third")
		}},
		"another computer's ask": {func(r *askRig, m auth.Identity) map[string]any {
			r.saysWho()
			return goOn(r.ranOut(r.browserPC("dev_web", r.now.Add(-time.Hour))), "dev_second")
		}},
	} {
		t.Run(name, func(t *testing.T) {
			r, m, _ := setup(t)
			body := c.body(r, m)
			r.notes.got = nil
			if st, out := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", body); st != http.StatusConflict || out["error"] != "cant_go_on" || len(r.notes.got) != 0 {
				t.Errorf("%d %v, told %v", st, out, r.notes.got)
			}
		})
	}
}

// Invariant: once it runs out, nothing goes to another phone by itself; the pick sends the same request there, that phone says who asks, and each other phone is told
func TestAPickSendsTheSameAskAndTellsTheOthers(t *testing.T) {
	r := newAskRig(t)
	m := mac()
	r.addPhone("dev_second", r.now.Add(-60*24*time.Hour))
	first := r.ranOut(m)
	r.do(&m, auth.KeyDevice, "GET", "/v1/me/asks/"+first, nil)
	if open, err := r.store.OpenFor(t.Context(), askTenant, "dev_second", r.now); err != nil || len(open) != 0 {
		t.Fatalf("sent with nobody's pick: %v %v", open, err)
	}
	was, err := r.store.Get(t.Context(), first, r.now)
	if err != nil {
		t.Fatal(err)
	}
	r.notes.got = nil
	a := r.goesTo(m, first, "dev_second")
	if a.Phone != "dev_second" || a.From != first || !was.Same(a) || a.UnpairedSince == nil {
		t.Errorf("it went as %+v", a)
	}
	var told *alert.Event
	for i := range r.notes.got {
		if r.notes.got[i].Outcome == alert.AskPassed {
			told = &r.notes.got[i]
		}
	}
	if told == nil || told.Ask == nil || told.Ask.Phone != "dev_second" || told.Ask.PhoneName != "dev_second" || told.Ask.ComputerName == "" || told.Ask.PhoneAddedAt == "" {
		t.Fatalf("the others are told %+v", r.notes.got)
	}
	// The first phone reads who asked and where it went, and nothing of what's asked. A colleague's finds nothing.
	p, out := phone(), ""
	st, read := r.do(&p, auth.KeyDevice, "GET", "/v1/me/asks/"+a.ID, nil)
	if st != http.StatusOK || read["passed"] != true || read["status"] != "open" || read["computer_name"] != a.ComputerName || read["phone_name"] != "dev_second" ||
		read["phone_added_at"] == nil || read["unpaired"] == nil {
		t.Errorf("the first phone reads %d %v", st, read)
	}
	for _, kept := range []string{"method", "url", "body", "body_sha256", "other_phones"} {
		if _, said := read[kept]; said {
			t.Errorf("the first phone reads its %s", kept)
		}
	}
	if st, got := r.do(&p, auth.KeyDevice, "GET", "/v1/me/asks/"+first, nil); st != http.StatusOK || got["passed"] != nil {
		t.Errorf("its own, which ran out: %d %v", st, got)
	}
	bo := p
	bo.Subject, bo.DeviceID = "user_bo", "dev_a_colleague"
	if st, got := r.do(&bo, auth.KeyDevice, "GET", "/v1/me/asks/"+a.ID, nil); st != http.StatusNotFound {
		t.Errorf("a colleague reads %d %v", st, got)
	}
	// "This wasn't me" on the first phone ends it, and signs that computer out.
	r.mux = http.NewServeMux()
	r.asksHandler().WithSignOut(func(_ context.Context, computer string, _ time.Time) error { out = computer; return nil }).Register(r.mux)
	if st, got := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+a.ID+"/decline", map[string]any{"reason": "not_me"}); st != http.StatusOK || got["status"] != asks.StatusDeclined || out != askMac {
		t.Errorf("this wasn't me, on another phone: %d %v, signed out %q", st, got, out)
	}
	if st, got := r.do(&m, auth.KeyDevice, "POST", "/v1/me/asks", goOn(a.ID, askPhone)); st != http.StatusConflict {
		t.Errorf("it goes on after that: %d %v", st, got)
	}
}

// Invariant: the notice of a request that went on always names both devices
// Category: availability
// Attack: a device with no name, or one that shows nothing, and a notice the backend refuses until its target is switched off
// Refused: what the device is stands in place of its name
func TestADeviceWithNoNameIsSaidByWhatItIs(t *testing.T) {
	for name, want := range map[string]string{"": "Android", " \u2060\u202e ": "Android", "Ana's phone": "Ana's phone", "3": "3", "電話": "電話"} {
		if got := saidName(auth.ApprovalDevice{Name: name, Platform: "android"}); got != want {
			t.Errorf("%q is said %q, want %q", name, got, want)
		}
	}
	for p := range askingPlatforms {
		if saidName(auth.ApprovalDevice{Platform: p}) == "" {
			t.Errorf("a computer on %s has no name to say", p)
		}
	}
	for p := range auth.AskedPlatforms {
		if saidName(auth.ApprovalDevice{Platform: p}) == "" {
			t.Errorf("a phone on %s has no name to say", p)
		}
	}
}

// Invariant: a plain decline is the asked phone's alone, whoever else was told
func TestAnotherPhoneOnlySaysThisWasntMe(t *testing.T) {
	r := newAskRig(t)
	r.addPhone("dev_second", r.now.Add(-60*24*time.Hour))
	a := r.goesTo(mac(), r.ranOut(mac()), "dev_second")
	p := phone()
	if st, got := r.do(&p, auth.KeyCritical, "POST", "/v1/me/asks/"+a.ID+"/decline", nil); st != http.StatusNotFound {
		t.Errorf("a decline from a phone it isn't on: %d %v", st, got)
	}
}

// Invariant: a picked phone's yes makes it the one the computer asks, and a new phone's yes moves nothing
// Category: approval
// Attack: somebody with the password adds a phone, is picked once by mistake, and gets each ask of that computer from then on
// Refused: a phone added within the week answers that one ask, and the next goes where they went before
func TestANewPhonesYesMovesNoComputer(t *testing.T) {
	for name, c := range map[string]struct {
		added time.Duration
		next  string
	}{"a phone of two months": {60 * 24 * time.Hour, "dev_second"}, "one of eight days": {8 * 24 * time.Hour, "dev_second"}, "one of six days": {6 * 24 * time.Hour, askPhone}} {
		t.Run(name, func(t *testing.T) {
			r := newAskRig(t)
			r.addPhone("dev_second", r.now.Add(-c.added))
			r.saysYes(r.goesTo(mac(), r.ranOut(mac()), "dev_second"))
			if a := r.asked(); a.Phone != c.next {
				t.Errorf("a paired computer asks %s next, want %s", a.Phone, c.next)
			}
		})
		t.Run(name+", for a computer nobody paired", func(t *testing.T) {
			r := newAskRig(t)
			r.saysWho()
			r.addPhone("dev_second", r.now.Add(-c.added))
			// The one asked by itself is the one longest on the account.
			d, err := r.devices.Get(t.Context(), "dev_second")
			if err != nil {
				t.Fatal(err)
			}
			first := auth.AskedPhones{Devices: r.devices, Sessions: r.sess}
			own, err := first.Own(t.Context(), askTenant, askSubject, r.now)
			if err != nil || own.ID != d.ID {
				t.Fatalf("its own: %s %v", own.ID, err)
			}
			pc := r.browserPC("dev_web", r.now.Add(-time.Hour))
			// Picked: the rig's phone, which came to the account today.
			r.saysYes(r.goesTo(pc, r.ranOut(pc), askPhone))
			st, out := r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk())
			if st != http.StatusCreated || out["phone_name"] != "dev_second" {
				t.Errorf("after a new phone's yes: %d %v", st, out)
			}
		})
	}
	t.Run("a computer nobody paired keeps an older phone it picked", func(t *testing.T) {
		r := newAskRig(t)
		r.addPhone("dev_oldest", r.now.Add(-90*24*time.Hour))
		r.addPhone("dev_in-hand", r.now.Add(-30*24*time.Hour))
		pc := r.browserPC("dev_web", r.now.Add(-time.Hour))
		r.saysYes(r.goesTo(pc, r.ranOut(pc), "dev_in-hand"))
		if st, out := r.do(&pc, auth.KeyDevice, "POST", "/v1/me/asks", confirmAsk()); st != http.StatusCreated || out["phone_name"] != "dev_in-hand" {
			t.Errorf("it asks %v next (%d)", out["phone_name"], st)
		}
	})
}
