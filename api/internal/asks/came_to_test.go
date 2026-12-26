package asks

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/signedroutes"
)

// signedAskOf opens an ask of service's, closes it by its phone, and marks its act as begun: its slip, "" for KIFF's own.
func signedAskOf(t *testing.T, s Store, id, service string, now time.Time) string {
	t.Helper()
	ctx := context.Background()
	a := ask(id, "dev_"+id, now)
	a.Service = service
	if err := s.Open(ctx, a, now); err != nil {
		t.Fatal(err)
	}
	c := Closer{Store: s}
	if got, err := c.CloseAsk(ctx, id, "t1", "dev_phone", service, a.Method, a.Path, a.BodySHA256, now); err != nil || got != ClosedDone {
		t.Fatalf("closing %s: %s %v", id, got, err)
	}
	slip, err := c.ActingAsk(ctx, id, service, service != ServiceKIFF)
	if err != nil || (slip == "") != (service == ServiceKIFF) {
		t.Fatalf("the slip of %s's act: %q %v", service, slip, err)
	}
	return slip
}

// Invariant: what an ask's act came to is written once, by whoever acted, while the act may still run
// Category: truth, and authority
// Attack: another service's slip, another ask's, another phone or account, a second use or a late one makes a computer read
// that what was refused was done
// Refused: nothing is written, and what stood stands
func TestOnlyWhoeverActedSaysWhatAYesCameTo(t *testing.T) {
	ctx := context.Background()
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			t0 := time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)
			s := mk()
			c := Closer{Store: s}
			slips := map[string]string{}
			for id, service := range map[string]string{"tafs": ServiceTafs, "gateway": ServiceGateway, "planque": ServicePlanque, "kiff": ServiceKIFF} {
				slips[id] = signedAskOf(t, s, id, service, t0)
			}
			reads := func(id string, now time.Time) string {
				t.Helper()
				a, err := s.Get(ctx, id, now)
				if err != nil {
					t.Fatal(err)
				}
				return a.CameToAt(now)
			}
			for _, try := range []struct {
				why, ask, tenant, phone, slip string
				at                            time.Duration
			}{
				{"no slip", "tafs", "t1", "dev_phone", "", 0},
				{"the gateway's slip", "tafs", "t1", "dev_phone", slips["gateway"], 0},
				{"another phone", "tafs", "t1", "dev_other", slips["tafs"], 0},
				{"another account", "tafs", "t2", "dev_phone", slips["tafs"], 0},
				{"planque's key", "tafs", "t1", "", slips["tafs"], 0},
				{"a phone on planque's", "planque", "t1", "dev_phone", slips["planque"], 0},
				{"a phone on KIFF's own", "kiff", "t1", "dev_phone", "", 0},
				{"planque's key on KIFF's own", "kiff", "t1", "", "", 0},
				{"no such ask", "none", "t1", "dev_phone", slips["tafs"], 0},
				{"too late", "tafs", "t1", "dev_phone", slips["tafs"], ActingFor},
			} {
				if kept, err := c.SlipAsk(ctx, try.ask, try.tenant, try.phone, try.slip, 200, t0.Add(try.at)); err != nil || kept {
					t.Errorf("%s was taken: %v %v", try.why, kept, err)
				}
			}
			for id := range slips {
				if got := reads(id, t0); got != CameToActing {
					t.Errorf("%s reads %q while its act runs", id, got)
				}
			}
			for id, phone := range map[string]string{"tafs": "dev_phone", "gateway": "dev_phone", "planque": ""} {
				if kept, err := c.SlipAsk(ctx, id, "t1", phone, slips[id], 409, t0); err != nil || !kept {
					t.Errorf("%s's own slip: %v %v", id, kept, err)
				}
				// Once: what was refused is never called taken after.
				if kept, _ := c.SlipAsk(ctx, id, "t1", phone, slips[id], 200, t0); kept || reads(id, t0) != CameToRefused {
					t.Errorf("%s: a second use was taken (%v), it reads %q", id, kept, reads(id, t0))
				}
				if slip, err := c.ActingAsk(ctx, id, map[string]string{"tafs": ServiceTafs, "gateway": ServiceGateway, "planque": ServicePlanque}[id], true); err != nil || slip != "" {
					t.Errorf("%s went back to acting: %q %v", id, slip, err)
				}
			}
			if err := c.SaidAsk(ctx, "kiff", "t1", 200, t0); err != nil || reads("kiff", t0) != CameToTaken {
				t.Errorf("KIFF's own act reads %q, %v", reads("kiff", t0), err)
			}
			// It counts toward nothing: a refused act pauses no computer.
			if p, err := s.Paused(ctx, "t1", "dev_tafs", t0); err != nil || p {
				t.Errorf("a refused act paused its computer: %v %v", p, err)
			}
		})
	}
}

// An act nobody spoke of in time isn't known, and an ask that nobody was to speak of says nothing.
func TestAnActNobodySpokeOfIsntKnown(t *testing.T) {
	ctx := context.Background()
	for name, mk := range stores(t) {
		t.Run(name, func(t *testing.T) {
			t0 := time.Date(2026, 12, 24, 19, 0, 0, 0, time.UTC)
			s := mk()
			signedAskOf(t, s, "a1", ServiceTafs, t0)
			for at, want := range map[time.Duration]string{ActingFor - time.Second: CameToActing, ActingFor: CameToUnknown, 24 * time.Hour: CameToUnknown} {
				if a, err := s.Get(ctx, "a1", t0.Add(at)); err != nil || a.CameToAt(t0.Add(at)) != want {
					t.Errorf("after %v: %q %v, want %q", at, a.CameToAt(t0.Add(at)), err, want)
				}
			}
			b := ask("b1", "dev_b", t0)
			if err := s.Open(ctx, b, t0); err != nil {
				t.Fatal(err)
			}
			if slip, err := (Closer{Store: s}).ActingAsk(ctx, "b1", ServiceKIFF, true); err != nil || slip != "" {
				t.Errorf("an open ask got a slip: %q %v", slip, err)
			}
			if got, err := (Closer{Store: s}).CloseAsk(ctx, "b1", "t1", "dev_phone", ServiceKIFF, b.Method, b.Path, b.BodySHA256, t0); err != nil || got != ClosedDone {
				t.Fatal(got, err)
			}
			if a, _ := s.Get(ctx, "b1", t0); a.CameToAt(t0) != "" {
				t.Errorf("an ask nobody speaks of reads %q", a.CameToAt(t0))
			}
		})
	}
}

// A fault may have acted before it broke, so it's never said to have done nothing.
func TestOnlyARefusalSaysThatNothingWasDone(t *testing.T) {
	for status, want := range map[int]string{200: CameToTaken, 204: CameToTaken, 302: CameToUnknown, 400: CameToRefused, 409: CameToRefused, 499: CameToRefused, 500: CameToUnknown, 503: CameToUnknown, 0: CameToUnknown} {
		if got := CameToOf(status); got != want {
			t.Errorf("%d is %q, want %q", status, got, want)
		}
	}
	if ActingFor != auth.DeviceGrantLife {
		t.Errorf("an act may be spoken of for %v, and its grant lives %v", ActingFor, auth.DeviceGrantLife)
	}
}

// Every act a phone may be asked for has somebody who says what it came to: KIFF in its own policy or handler, and each other
// service by its slip. A route added for a service that nobody named here is red.
func TestEveryAskableActHasWhoSaysWhatItCameTo(t *testing.T) {
	says := map[string]bool{ServiceKIFF: true, ServiceTafs: true, ServiceGateway: true, ServicePlanque: true}
	n := 0
	for _, r := range signedroutes.All {
		if !r.Ask.Is(signedroutes.AskYes) {
			continue
		}
		n++
		if !says[r.Service] {
			t.Errorf("%s %s: nobody says what it came to", r.Service, r.Pattern)
		}
	}
	if n == 0 {
		t.Error("no askable act was read")
	}
}
