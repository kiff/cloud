package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/notify"
	"github.com/kiff/cloud/api/internal/personlang"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

// changeMailSeen keeps every notice, by address, in the order sent.
type changeMailSeen struct {
	mu   sync.Mutex
	sent map[string][]notify.AccountNotice
}

func (m *changeMailSeen) MemberInvited(context.Context, string, notify.MemberInvite) error {
	return nil
}

func (m *changeMailSeen) AccountNotice(_ context.Context, to string, n notify.AccountNotice) error {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.sent[to] = append(m.sent[to], n)
	return nil
}

func (m *changeMailSeen) all() map[string][]notify.AccountNotice {
	m.mu.Lock()
	defer m.mu.Unlock()
	out := map[string][]notify.AccountNotice{}
	for k, v := range m.sent {
		out[k] = append([]notify.AccountNotice(nil), v...)
	}
	return out
}

// billingPeople are an account's people: two admins, who manage billing (alice, bob), three who don't (erin, an
// editor; carol, an approver; dave, a viewer), and a suspended admin (gone).
var billingPeople = fakeMembers{
	{Subject: "alice", Role: membership.RoleAdmin, Status: membership.StatusActive},
	{Subject: "bob", Role: membership.RoleAdmin, Status: membership.StatusActive},
	{Subject: "erin", Role: membership.RoleEditor, Status: membership.StatusActive},
	{Subject: "carol", Role: membership.RoleApprover, Status: membership.StatusActive},
	{Subject: "dave", Role: membership.RoleViewer, Status: membership.StatusActive},
	{Subject: "gone", Role: membership.RoleAdmin, Status: membership.StatusSuspended},
}

var billingBook = emailBook{"alice": "alice@example.test", "bob": "bob@example.test", "carol": "carol@example.test",
	"dave": "dave@example.test", "erin": "erin@example.test", "gone": "gone@example.test"}

// newChangeMail is the mailer with a channel told after each change's emails.
func newChangeMail(t *testing.T) (*BillingChangeMail, *changeMailSeen, chan struct{}) {
	t.Helper()
	seen := &changeMailSeen{sent: map[string][]notify.AccountNotice{}}
	m := NewBillingChangeMail(billingPeople, billingBook, seen, slog.Default())
	done := make(chan struct{}, 8)
	m.after = func() { done <- struct{}{} }
	return m, seen, done
}

func waitMail(t *testing.T, done chan struct{}) {
	t.Helper()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("the emails weren't sent")
	}
}

// A raise is emailed to everyone who manages billing, the one who raised it included, each in their own language:
// who raised it, from what to what, from which device or the web, to ask them if it wasn't expected, and why the
// reader gets it. Nobody who doesn't manage billing gets it, and there's no link: nothing undoes a raise.
func TestARaiseIsEmailedToEveryoneWhoManagesBilling(t *testing.T) {
	r := newCreditsRigOn(t, map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySeats: float64(2),
		personlang.MetadataKey: map[string]any{"people": map[string]any{"bob": "fr"}}})
	m, seen, done := newChangeMail(t)
	r.h.WithBillingChangeMail(m)
	step := int64(meter.SpendLimitStepCents)
	phone := r.admin()
	phone.DeviceName = "Alice's Pixel"
	body := func(from int64) string { return `{"raise": true, "from_cents": ` + strconv.FormatInt(from, 10) + `}` }
	if rr := serve(r.mux, phone, http.MethodPut, "/v1/me/usage/limit", body(step), nil); rr.Code != http.StatusOK {
		t.Fatalf("a raise: %d %s", rr.Code, rr.Body.String())
	}
	waitMail(t, done)
	sent := seen.all()
	if len(sent) != 2 || len(sent["alice@example.test"]) != 1 || len(sent["bob@example.test"]) != 1 {
		t.Fatalf("who got it: %+v", sent)
	}
	en, fr := words.Of(words.EN), words.Of(words.FR)
	a := sent["alice@example.test"][0]
	// Alice raised it: her own copy doesn't tell her to ask herself. The address and the device are isolated.
	want := iso("alice@example.test") + " raised the monthly spend limit from " + cardwords.Money(step, "EUR", 2, en) + " to " +
		cardwords.Money(2*step, "EUR", 2, en) + ", from " + iso("Alice's Pixel") + ". You get this because you manage billing on this account."
	if a.Lang != words.EN || a.Subject != "The tafs spend limit was raised" || a.Body != want || a.URL != "" {
		t.Fatalf("alice's: %+v\nwant %q", a, want)
	}
	b := sent["bob@example.test"][0]
	wantFR := iso("alice@example.test") + " a relevé le plafond de dépenses mensuel de " + cardwords.Money(step, "EUR", 2, fr) + " à " +
		cardwords.Money(2*step, "EUR", 2, fr) + ", depuis " + iso("Alice's Pixel") + ". Si vous ne vous y attendiez pas, demandez à " +
		iso("alice@example.test") + " ce qu'il en est."
	if b.Lang != words.FR || b.Subject != "Le plafond de dépenses de tafs a été relevé" || !strings.HasPrefix(b.Body, wantFR) {
		t.Fatalf("bob's: %+v\nwant %q…", b, wantFR)
	}
	// From the web: no device to name.
	if rr := serve(r.mux, r.admin(), http.MethodPut, "/v1/me/usage/limit", body(2*step), nil); rr.Code != http.StatusOK {
		t.Fatalf("a raise from the web: %d %s", rr.Code, rr.Body.String())
	}
	waitMail(t, done)
	if got := seen.all()["alice@example.test"]; len(got) != 2 || !strings.HasPrefix(got[1].Body, iso("alice@example.test")+" raised") ||
		!strings.Contains(got[1].Body, ", from the web.") {
		t.Fatalf("the web raise: %+v", got)
	}
}

// Voice let into the limit is emailed, with the limit it may use and that it can be turned off in the app's Plan & usage
// (kiff.dev has no voice switch yet, so there's no button). Turning it off, or on when it's on, sends nothing.
func TestVoiceLetIntoTheLimitIsEmailed(t *testing.T) {
	r := newUsageRig(t, map[string]any{tenant.MetadataKeyPlan: "team", tenant.MetadataKeySpendLimitCents: float64(15000)})
	m, seen, done := newChangeMail(t)
	r.mux = http.NewServeMux()
	NewMeterUsageHandler(r.tenants, r.meter, slog.Default()).WithClock(func() time.Time { return r.now }).
		WithBalance(func(context.Context, tenant.Tenant) (meter.Balance, time.Time, error) {
			return meter.Balance{}, time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC), nil
		}).WithBillingChangeMail(m).Register(r.mux)
	if rr := serve(r.mux, r.admin(), http.MethodPut, "/v1/me/usage/voice", `{"into_limit": true}`, nil); rr.Code != http.StatusOK {
		t.Fatalf("on: %d %s", rr.Code, rr.Body.String())
	}
	waitMail(t, done)
	sent := seen.all()
	if len(sent) != 2 || len(sent["alice@example.test"]) != 1 || len(sent["bob@example.test"]) != 1 {
		t.Fatalf("who got it: %+v", sent)
	}
	a := sent["alice@example.test"][0]
	want := iso("alice@example.test") + " let voice calls use the monthly spend limit of " + cardwords.Money(15000, "EUR", 2, words.Of(words.EN)) +
		" once the credits run out, from the web. If you didn't expect this, you can turn it off in tafs, in Plan & usage. " +
		"You get this because you manage billing on this account."
	if a.Subject != "Voice calls can now use the tafs spend limit" || a.Body != want || a.URL != "" {
		t.Fatalf("alice's: %+v\nwant %q", a, want)
	}
	for _, step := range []struct{ method, body string }{
		{http.MethodPut, `{"into_limit": true}`}, // on when on
		{http.MethodDelete, ""},                  // off
		{http.MethodDelete, ""},                  // off when off
	} {
		if rr := serve(r.mux, r.admin(), step.method, "/v1/me/usage/voice", step.body, nil); rr.Code != http.StatusOK {
			t.Fatalf("%s: %d %s", step.method, rr.Code, rr.Body.String())
		}
	}
	select {
	case <-done:
		t.Fatalf("an email after on: %+v", seen.all())
	case <-time.After(100 * time.Millisecond):
	}
	if cs, _ := r.tenants.BillingChanges(context.Background(), r.id, 0); len(cs) != 2 {
		t.Fatalf("the records: %+v", cs)
	}
}

// Only a raise and voice let in are emailed: never a lowering, nor voice turned off.
func TestWhichBillingChangesAreEmailed(t *testing.T) {
	for _, c := range []struct {
		change tenant.BillingChange
		mailed bool
	}{
		{tenant.BillingChange{Kind: tenant.BillingChangeSpendLimit, From: 5000, To: 10000}, true},
		{tenant.BillingChange{Kind: tenant.BillingChangeSpendLimit, From: 10000, To: 5000}, false},
		{tenant.BillingChange{Kind: tenant.BillingChangeSpendLimit, From: 5000, To: 5000}, false},
		{tenant.BillingChange{Kind: tenant.BillingChangeVoiceIntoLimit, From: 0, To: 1}, true},
		{tenant.BillingChange{Kind: tenant.BillingChangeVoiceIntoLimit, From: 1, To: 0}, false},
		{tenant.BillingChange{Kind: "other", From: 0, To: 1}, false},
	} {
		if got := billingChangeMailed(c.change); got != c.mailed {
			t.Errorf("%+v: %v", c.change, got)
		}
	}
	// Without someone to send it, nothing is made and nothing is sent.
	if NewBillingChangeMail(nil, billingBook, &changeMailSeen{}, nil) != nil {
		t.Fatal("a mailer without members")
	}
	var none *BillingChangeMail
	none.tell(tenant.Tenant{}, tenant.BillingChange{Kind: tenant.BillingChangeVoiceIntoLimit, From: 0, To: 1})
}

func iso(s string) string { return "\u2068" + s + "\u2069" }

// A device's name and an address are the people's own text: direction marks and controls are taken out, so a name
// ending in U+202E can't reverse the amounts after it, and each goes in isolated, so in Arabic a Latin name keeps its
// own direction and the full stop stays after it.
func TestABillingChangeEmailIsolatesWhatPeopleNamed(t *testing.T) {
	m, _, _ := newChangeMail(t)
	acme := tenant.Tenant{ID: "t1", Metadata: map[string]any{}}
	raise := tenant.BillingChange{Kind: tenant.BillingChangeSpendLimit, By: "alice", Via: "Pixel 8 (work)\u202e\n\u2066", From: 5000, To: 10000}
	n := m.notice(acme, raise, "bob@example.test\u200f", words.EN, false)
	if strings.ContainsAny(n.Body, "\u202e\u2066\u200f\n") || !strings.Contains(n.Body, ", from "+iso("Pixel 8 (work)")+".") ||
		!strings.HasPrefix(n.Body, iso("bob@example.test")+" raised") || !strings.Contains(n.Body, "ask "+iso("bob@example.test")+" about it.") {
		t.Fatalf("%q", n.Body)
	}
	ar := m.notice(acme, raise, "bob@example.test", words.Lang("ar"), false)
	if ar.Lang != words.Lang("ar") || !strings.Contains(ar.Body, "، من "+iso("Pixel 8 (work)")+".") {
		t.Fatalf("ar: %+v", ar)
	}
	// Nothing left of a name is no name: the web line, and "a member" for no address.
	web := m.notice(acme, tenant.BillingChange{Kind: tenant.BillingChangeSpendLimit, Via: " \u202e ", From: 5000, To: 10000}, "\u200e", words.EN, false)
	if !strings.HasPrefix(web.Body, "A member raised") || !strings.Contains(web.Body, ", from the web.") {
		t.Fatalf("%q", web.Body)
	}
}
