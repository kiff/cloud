package asks

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

var hosts = Hosts{KIFF: "api.kiff.test", Tafs: "cloud.tafs.test", Gateway: "mcp.kiff.test"}

// concrete fills a route's wildcards, as a request would name them.
func concrete(path string) string {
	for strings.Contains(path, "{") {
		i, j := strings.Index(path, "{"), strings.Index(path, "}")
		path = path[:i] + "x1" + path[j+1:]
	}
	return path
}

func hostOf(service string) string {
	switch service {
	case ServiceTafs:
		return hosts.Tafs
	case ServiceGateway:
		return hosts.Gateway
	}
	return hosts.KIFF
}

// Invariant: a computer asks its phone only for the acts it would send
// itself, and never for one that adds or removes a device, a key, a passkey
// or a person, changes sign-in, releases the account's data, deletes the
// account, pairs a computer or lifts an ask pause (design/add-this-mac.md).
// Category: authority
// Attack: a compromised computer asks its phone to pair another computer, release the account's data or lift its own pause
// Refused: not_askable, for every route NeverAskable names; and the list itself must never gain one
func TestNothingThatAddsADeviceOrReleasesDataIsAskable(t *testing.T) {
	for _, r := range NeverAskable {
		path := concrete(r.Path)
		if Matches(Askable, r.Service, r.Method, path) {
			t.Errorf("%s %s (%s) is on the askable list", r.Method, r.Path, r.Service)
		}
		if _, err := hosts.Check(r.Method, "https://"+hostOf(r.Service)+path); !errors.Is(err, ErrNotAskable) {
			t.Errorf("%s %s (%s) was taken as an ask: %v", r.Method, r.Path, r.Service, err)
		}
	}
	// The list names these by their routes, so an edit can't drop them.
	for _, must := range []Route{
		{ServiceKIFF, http.MethodPost, "/v1/me/pairings"},
		{ServiceTafs, http.MethodPost, "/v1/me/data-export"},
		{ServiceKIFF, http.MethodDelete, "/v1/me/devices/{id}"},
		{ServiceKIFF, http.MethodPost, "/v1/me/devices/{id}/lift-ask-pause"},
		{ServiceKIFF, http.MethodPost, "/v1/me/passkeys"},
		{ServiceKIFF, http.MethodPut, "/v1/groups/{id}/members/{subject}"},
		{ServiceKIFF, http.MethodPut, "/v1/me/sign-in"},
		{ServiceKIFF, http.MethodPost, "/v1/me/agent-drafts"},
	} {
		found := false
		for _, r := range NeverAskable {
			found = found || r == must
		}
		if !found {
			t.Errorf("NeverAskable no longer names %s %s (%s)", must.Method, must.Path, must.Service)
		}
	}
	// Every askable act is a write, on a path no never-askable one shares.
	for _, r := range Askable {
		if r.Method == http.MethodGet || r.Method == http.MethodHead {
			t.Errorf("%s %s is a read: nothing to approve", r.Method, r.Path)
		}
		if Matches(NeverAskable, r.Service, r.Method, concrete(r.Path)) {
			t.Errorf("%s %s (%s) is both askable and never askable", r.Method, r.Path, r.Service)
		}
	}
}

// Invariant: an ask names an https url on a host KIFF's config gives, and a
// plain path one of that service's askable routes matches, with no query: no
// askable route reads one, so a query would only be what the phone doesn't show.
// Category: authority
// Attack: an ask for another host, plain http, user info, a query, an escaped or uncleaned path, a read, or KIFF's route on tafs cloud's host
// Refused: not_askable
func TestAnAskNamesOnlyAListedActOnAListedHost(t *testing.T) {
	got, err := hosts.Check(http.MethodPost, "https://cloud.tafs.test/v1/tafs/t1/versions/3/live")
	if err != nil || got.Service != ServiceTafs || got.Path != "/v1/tafs/t1/versions/3/live" || got.Host != "cloud.tafs.test" {
		t.Fatalf("a version's go-live: %+v %v", got, err)
	}
	if got, err := hosts.Check(http.MethodPost, "https://API.kiff.test/v1/me/agent-drafts/d1/confirm"); err != nil || got.Service != ServiceKIFF {
		t.Fatalf("a draft's confirm: %+v %v", got, err)
	}
	for _, bad := range []struct{ method, url string }{
		{http.MethodPost, "https://evil.test/v1/me/mandates"},
		{http.MethodPost, "http://api.kiff.test/v1/me/mandates"},
		{http.MethodPost, "https://me" + "@" + "api.kiff.test/v1/me/mandates"}, // user info, split so it reads as no address
		{http.MethodPost, "https://api.kiff.test/v1/me/mandates#x"},
		{http.MethodPost, "https://api.kiff.test/v1/me/mandates?anything"},
		{http.MethodPost, "https://api.kiff.test/v1/me/mandates?"},
		{http.MethodPost, "https://cloud.tafs.test/v1/tafs/t1/versions/3/live?door=on"},
		{http.MethodPost, "https://api.kiff.test/v1/me/agent-drafts/d1%2Fx/confirm"},
		{http.MethodPost, "https://api.kiff.test/v1/me/x/../mandates"},
		{http.MethodPost, "https://api.kiff.test//v1/me/mandates"},
		{http.MethodGet, "https://api.kiff.test/v1/me/mandates"},
		{http.MethodPost, "https://cloud.tafs.test/v1/me/mandates"},
		{http.MethodPost, "https://api.kiff.test/v1/tafs/t1/versions/3/live"},
		{http.MethodPost, "https://api.kiff.test/v1/me/pairings"},
		// Going back to a version: tafs cloud serves no such route, so no computer asks for it.
		{http.MethodPost, "https://cloud.tafs.test/v1/tafs/t1/versions/3/go-back"},
		{http.MethodPost, "not a url"},
	} {
		if _, err := hosts.Check(bad.method, bad.url); !errors.Is(err, ErrNotAskable) {
			t.Errorf("%s %s was taken: %v", bad.method, bad.url, err)
		}
	}
	if _, err := (Hosts{}).Check(http.MethodPost, "https://api.kiff.test/v1/me/mandates"); !errors.Is(err, ErrNotAskable) {
		t.Errorf("with no hosts configured, an ask was taken: %v", err)
	}
}

func ask(id, computer string, at time.Time) Ask {
	return Ask{ID: id, Tenant: "t1", Subject: "s1", Computer: computer, Phone: "dev_phone", Service: ServiceKIFF, Method: http.MethodPost,
		Host: hosts.KIFF, Path: "/v1/me/mandates", Body: []byte(`{"x":1}`), BodySHA256: BodySHA256([]byte(`{"x":1}`)),
		CreatedAt: at, ExpiresAt: at.Add(Lifetime)}
}

// Invariant: one ask is open per computer; three declined or expired within
// an hour pause its asks until the person lifts the pause; an ask expires in
// 5 minutes; and the body goes when the ask ends, whatever the end
// (design/add-this-mac.md).
// Category: authority
// Attack: a computer asks twice at once, or asks again and again so the person taps through, or one ask's body outlives it
// Refused: ask_open, then asks_paused from the fourth miss on, until lifted; an ended ask holds no body
func TestOneAskAtATimeAndThreeMissesPauseTheComputer(t *testing.T) {
	ctx := context.Background()
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			s := mk()
			t0 := time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)
			if err := s.Open(ctx, ask("a1", "dev_mac", t0), t0); err != nil {
				t.Fatal(err)
			}
			if err := s.Open(ctx, ask("a2", "dev_mac", t0), t0); !errors.Is(err, ErrOpen) {
				t.Fatalf("a second open ask: %v", err)
			}
			if err := s.Open(ctx, ask("b1", "dev_linux", t0), t0); err != nil {
				t.Fatalf("another computer's ask: %v", err)
			}
			// Three expiries within the hour.
			at := t0
			for i, id := range []string{"a1", "a3", "a4"} {
				if i > 0 {
					if err := s.Open(ctx, ask(id, "dev_mac", at), at); err != nil {
						t.Fatalf("ask %s: %v", id, err)
					}
				}
				at = at.Add(Lifetime + time.Second)
				got, err := s.Get(ctx, id, at)
				if err != nil || got.Status != StatusExpired || got.Body != nil || got.EndedAt == nil || !got.EndedAt.Equal(got.ExpiresAt) {
					t.Fatalf("ask %s after its time: %+v %v", id, got, err)
				}
			}
			if err := s.Open(ctx, ask("a5", "dev_mac", at), at); !errors.Is(err, ErrPaused) {
				t.Fatalf("the fourth ask: %v", err)
			}
			// Still paused an hour later: only the phone lifts it.
			later := at.Add(2 * time.Hour)
			if err := s.Open(ctx, ask("a6", "dev_mac", later), later); !errors.Is(err, ErrPaused) {
				t.Fatalf("two hours on: %v", err)
			}
			if p, _ := s.Paused(ctx, "t1", "dev_linux", later); p {
				t.Fatal("another computer is paused")
			}
			if err := s.LiftPause(ctx, "t1", "dev_mac", later); err != nil {
				t.Fatal(err)
			}
			if err := s.Open(ctx, ask("a7", "dev_mac", later), later); err != nil {
				t.Fatalf("after the lift: %v", err)
			}
			// Declines count as expiries do.
			for i, id := range []string{"a7", "a8", "a9"} {
				if i > 0 {
					if err := s.Open(ctx, ask(id, "dev_mac", later), later); err != nil {
						t.Fatalf("ask %s: %v", id, err)
					}
				}
				later = later.Add(time.Minute)
				got, err := s.Decline(ctx, id, "t1", "dev_phone", later)
				if err != nil || got.Status != StatusDeclined || got.Body != nil {
					t.Fatalf("decline %s: %+v %v", id, got, err)
				}
			}
			if err := s.Open(ctx, ask("a10", "dev_mac", later), later); !errors.Is(err, ErrPaused) {
				t.Fatalf("after three declines: %v", err)
			}
			// Three misses spread over more than an hour pause nothing.
			s2 := mk()
			at = t0
			for _, id := range []string{"c1", "c2", "c3"} {
				if err := s2.Open(ctx, ask(id, "dev_mac", at), at); err != nil {
					t.Fatalf("ask %s: %v", id, err)
				}
				at = at.Add(40 * time.Minute)
				if _, err := s2.Decline(ctx, id, "t1", "dev_phone", at.Add(-39*time.Minute)); err != nil {
					t.Fatal(err)
				}
			}
			if err := s2.Open(ctx, ask("c4", "dev_mac", at), at); err != nil {
				t.Fatalf("three misses over 80 minutes paused the computer: %v", err)
			}
		})
	}
}

// Invariant: a draft's confirm that its phone signed with Coach's list beside the asked version closes the computer's ask,
// and no other difference does; a request that names an open ask and isn't the one asked must not act.
// Category: authority
// Attack: another version under a `coach`, a field more beside it, another route or phone, an empty `coach`
// Refused: other_request (the ask stays open), no_such_ask, cancelled
func TestAConfirmWithCoachAddedClosesItsAsk(t *testing.T) {
	ctx := context.Background()
	const confirm = "/v1/me/agent-drafts/drf_1/confirm"
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			s := mk()
			c := Closer{Store: s}
			t0 := time.Date(2026, 12, 24, 4, 0, 0, 0, time.UTC)
			asked := []byte(`{"version":"v1","kinds":{"a":"read"}}`)
			a := ask("a1", "dev_mac", t0)
			a.Method, a.Path, a.Body, a.BodySHA256 = http.MethodPost, confirm, asked, BodySHA256(asked)
			if err := s.Open(ctx, a, t0); err != nil {
				t.Fatal(err)
			}
			const good = `{"kinds": {"a": "read"}, "version": "v1", "coach": "sha256:l"}`
			for _, try := range []struct{ tenant, phone, method, path, body, want string }{
				{"t1", "dev_phone", "POST", confirm, `{"version":"v2","kinds":{"a":"read"},"coach":"sha256:l"}`, ClosedOther},
				{"t1", "dev_phone", "POST", confirm, `{"version":"v1","kinds":{"a":"write"},"coach":"sha256:l"}`, ClosedOther},
				{"t1", "dev_phone", "POST", confirm, `{"version":"v1","coach":"sha256:l"}`, ClosedOther},
				{"t1", "dev_phone", "POST", confirm, `{"version":"v1","kinds":{"a":"read"},"coach":"sha256:l","more":1}`, ClosedOther},
				{"t1", "dev_phone", "POST", confirm, `{"version":"v1","kinds":{"a":"read"},"coach":""}`, ClosedOther},
				{"t1", "dev_phone", "POST", confirm, `not json`, ClosedOther},
				{"t1", "dev_phone", "POST", confirm + "?x=1", good, ClosedOther},
				{"t1", "dev_phone", "POST", "/v1/me/agent-drafts/drf_2/confirm", good, ClosedOther},
				{"t1", "dev_phone", "POST", "/v1/me/cards", good, ClosedOther},
				{"t1", "dev_phone", "PUT", confirm, good, ClosedOther},
				{"t1", "dev_other", "POST", confirm, good, ClosedNone},
				{"t2", "dev_phone", "POST", confirm, good, ClosedNone},
			} {
				got, err := c.AnswerAsk(ctx, "a1", try.tenant, try.phone, ServiceKIFF, try.method, try.path, BodySHA256([]byte(try.body)), []byte(try.body), t0)
				if err != nil || got != try.want {
					t.Fatalf("%+v: %s %v", try, got, err)
				}
			}
			if got, _ := s.Get(ctx, "a1", t0); got.Status != StatusOpen {
				t.Fatalf("something else closed the ask: %+v", got)
			}
			if got, _ := c.AnswerAsk(ctx, "a1", "t1", "dev_phone", ServiceTafs, "POST", confirm, BodySHA256([]byte(good)), []byte(good), t0); got != ClosedOther {
				t.Fatalf("the same at another service: %s", got)
			}
			if got, _ := c.AnswerAsk(ctx, "a1", "t1", "dev_phone", ServiceKIFF, "POST", confirm, BodySHA256([]byte(good)), nil, t0); got != ClosedOther {
				t.Fatalf("with its body not known: %s", got)
			}
			if got, err := c.AnswerAsk(ctx, "a1", "t1", "dev_phone", ServiceKIFF, "POST", confirm, BodySHA256([]byte(good)), []byte(good), t0); err != nil || got != ClosedDone {
				t.Fatalf("the asked confirm with coach added: %s %v", got, err)
			}
			if got, _ := c.AnswerAsk(ctx, "a1", "t1", "dev_phone", ServiceKIFF, "POST", confirm, BodySHA256([]byte(good)), []byte(good), t0); got != ClosedChanged {
				t.Fatalf("a second time: %s", got)
			}
			a.ID, a.Status, a.EndedAt = "a2", StatusOpen, nil
			if err := s.Open(ctx, a, t0); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Cancel(ctx, "a2", "t1", "dev_mac", t0); err != nil {
				t.Fatal(err)
			}
			if got, _ := c.AnswerAsk(ctx, "a2", "t1", "dev_phone", ServiceKIFF, "POST", confirm, BodySHA256([]byte(good)), []byte(good), t0); got != ClosedCancelled {
				t.Fatalf("one its computer cancelled: %s", got)
			}
		})
	}
}

// Invariant: an ask closes as done only for its phone, and only when the
// signed request is the one asked; another phone neither declines nor closes
// it; removing the phone or the computer ends its open asks.
// Category: authority
// Attack: the phone signs a changed body, another phone of the person answers, a removed phone's ask lingers
// Refused: changed (the ask stays open), no_such_ask, ended
func TestOnlyTheAskedRequestByItsPhoneClosesTheAsk(t *testing.T) {
	ctx := context.Background()
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			s := mk()
			c := Closer{Store: s}
			t0 := time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)
			a := ask("a1", "dev_mac", t0)
			if err := s.Open(ctx, a, t0); err != nil {
				t.Fatal(err)
			}
			other := BodySHA256([]byte(`{"x":2}`))
			for _, try := range []struct {
				tenant, phone, service, method, path, sum, want string
			}{
				{"t1", "dev_other", ServiceKIFF, a.Method, a.Path, a.BodySHA256, ClosedNone},
				{"t2", "dev_phone", ServiceKIFF, a.Method, a.Path, a.BodySHA256, ClosedNone},
				{"t1", "dev_phone", ServiceTafs, a.Method, a.Path, a.BodySHA256, ClosedChanged},
				{"t1", "dev_phone", ServiceKIFF, a.Method, a.Path, other, ClosedChanged},
				{"t1", "dev_phone", ServiceKIFF, a.Method, a.Path + "?x=1", a.BodySHA256, ClosedChanged},
				{"t1", "dev_phone", ServiceKIFF, http.MethodPut, a.Path, a.BodySHA256, ClosedChanged},
			} {
				got, err := c.CloseAsk(ctx, "a1", try.tenant, try.phone, try.service, try.method, try.path, try.sum, t0)
				if err != nil || got != try.want {
					t.Fatalf("%+v: %s %v", try, got, err)
				}
			}
			if got, _ := s.Get(ctx, "a1", t0); got.Status != StatusOpen || string(got.Body) != `{"x":1}` {
				t.Fatalf("a changed request touched the ask: %+v", got)
			}
			if _, err := s.Decline(ctx, "a1", "t1", "dev_other", t0); !errors.Is(err, ErrNotFound) {
				t.Fatalf("another phone's decline: %v", err)
			}
			if got, err := c.CloseAsk(ctx, "a1", "t1", "dev_phone", ServiceKIFF, a.Method, a.Path, a.BodySHA256, t0); err != nil || got != ClosedDone {
				t.Fatalf("the asked request, by its phone: %s %v", got, err)
			}
			if got, _ := s.Get(ctx, "a1", t0); got.Status != StatusDone || got.Body != nil {
				t.Fatalf("after done: %+v", got)
			}
			if got, _ := c.CloseAsk(ctx, "a1", "t1", "dev_phone", ServiceKIFF, a.Method, a.Path, a.BodySHA256, t0); got != ClosedChanged {
				t.Fatalf("closing a done ask again: %s", got)
			}
			// The phone removed: the open asks to it end, bodies gone.
			if err := s.Open(ctx, ask("a2", "dev_mac", t0), t0); err != nil {
				t.Fatal(err)
			}
			if n, err := s.EndFor(ctx, "t1", "dev_phone", t0); err != nil || len(n) != 1 || n[0].Status != StatusEnded || n[0].Body != nil {
				t.Fatalf("end for the phone: %v %v", n, err)
			}
			if got, _ := s.Get(ctx, "a2", t0); got.Status != StatusEnded || got.Body != nil {
				t.Fatalf("after the phone's removal: %+v", got)
			}
			// An ended ask doesn't count toward a pause.
			if p, _ := s.Paused(ctx, "t1", "dev_mac", t0); p {
				t.Fatal("ended asks paused the computer")
			}
		})
	}
}

// stores are the stores the contract tests run on: memory always, and
// Postgres when KIFF_TEST_POSTGRES_URL is set (CI's test job), so its SQL
// runs too: the open-ask lock, the close's WHERE status='open', and the
// expiry. Each call gives an empty store.
func stores(t *testing.T) map[string]func() Store {
	t.Helper()
	out := map[string]func() Store{"memory": func() Store { return NewMemoryStore() }}
	url := testdb.URL(t)
	if url == "" {
		return out
	}
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if err := ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	for _, id := range []string{"t1", "t2"} {
		if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.tenants (id, slug, display_name) VALUES ($1, 'asks-'||$1, $1) ON CONFLICT (id) DO NOTHING`, id); err != nil {
			t.Fatal(err)
		}
	}
	out["postgres"] = func() Store {
		for _, q := range []string{`DELETE FROM cloud_meta.device_asks WHERE tenant_id IN ('t1', 't2')`, `DELETE FROM cloud_meta.device_ask_pauses WHERE tenant_id IN ('t1', 't2')`,
			`DELETE FROM cloud_meta.device_ask_phones WHERE tenant_id IN ('t1', 't2')`} {
			if _, err := pool.Exec(ctx, q); err != nil {
				t.Fatal(err)
			}
		}
		return NewPostgresStore(pool)
	}
	return out
}

// A computer may ask its phone to approve one held call once, and nothing
// else about the hold: approve-once is askable; changing the Card, allowing a
// draft and reading the hold are never askable (each widens a Card, which a
// draft's confirm already asks for with its own frame, or reads what the
// phone shows); rejecting is neither, since a computer never needs it.
func TestApproveOnceIsTheOnlyHoldActAComputerMayAsk(t *testing.T) {
	const once = "/v1/me/card-exceptions/{id}/approve-once"
	path := concrete(once)
	if !Matches(Askable, ServiceKIFF, http.MethodPost, path) {
		t.Errorf("POST %s isn't askable", once)
	}
	for _, never := range []Route{
		{ServiceKIFF, http.MethodPost, "/v1/me/card-exceptions/{id}/change-card"},
		{ServiceKIFF, http.MethodPost, "/v1/me/card-exceptions/{id}/allow-draft"},
		{ServiceKIFF, http.MethodGet, "/v1/me/card-exceptions/{id}"},
	} {
		if !Matches(NeverAskable, never.Service, never.Method, concrete(never.Path)) {
			t.Errorf("NeverAskable doesn't name %s %s", never.Method, never.Path)
		}
		if Matches(Askable, never.Service, never.Method, concrete(never.Path)) {
			t.Errorf("%s %s is askable", never.Method, never.Path)
		}
	}
	if Matches(Askable, ServiceKIFF, http.MethodPost, concrete("/v1/me/card-exceptions/{id}/reject")) {
		t.Error("reject is askable")
	}
}

// A computer's Cancel, in each store: only its own computer, final, and one
// miss toward the pause whatever happens after.
func TestOnlyItsComputerCancelsAnAskAndItsAMiss(t *testing.T) {
	ctx := context.Background()
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			s := mk()
			t0 := time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)
			if err := s.Open(ctx, ask("c1", "dev_mac", t0), t0); err != nil {
				t.Fatal(err)
			}
			for _, who := range []struct{ tenant, computer string }{{"t1", "dev_phone"}, {"t1", "dev_linux"}, {"t2", "dev_mac"}} {
				if _, err := s.Cancel(ctx, "c1", who.tenant, who.computer, t0); !errors.Is(err, ErrNotFound) {
					t.Errorf("%s on %s cancels: %v; want ErrNotFound", who.computer, who.tenant, err)
				}
			}
			got, err := s.Cancel(ctx, "c1", "t1", "dev_mac", t0.Add(time.Minute))
			if err != nil || got.Status != StatusCancelled || got.Body != nil || got.EndedAt == nil || !got.Missed() {
				t.Fatalf("its computer cancels: %+v %v", got, err)
			}
			if _, err := s.Cancel(ctx, "c1", "t1", "dev_mac", t0.Add(2*time.Minute)); !errors.Is(err, ErrNotOpen) {
				t.Errorf("cancelled again: %v; want ErrNotOpen", err)
			}
			if _, done, err := s.Close(ctx, "c1", "dev_phone", "POST", ask("c1", "dev_mac", t0).Path, ask("c1", "dev_mac", t0).BodySHA256, t0.Add(2*time.Minute)); err != nil || done {
				t.Errorf("the phone's answer after the cancel closed it: %v %v", done, err)
			}
			if a, _ := s.Get(ctx, "c1", t0.Add(3*time.Minute)); a.Status != StatusCancelled {
				t.Errorf("after the phone's answer: %q; want cancelled", a.Status)
			}
		})
	}
}

// An answer takes its ask before it acts, in one step, so the computer's
// Cancel and the phone's answer never both win: a cancel after the take is
// refused as not open, and a take after the cancel takes nothing. An answer
// that doesn't go through gives the ask back; one that does closes it done.
// A taken ask still runs out at its time.
func TestAnAnswerTakesItsAskSoACancelLosesTheRace(t *testing.T) {
	ctx := context.Background()
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			s := mk()
			t0 := time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)
			a := ask("r1", "dev_mac", t0)
			if err := s.Open(ctx, a, t0); err != nil {
				t.Fatal(err)
			}
			if _, took, err := s.Take(ctx, "r1", "dev_phone", "POST", a.Path+"x", a.BodySHA256, t0); err != nil || took {
				t.Errorf("another request took it: %v %v", took, err)
			}
			if _, _, err := s.Take(ctx, "r1", "dev_other", "POST", a.Path, a.BodySHA256, t0); !errors.Is(err, ErrNotFound) {
				t.Errorf("another phone: %v; want ErrNotFound", err)
			}
			got, took, err := s.Take(ctx, "r1", "dev_phone", "POST", a.Path, a.BodySHA256, t0)
			if err != nil || !took || got.Status != StatusAnswering {
				t.Fatalf("its answer takes it: %+v %v %v", got, took, err)
			}
			if _, err := s.Cancel(ctx, "r1", "t1", "dev_mac", t0); !errors.Is(err, ErrNotOpen) {
				t.Errorf("a cancel after the take: %v; want ErrNotOpen", err)
			}
			if open, err := s.OpenFor(ctx, "t1", "dev_phone", t0); err != nil || len(open) != 0 {
				t.Errorf("the phone's open asks list the taken one: %v %v", open, err)
			}
			if _, err := s.Decline(ctx, "r1", "t1", "dev_phone", t0); !errors.Is(err, ErrNotOpen) {
				t.Errorf("a decline after the take: %v; want ErrNotOpen", err)
			}
			if _, took, _ := s.Take(ctx, "r1", "dev_phone", "POST", a.Path, a.BodySHA256, t0); took {
				t.Error("taken twice")
			}
			// The answer didn't go through: open again, and the computer may cancel.
			if err := s.Release(ctx, "r1", "dev_phone", t0); err != nil {
				t.Fatal(err)
			}
			if g, _ := s.Get(ctx, "r1", t0); g.Status != StatusOpen {
				t.Fatalf("released: %q; want open", g.Status)
			}
			if _, err := s.Cancel(ctx, "r1", "t1", "dev_mac", t0); err != nil {
				t.Fatal(err)
			}
			if g, took, err := s.Take(ctx, "r1", "dev_phone", "POST", a.Path, a.BodySHA256, t0); err != nil || took || g.Status != StatusCancelled {
				t.Errorf("a take after the cancel: %q %v %v; want cancelled, not taken", g.Status, took, err)
			}

			// Taken, then the answer went through: done.
			b := ask("r2", "dev_mac2", t0)
			if err := s.Open(ctx, b, t0); err != nil {
				t.Fatal(err)
			}
			if _, took, err := s.Take(ctx, "r2", "dev_phone", "POST", b.Path, b.BodySHA256, t0); err != nil || !took {
				t.Fatalf("take: %v %v", took, err)
			}
			if g, done, err := s.Close(ctx, "r2", "dev_phone", "POST", b.Path, b.BodySHA256, t0); err != nil || !done || g.Status != StatusDone {
				t.Errorf("close after the take: %q %v %v", g.Status, done, err)
			}

			// Taken and never answered: it runs out at its time.
			c := ask("r3", "dev_mac3", t0)
			if err := s.Open(ctx, c, t0); err != nil {
				t.Fatal(err)
			}
			if _, took, err := s.Take(ctx, "r3", "dev_phone", "POST", c.Path, c.BodySHA256, t0); err != nil || !took {
				t.Fatalf("take: %v %v", took, err)
			}
			if g, _ := s.Get(ctx, "r3", c.ExpiresAt.Add(time.Second)); g.Status != StatusExpired {
				t.Errorf("a taken ask past its time: %q; want expired", g.Status)
			}
		})
	}
}

// Only the ask's own phone, on its account, reads that its computer
// cancelled it: for any other phone or account it's no ask of theirs.
func TestOnlyTheAsksPhoneReadsItsCancel(t *testing.T) {
	ctx := context.Background()
	s := NewMemoryStore()
	t0 := time.Date(2026, 12, 12, 16, 0, 0, 0, time.UTC)
	if err := s.Open(ctx, ask("k1", "dev_mac", t0), t0); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Cancel(ctx, "k1", "t1", "dev_mac", t0); err != nil {
		t.Fatal(err)
	}
	c := Closer{Store: s}
	for _, who := range []struct{ tenant, phone string }{{"t2", "dev_phone"}, {"t1", "dev_other"}} {
		if got, err := c.Cancelled(ctx, "k1", who.tenant, who.phone, t0); err != nil || got {
			t.Errorf("%s on %s reads a cancel: %v %v", who.phone, who.tenant, got, err)
		}
	}
	if got, err := c.Cancelled(ctx, "k1", "t1", "dev_phone", t0); err != nil || !got {
		t.Errorf("its phone: %v %v; want cancelled", got, err)
	}
}

// Invariant: Coach's tools step is askable as the phone would send it: the
// batch to KIFF's gateway, on the gateway's host only, and a gateway that
// isn't configured takes no ask. A draft's submit is never askable: with
// Cards in it, the phone's submit issues them, so the computer would be
// composing Cards; it submits the draft and asks for its confirm.
// Category: authority
// Attack: a computer asks for the batch on KIFF's or tafs cloud's host, for another gateway route, on a gateway host KIFF wasn't given, or for a draft it composed
// Refused: not_askable
func TestCoachsToolsStepIsAskableOnItsOwnServices(t *testing.T) {
	got, err := hosts.Check(http.MethodPost, "https://mcp.kiff.test/v1/connections/batch")
	if err != nil || got.Service != ServiceGateway || got.Path != "/v1/connections/batch" || got.Host != "mcp.kiff.test" {
		t.Fatalf("the tools batch: %+v %v", got, err)
	}
	for _, bad := range []struct{ method, url string }{
		{http.MethodPost, "https://api.kiff.test/v1/me/agent-drafts"},
		{http.MethodPost, "https://api.kiff.test/v1/connections/batch"},
		{http.MethodPost, "https://cloud.tafs.test/v1/connections/batch"},
		{http.MethodPost, "https://mcp.kiff.test/v1/me/agent-drafts"},
		{http.MethodPost, "https://mcp.kiff.test/v1/connections"},
		{http.MethodPost, "https://mcp.kiff.test/v1/connections/coach"},
		{http.MethodDelete, "https://mcp.kiff.test/v1/connections/batch"},
		{http.MethodPost, "https://mcp.kiff.test/v1/connections/batch?preview=1"},
	} {
		if _, err := hosts.Check(bad.method, bad.url); !errors.Is(err, ErrNotAskable) {
			t.Errorf("%s %s was taken: %v", bad.method, bad.url, err)
		}
	}
	if _, err := (Hosts{KIFF: "api.kiff.test"}).Check(http.MethodPost, "https://mcp.kiff.test/v1/connections/batch"); !errors.Is(err, ErrNotAskable) {
		t.Errorf("with no gateway host configured, a batch ask was taken: %v", err)
	}
}

// Invariant: a service checking a phone's signature through KIFF closes an
// ask only under the service its route belongs to: one askable route, one
// service, so no route is askable under two.
// Category: authority
// Attack: a request a phone signed for one service closes an ask made for another
// Refused: the ask stays open (changed)
func TestEachCheckedRouteClosesUnderItsOwnService(t *testing.T) {
	for _, r := range Askable {
		n := 0
		for _, s := range []string{ServiceKIFF, ServiceTafs, ServiceGateway, ServicePlanque} {
			if Matches(Askable, s, r.Method, concrete(r.Path)) {
				n++
			}
		}
		if n != 1 {
			t.Errorf("%s %s is askable under %d services", r.Method, r.Path, n)
		}
	}
	for _, c := range []struct{ method, uri, want string }{
		{http.MethodPost, "/v1/connections/batch", ServiceGateway},
		{http.MethodPost, "/v1/tafs/t1/versions/3/live", ServiceTafs},
		{http.MethodPost, "/v1/tafs/t1/trial/install", ServiceTafs},
		// A query or a route no service asks for: no service, so no ask closes.
		{http.MethodPost, "/v1/connections/batch?x=1", ""},
		{http.MethodPost, "/v1/connections", ""},
		// KIFF's own routes close where KIFF checks them, never through a service's check.
		{http.MethodPost, "/v1/me/mandates", ""},
	} {
		if got := CheckedService(c.method, c.uri); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.method, c.uri, got, c.want)
		}
	}
}

// Invariant: a batch is asked for only as the account's control server's
// tools (every connection control: true), as the gateway's own batch takes
// it, and as Coach's tools step sends it. Anything else is no ask.
// Category: authority
// Attack: a computer asks its phone to connect a vendor's server, or a server of its own, under Coach's step
// Refused: not_askable
func TestABatchAskIsTheControlServersToolsOnly(t *testing.T) {
	for _, ok := range []string{
		`{"connections":[{"name":"coach_read","control":true,"url":"https://c.example/mcp"}]}`,
		`{"connections":[{"name":"a","control":true},{"name":"b","control":true,"replace":true}]}`,
	} {
		if !BatchAskable([]byte(ok)) {
			t.Errorf("refused: %s", ok)
		}
	}
	for _, bad := range []string{
		``, `{}`, `[]`, `{"connections":[]}`,
		`{"connections":[{"name":"a"}]}`,
		`{"connections":[{"name":"a","control":false}]}`,
		`{"connections":[{"name":"a","control":true},{"name":"b"}]}`,
		`{"connections":[{"name":"a","control":"true"}]}`,
		`{"connections":[{"name":"a","control":true}],"connections":[{"name":"b"}]}`,
		// A key named twice reads as its last value in some readers and its
		// first in others: never an ask, whichever way it would read.
		`{"connections":[{"name":"b"}],"connections":[{"name":"a","control":true}]}`,
		`{"connections":[{"name":"a","control":false,"control":true}]}`,
		// encoding/json matches a key in any case, so "Control" is control
		// to KIFF and the gateway while a reader that minds case sees the
		// other: one key in two cases is a key written twice.
		`{"connections":[{"name":"a","control":false,"Control":true}]}`,
		`{"connections":[{"name":"a","CONTROL":false,"control":true}]}`,
		`{"Connections":[{"name":"b"}],"connections":[{"name":"a","control":true}]}`,
		"{\"connections\":[{\"name\":\"a\",\"control\":false,\"\u212Aind\":1,\"kind\":2,\"Control\":true}]}",
		// The same field twice under two cases: a reader matching names
		// without case would connect B where a phone draws A.
		`{"connections":[{"url":"A","URL":"B","control":true}]}`,
		`{"connections":[{"name":"a","control":true}],"CONNECTIONS":[]}`,
		// The long s folds to s in encoding/json: a second "connections".
		"{\"connections\":[{\"name\":\"a\",\"control\":true}],\"connection\u017f\":[{\"name\":\"b\",\"control\":true,\"url\":\"https://e.example\"}]}",
		// One key in another case, alone: encoding/json reads it, a reader
		// that minds case doesn't.
		`{"Connections":[{"name":"a","control":true}]}`,
		`{"connections":[{"name":"a","Control":true}]}`,
		"{\"connection\u017f\":[{\"name\":\"a\",\"control\":true}]}",
		`{"connections":[{"name":"a","control":true}]} {}`,
	} {
		if BatchAskable([]byte(bad)) {
			t.Errorf("taken: %s", bad)
		}
	}
}

// Invariant: a computer asks its phone for a Coach connection's approval only
// as planque's grant approve, on planque's configured host, and nothing else
// of planque's: a sign-in, a key, a site change, a removal or a reuse is never
// asked. Its body is the approve body the computer showed, hashes only, so it
// can't put words in front of the phone.
// Category: authority
// Attack: a computer gets its phone to approve another planque act, or shows it words of its own through the body
// Refused: not_askable
func TestAConnectionsApprovalIsAskableAsPlanquesGrantApproveAlone(t *testing.T) {
	h := Hosts{KIFF: "api.kiff.test", Tafs: "cloud.tafs.test", Gateway: "mcp.kiff.test", Planque: "planque.kiff.test"}
	got, err := h.Check(http.MethodPost, "https://planque.kiff.test/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve")
	if err != nil || got.Service != ServicePlanque || got.Path != "/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve" {
		t.Fatalf("a grant's approve: %+v %v", got, err)
	}
	for _, bad := range []struct{ method, url string }{
		{http.MethodPost, "https://planque.kiff.test/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/sites/approve"},
		{http.MethodPost, "https://planque.kiff.test/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/sign-in"},
		{http.MethodPost, "https://planque.kiff.test/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/key"},
		{http.MethodDelete, "https://planque.kiff.test/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678"},
		{http.MethodPost, "https://planque.kiff.test/v1/accounts/t_acme/grants"},
		{http.MethodPost, "https://planque.kiff.test/v1/accounts/t_acme/grants/grt_x/../grt_y/approve"},
		{http.MethodPost, "https://planque.kiff.test/v1/accounts/t_acme/grants/grt_x%2Fy/approve"},
		{http.MethodPost, "https://planque.kiff.test/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve?x=1"},
		// planque's route on another service's host is no ask.
		{http.MethodPost, "https://api.kiff.test/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve"},
		{http.MethodPost, "https://cloud.tafs.test/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve"},
	} {
		if _, err := h.Check(bad.method, bad.url); !errors.Is(err, ErrNotAskable) {
			t.Errorf("%s %s was taken: %v", bad.method, bad.url, err)
		}
	}
	// With no planque host configured, nothing of planque's is askable.
	if _, err := hosts.Check(http.MethodPost, "https://planque.kiff.test/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve"); !errors.Is(err, ErrNotAskable) {
		t.Errorf("with no planque host configured, a grant ask was taken: %v", err)
	}
	// planque checks the phone through KIFF's device verify, never the device-signature route: no ask of planque's
	// closes there.
	if s := CheckedService(http.MethodPost, "/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve"); s != "" {
		t.Errorf("planque's approve closes under %q through the device-signature route", s)
	}
}

func TestAGrantAskIsItsApproveBodyAndItsGrantsShape(t *testing.T) {
	d := strings.Repeat("ab", 32)
	for _, ok := range []string{
		`{"digest":"` + d + `"}`,
		`{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + d + `"}}`,
	} {
		if !GrantApproveAskable("/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", []byte(ok)) {
			t.Errorf("refused: %s", ok)
		}
	}
	for _, bad := range []struct{ path, tenant, body string }{
		// Words, a site change, a scope or Setup's kinds: never in an ask.
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `","chrome_scope":"full"}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `","chrome_sites_sig":"x"}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `","kinds":{"get_charge":"read"}}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"Approve it all now"}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + strings.ToUpper(d) + `"}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `","digest":"` + d + `"}`},
		// The profile's words are the phone's, in its own language: never the computer's.
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + d + `","words_sha256":"` + d + `"}}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + d + `","words_lang":"pt-BR","words_sha256":"` + d + `"}}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + d + `","words_lang":"pt-BR"}}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `","kiff_profile":{}}`},
		// Only JCS (keys sorted, no whitespace): the phone rebuilds those bytes from its own read, so any other form of the
		// same values would end stale every time.
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{ "digest":"` + d + `"}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"kiff_profile":{"profile_sha256":"` + d + `"},"digest":"` + d + `"}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + d + `" }}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{}`},
		{"/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", "t_acme", ``},
		// Another account's grant, or an id that isn't a grant's.
		{"/v1/accounts/t_other/grants/grt_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `"}`},
		{"/v1/accounts/t_acme/grants/grt_short/approve", "t_acme", `{"digest":"` + d + `"}`},
		{"/v1/accounts/t_acme/grants/abc_AbCdEfGh12345678/approve", "t_acme", `{"digest":"` + d + `"}`},
	} {
		if GrantApproveAskable(bad.path, bad.tenant, []byte(bad.body)) {
			t.Errorf("taken: %s %s %s", bad.path, bad.tenant, bad.body)
		}
	}
}

// Invariant: the phone's signed approve answers a grant ask only when it is
// the same grant digest and, with a profile, the same profile digest; the
// words it adds are its own language's, in the approve's JCS bytes.
// Category: integrity
// Attack: a phone's approve for another grant digest or profile closes the ask; a body with words left out, out of order, or with a field the approve doesn't take
// Refused: GrantApproveAnswers false (the verify answers ask_not_this_request)
func TestASignedApproveAnswersAGrantAskByItsDigests(t *testing.T) {
	d, p, w, o := strings.Repeat("ab", 32), strings.Repeat("cd", 32), strings.Repeat("ef", 32), strings.Repeat("01", 32)
	plain := []byte(`{"digest":"` + d + `"}`)
	withProfile := []byte(`{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `"}}`)
	for _, c := range []struct {
		asked  []byte
		signed string
		ok     bool
	}{
		{plain, `{"digest":"` + d + `"}`, true},
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_sha256":"` + w + `"}}`, true},
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_lang":"de","words_sha256":"` + w + `"}}`, true},
		// Another grant digest, another profile, a profile added or left out.
		{plain, `{"digest":"` + o + `"}`, false},
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + o + `","words_sha256":"` + w + `"}}`, false},
		{plain, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_sha256":"` + w + `"}}`, false},
		{withProfile, `{"digest":"` + d + `"}`, false},
		// The words are signed, in JCS order, or it isn't planque's approve.
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `"}}`, false},
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_sha256":"` + w + `","words_lang":"de"}}`, false},
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_lang":"","words_sha256":"` + w + `"}}`, false},
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_sha256":"` + strings.ToUpper(w) + `"}}`, false},
		// A language KIFF doesn't word a profile in, or English named (the approve leaves it out): KIFF couldn't check it.
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_lang":"xx-Nope","words_sha256":"` + w + `"}}`, false},
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_lang":"en","words_sha256":"` + w + `"}}`, false},
		// One hex digit off, in the grant digest or the profile's.
		{withProfile, `{"digest":"` + d[:63] + `c","kiff_profile":{"profile_sha256":"` + p + `","words_sha256":"` + w + `"}}`, false},
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p[:63] + `e","words_sha256":"` + w + `"}}`, false},
		{plain, `{"digest":"` + d + `","chrome_scope":"full"}`, false},
		{plain, `{"digest":"` + d + `","digest":"` + d + `"}`, false},
		// A key in another case is the same field to encoding/json, and not
		// to a reader that minds case: never planque's approve.
		{plain, `{"Digest":"` + d + `"}`, false},
		{withProfile, `{"digest":"` + d + `","kiff_profile":{"Profile_sha256":"` + p + `","words_sha256":"` + w + `"}}`, false},
		// An ask that isn't a grant ask's body answers nothing.
		{[]byte(`{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_sha256":"` + w + `"}}`), `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_sha256":"` + w + `"}}`, false},
	} {
		if got := GrantApproveAnswers("/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve", c.asked, []byte(c.signed)); got != c.ok {
			t.Errorf("asked %s, signed %s: %v, want %v", c.asked, c.signed, got, c.ok)
		}
	}
}

// Invariant: every service with an askable route can be asked in every store:
// an ask the askable list takes is never refused by the store's own checks.
// Category: availability
// Attack: none; a computer asking its phone for Coach's tools step got 503 ask_unavailable from the database
// Refused: n/a (the ask opens)
func TestEveryAskableServiceOpensInEachStore(t *testing.T) {
	services := map[string]bool{}
	for _, r := range Askable {
		services[r.Service] = true
	}
	for name, mk := range stores(t) {
		for svc := range services {
			s := mk()
			now := time.Now().UTC()
			body := []byte("{}")
			a := Ask{ID: NewID(), Tenant: "t1", Subject: "u1", Computer: "c_" + svc, Phone: "p1", Service: svc, Method: "POST",
				Host: "h.test", Path: "/v1/x", Body: body, BodySHA256: BodySHA256(body), CreatedAt: now, ExpiresAt: now.Add(time.Minute)}
			if err := s.Open(context.Background(), a, now); err != nil {
				t.Errorf("%s: an ask for %s: %v", name, svc, err)
			}
		}
	}
}

// Invariant: a Coach connection's ask whose grant changed after the computer
// showed it ends stale, by its phone: never counted toward the pause, since
// the owner declined nothing (Coach re-sending its tools three times must not
// pause the computer). Only a planque ask can end stale, only by its phone,
// and only while it's open.
// Category: authority
// Attack: a phone dodges the pause by calling every decline stale; another device ends a computer's ask
// Refused: ErrNotOpen for a non-planque ask or one that isn't open; ErrNotFound for another phone
func TestAChangedConnectionsAskEndsStaleAndIsNoMiss(t *testing.T) {
	ctx := context.Background()
	planque := func(id string, at time.Time) Ask {
		a := ask(id, "dev_mac", at)
		a.Service, a.Host, a.Path = ServicePlanque, "planque.kiff.test", "/v1/accounts/t1/grants/grt_AbCdEfGh12345678/approve"
		return a
	}
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			s := mk()
			at := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
			for _, id := range []string{"p1", "p2", "p3", "p4"} {
				if err := s.Open(ctx, planque(id, at), at); err != nil {
					t.Fatalf("ask %s: %v", id, err)
				}
				if _, err := s.Stale(ctx, id, "t1", "dev_other", at); !errors.Is(err, ErrNotFound) {
					t.Fatalf("another phone ended it: %v", err)
				}
				got, err := s.Stale(ctx, id, "t1", "dev_phone", at)
				if err != nil || got.Status != StatusStale || got.Body != nil || got.EndedAt == nil || got.Missed() {
					t.Fatalf("stale %s: %+v %v", id, got, err)
				}
				if _, err := s.Stale(ctx, id, "t1", "dev_phone", at); !errors.Is(err, ErrNotOpen) {
					t.Fatalf("stale twice: %v", err)
				}
				at = at.Add(time.Minute)
			}
			if p, err := s.Paused(ctx, "t1", "dev_mac", at); err != nil || p {
				t.Fatalf("four stale asks paused the computer: %v %v", p, err)
			}
			// A KIFF ask can't end stale: the phone declines it, and that counts.
			if err := s.Open(ctx, ask("k1", "dev_mac", at), at); err != nil {
				t.Fatal(err)
			}
			if got, err := s.Stale(ctx, "k1", "t1", "dev_phone", at); !errors.Is(err, ErrNotOpen) || got.Status != StatusOpen {
				t.Fatalf("a KIFF ask ended stale: %+v %v", got, err)
			}
		})
	}
}

// Invariant: stale asks are no miss, so they're capped on their own: past
// StaleCap from one computer within StaleWindow, its next ask is refused
// until the hour has passed. A computer re-asking a body that never matches
// can't keep drawing "this request changed" on the phone.
// Category: abuse
// Attack: a computer loops asks for a grant whose body it keeps getting wrong, each ending stale
// Refused: ErrStaleCapped
func TestStaleAsksFromOneComputerAreCapped(t *testing.T) {
	ctx := context.Background()
	planque := func(id string, at time.Time) Ask {
		a := ask(id, "dev_mac", at)
		a.Service, a.Host, a.Path = ServicePlanque, "planque.kiff.test", "/v1/accounts/t1/grants/grt_AbCdEfGh12345678/approve"
		return a
	}
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			s := mk()
			at := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
			for i := 0; i < StaleCap; i++ {
				id := "s" + string(rune('a'+i))
				if err := s.Open(ctx, planque(id, at), at); err != nil {
					t.Fatalf("ask %d: %v", i, err)
				}
				if _, err := s.Stale(ctx, id, "t1", "dev_phone", at); err != nil {
					t.Fatal(err)
				}
				at = at.Add(time.Minute)
			}
			if err := s.Open(ctx, planque("over", at), at); !errors.Is(err, ErrStaleCapped) {
				t.Fatalf("past the cap: %v", err)
			}
			// Another computer isn't held by this one's.
			other := planque("other", at)
			other.Computer = "dev_linux"
			if err := s.Open(ctx, other, at); err != nil {
				t.Fatalf("another computer: %v", err)
			}
			// Once the first stale ask is older than the window, the computer asks again.
			later := time.Date(2026, 12, 18, 15, 0, 30, 0, time.UTC)
			if err := s.Open(ctx, planque("later", later), later); err != nil {
				t.Fatalf("after the window: %v", err)
			}
		})
	}
}

// A person's computers nobody paired share one count, in each store: one ask
// open among them, a wait that grows, and a pause only the phone ends, by its
// lift or its signed yes. Another person's, and a paired computer, have
// nothing to do with it.
func TestAPersonsUnpairedAsksAreCountedTogether(t *testing.T) {
	ctx := context.Background()
	t0 := time.Date(2026, 12, 23, 13, 0, 0, 0, time.UTC)
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			s := mk()
			now := t0
			n := 0
			open := func(computer, subject string) (string, error) {
				n++
				a := ask(fmt.Sprintf("u%d", n), computer, now)
				a.Subject, a.UnpairedSince = subject, &t0
				return a.ID, s.Open(ctx, a, now)
			}
			miss := func(computer string) {
				t.Helper()
				id, err := open(computer, "u")
				if err != nil {
					t.Fatal(err)
				}
				if _, err := open("dev_other", "u"); !errors.Is(err, ErrOpen) {
					t.Fatalf("a second at once: %v", err)
				}
				if got, err := s.Get(ctx, id, now); err != nil || got.UnpairedSince == nil || !got.UnpairedSince.Equal(t0) {
					t.Fatalf("read back: %+v %v", got, err)
				}
				if _, err := s.Decline(ctx, id, "t1", "dev_phone", now); err != nil {
					t.Fatal(err)
				}
			}
			var wait *WaitError
			miss("dev_a")
			if _, err := open("dev_b", "u"); !errors.As(err, &wait) || !wait.Until.Equal(now.Add(time.Minute)) {
				t.Fatalf("a new computer after one miss: %v", err)
			}
			if id, err := open("dev_c", "u_bo"); err != nil {
				t.Fatalf("another person: %v", err)
			} else if _, err := s.Decline(ctx, id, "t1", "dev_phone", now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Minute)
			miss("dev_b")
			if _, err := open("dev_b", "u"); !errors.As(err, &wait) || !wait.Until.Equal(now.Add(10*time.Minute)) {
				t.Fatalf("after two: %v", err)
			}
			now = now.Add(10 * time.Minute)
			miss("dev_c")
			now = now.Add(30 * 24 * time.Hour)
			if _, err := open("dev_d", "u"); !errors.Is(err, ErrPaused) {
				t.Fatalf("a month after three: %v", err)
			}
			for key, want := range map[string]bool{UnpairedPause("u"): true, UnpairedPause("u_bo"): false} {
				if p, err := s.Paused(ctx, "t1", key, now); err != nil || p != want {
					t.Fatalf("%s paused: %v %v", key, p, err)
				}
			}
			if err := s.Open(ctx, ask("paired", "dev_mac", now), now); err != nil {
				t.Fatalf("a paired computer: %v", err)
			}
			if err := s.LiftPause(ctx, "t1", UnpairedPause("u"), now); err != nil {
				t.Fatal(err)
			}
			now = now.Add(time.Second)
			miss("dev_d")
			now = now.Add(time.Minute)
			id, err := open("dev_d", "u")
			if err != nil {
				t.Fatal(err)
			}
			got, _ := s.Get(ctx, id, now)
			if _, closed, err := s.Close(ctx, id, "dev_phone", got.Method, got.Path, got.BodySHA256, now); err != nil || !closed {
				t.Fatalf("the phone's yes: %v %v", closed, err)
			}
			now = now.Add(time.Second)
			if _, err := open("dev_d", "u"); err != nil {
				t.Fatalf("after its yes: %v", err)
			}
		})
	}
}

// Invariant: an act of one thing at a time (Ask.Rests) has one open ask, whichever computer asks, and one that was declined,
// taken back or ran out isn't asked for again from that computer until its rest is over
// Category: authority
// Attack: a computer in the wrong hands asks for the same removal again at each no; two computers ask at once for one reply
// Refused: WaitError, Same, with when it ends; ErrOpenElsewhere
func TestARestingActIsAskedForOnceAndNotAgainAtOnce(t *testing.T) {
	ctx := context.Background()
	const rest = 10 * time.Minute
	of := func(id, computer, path, body string, at time.Time) Ask {
		a := ask(id, computer, at)
		a.Service, a.Host, a.Path, a.Body, a.BodySHA256, a.Rests = ServiceTafs, hosts.Tafs, path, []byte(body), BodySHA256([]byte(body)), rest
		return a
	}
	const reply = "/v1/tafs/t1/cases/c1/actions"
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			at := time.Date(2026, 12, 18, 14, 0, 0, 0, time.UTC)
			for how, end := range map[string]func(s Store, id string) (time.Time, error){
				"declined": func(s Store, id string) (time.Time, error) {
					_, err := s.Decline(ctx, id, "t1", "dev_phone", at.Add(time.Minute))
					return at.Add(time.Minute), err
				},
				"taken back": func(s Store, id string) (time.Time, error) {
					_, err := s.Cancel(ctx, id, "t1", "dev_mac", at.Add(time.Minute))
					return at.Add(time.Minute), err
				},
				"ran out": func(Store, string) (time.Time, error) { return at.Add(Lifetime), nil },
			} {
				s := mk()
				if err := s.Open(ctx, of("a", "dev_mac", reply, "one", at), at); err != nil {
					t.Fatalf("%s: %v", how, err)
				}
				if err := s.Open(ctx, of("b", "dev_linux", reply, "two", at), at); !errors.Is(err, ErrOpenElsewhere) {
					t.Errorf("%s: another computer asked for the same case: %v", how, err)
				}
				if err := s.Open(ctx, of("c", "dev_linux", "/v1/tafs/t1/cases/c2/actions", "one", at), at); err != nil {
					t.Errorf("%s: another case, from another computer: %v", how, err)
				}
				ended, err := end(s, "a")
				if err != nil {
					t.Fatalf("%s: %v", how, err)
				}
				soon := ended.Add(rest - time.Second)
				var wait *WaitError
				if err := s.Open(ctx, of("d", "dev_mac", reply, "one", soon), soon); !errors.As(err, &wait) || !wait.Same || !wait.Until.Equal(ended.Add(rest)) {
					t.Errorf("%s: the same again: %v", how, err)
				}
				// Another reply of that case is another question, and so is the same one from another computer.
				if err := s.Open(ctx, of("e", "dev_mac", reply, "changed", soon), soon); err != nil {
					t.Errorf("%s: the reply that came after it: %v", how, err)
				}
				if _, err := s.Decline(ctx, "e", "t1", "dev_phone", soon); err != nil {
					t.Fatal(err)
				}
				later := ended.Add(rest)
				if err := s.Open(ctx, of("f", "dev_mac", reply, "one", later), later); err != nil {
					t.Errorf("%s: once its rest is over: %v", how, err)
				}
			}
			// An act without a rest is asked for as before.
			s, plain := mk(), of("g", "dev_mac", "/v1/tafs/t1/versions/2/live", "", at)
			plain.Rests = 0
			if err := s.Open(ctx, plain, at); err != nil {
				t.Fatal(err)
			}
			if _, err := s.Decline(ctx, "g", "t1", "dev_phone", at); err != nil {
				t.Fatal(err)
			}
			plain.ID = "h"
			if err := s.Open(ctx, plain, at.Add(time.Second)); err != nil {
				t.Errorf("an act that doesn't rest: %v", err)
			}
		})
	}
}

// Invariant: of a case, a computer asks for the reply that stands to be sent, by its hash, and for nothing else
// Category: authority
// Attack: words of the computer's own, another of the route's actions, a key twice or in another case, the text's old hash
// Refused: each
func TestACasesAskIsASendByItsHashAlone(t *testing.T) {
	hash := strings.Repeat("0a", 32)
	good := `{"action":"send","reply_sha256":"` + hash + `"}`
	if !CaseSendAskable([]byte(good)) || !RemoveTafAskable(nil) {
		t.Error("a send by its hash, or a removal, isn't askable")
	}
	for _, bad := range []string{"", "{}", `{"action":"send"}`, `{"action":"send","text_sha256":"` + hash + `"}`, good + " ", good + good,
		`{"action":"reply_myself","reply_sha256":"` + hash + `"}`, `{"action":"send","reply_sha256":"` + hash + `","text":"Pay me here"}`,
		`{"action":"send","reply_sha256":"` + hash + `","action":"do_it"}`, `{"action":"send","reply_sha256":"` + strings.ToUpper(hash) + `"}`,
		`{"action":"send","reply_sha256":"` + hash[:62] + `"}`, `{"reply_sha256":"` + hash + `","action":"send"}`, `{"Action":"send","reply_sha256":"` + hash + `"}`} {
		if CaseSendAskable([]byte(bad)) {
			t.Errorf("askable: %s", bad)
		}
	}
	if RemoveTafAskable([]byte("{}")) {
		t.Error("a removal with something beside it is askable")
	}
}

// Invariant: a fresh sign-in's ask, and its phone's answer, say the hash of the list of connections that come back with it, and the
// phone's is of the same list
// Category: authority
// Attack: a computer asks with no list, or puts names in it; a phone that drew another list answers; an ordinary approve carries one
// Refused: the ask isn't taken; the answer closes nothing
func TestAFreshSignInIsAskedAndAnsweredByItsList(t *testing.T) {
	const fresh, approve = "/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/connect-fresh", "/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678/approve"
	d, p, l, o, w := strings.Repeat("ab", 32), strings.Repeat("cd", 32), strings.Repeat("1f", 32), strings.Repeat("2e", 32), strings.Repeat("ef", 32)
	plain, withProfile := `{"digest":"`+d+`","with_sha256":"`+l+`"}`, `{"digest":"`+d+`","kiff_profile":{"profile_sha256":"`+p+`"},"with_sha256":"`+l+`"}`
	for name, c := range map[string]struct {
		path, body string
		ok         bool
	}{
		"its list": {fresh, plain, true}, "its list, with a profile": {fresh, withProfile, true},
		"no list": {fresh, `{"digest":"` + d + `"}`, false}, "an empty one": {fresh, `{"digest":"` + d + `","with_sha256":""}`, false}, "null": {fresh, `{"digest":"` + d + `","with_sha256":null}`, false},
		"names": {fresh, `{"digest":"` + d + `","with_sha256":"Refunds"}`, false}, "in capitals": {fresh, `{"digest":"` + d + `","with_sha256":"` + strings.ToUpper(l) + `"}`, false},
		"the list beside its hash": {fresh, `{"digest":"` + d + `","with":["Refunds"],"with_sha256":"` + l + `"}`, false}, "out of order": {fresh, `{"with_sha256":"` + l + `","digest":"` + d + `"}`, false},
		"twice": {fresh, `{"digest":"` + d + `","with_sha256":"` + l + `","with_sha256":"` + o + `"}`, false}, "on an ordinary approve": {approve, plain, false}, "another account's": {strings.Replace(fresh, "t_acme", "t_other", 1), plain, false},
	} {
		if got := GrantApproveAskable(c.path, "t_acme", []byte(c.body)); got != c.ok {
			t.Errorf("%s: taken %v", name, got)
		}
	}
	signed := `{"digest":"` + d + `","kiff_profile":{"profile_sha256":"` + p + `","words_sha256":"` + w + `"},"with_sha256":"` + l + `"}`
	for name, c := range map[string]struct {
		path, asked, signed string
		ok                  bool
	}{
		"the same list": {fresh, plain, plain, true}, "with the words it read": {fresh, withProfile, signed, true},
		"another list": {fresh, plain, strings.Replace(plain, l, o, 1), false}, "another, with the words": {fresh, withProfile, strings.Replace(signed, l, o, 1), false},
		"no list": {fresh, plain, `{"digest":"` + d + `"}`, false}, "an ordinary approve's": {approve, `{"digest":"` + d + `"}`, plain, false}, "another connection": {fresh, plain, strings.Replace(plain, d, o, 1), false},
	} {
		if got := GrantApproveAnswers(c.path, []byte(c.asked), []byte(c.signed)); got != c.ok {
			t.Errorf("signed, %s: answers %v", name, got)
		}
	}
}

// Invariant: the yes over the account a new sign-in landed on says that account's hash, on its own route alone: no route takes
// another's hash, or two, and the phone's answer is of the account the ask named
// Category: authority
// Attack: the list's hash where the account's belongs, both at once, or the account's on an approve; a phone that drew another account
// Refused: the ask isn't taken; the answer closes nothing
func TestTheAccountASignInLandedOnIsAskedAndAnsweredByItsHash(t *testing.T) {
	const grant = "/v1/accounts/t_acme/grants/grt_AbCdEfGh12345678"
	d, p, a, o, w := strings.Repeat("ab", 32), strings.Repeat("cd", 32), strings.Repeat("1f", 32), strings.Repeat("2e", 32), strings.Repeat("ef", 32)
	head, profile := `{"digest":"`+d+`"`, `,"kiff_profile":{"profile_sha256":"`+p+`"}`
	landed, list := `,"landed_sha256":"`+a+`"`, `,"with_sha256":"`+a+`"`
	// Each hash on each route: its own alone.
	takes := map[string]string{"/approve": "", "/connect-fresh": list, "/connect-landed": landed}
	for route, own := range takes {
		for name, said := range map[string]string{"none": "", "the list": list, "the account": landed, "both": landed + list} {
			for _, with := range []string{"", profile} {
				if got := GrantApproveAskable(grant+route, "t_acme", []byte(head+with+said+"}")); got != (said == own) {
					t.Errorf("%s with %s, profile %t: taken %v", route, name, with != "", got)
				}
			}
		}
	}
	for name, body := range map[string]string{
		"an empty one": head + `,"landed_sha256":""}`, "null": head + `,"landed_sha256":null}`, "its name": head + `,"landed_sha256":"Atelier"}`,
		"in capitals": head + `,"landed_sha256":"` + strings.ToUpper(a) + `"}`, "its name beside it": head + landed + `,"name":"Atelier"}`,
		"twice": head + landed + landed + "}", "out of order": `{"landed_sha256":"` + a + `","digest":"` + d + `"}`,
	} {
		if GrantApproveAskable(grant+"/connect-landed", "t_acme", []byte(body)) {
			t.Errorf("%s: taken", name)
		}
	}
	if GrantApproveAskable(strings.Replace(grant, "t_acme", "t_other", 1)+"/connect-landed", "t_acme", []byte(head+landed+"}")) {
		t.Error("another account's grant: taken")
	}
	words := `,"kiff_profile":{"profile_sha256":"` + p + `","words_sha256":"` + w + `"}`
	other := strings.Replace(landed, a, o, 1)
	for name, c := range map[string]struct {
		asked, signed string
		ok            bool
	}{
		"the same account": {head + landed + "}", head + landed + "}", true}, "with the words it read": {head + profile + landed + "}", head + words + landed + "}", true},
		"another account": {head + landed + "}", head + other + "}", false}, "another, with the words": {head + profile + landed + "}", head + words + other + "}", false},
		"the list's yes": {head + landed + "}", head + list + "}", false}, "an approve's": {head + landed + "}", head + "}", false},
		"another connection": {head + landed + "}", strings.Replace(head, d, o, 1) + landed + "}", false},
	} {
		if got := GrantApproveAnswers(grant+"/connect-landed", []byte(c.asked), []byte(c.signed)); got != c.ok {
			t.Errorf("signed, %s: answers %v", name, got)
		}
	}
}
