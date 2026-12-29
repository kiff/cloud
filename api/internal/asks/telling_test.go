package asks

import (
	"testing"
	"time"
)

// Invariant: an ask that went on to another phone is told as over once, however somebody ends it, and no other ask is
func TestAnAskThatWentOnIsToldAsOver(t *testing.T) {
	now := time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC)
	for name, end := range map[string]func(s Store, a Ask) error{
		"a yes": func(s Store, a Ask) error {
			_, _, err := s.Close(t.Context(), a.ID, a.Phone, a.Method, a.Path, a.BodySHA256, now)
			return err
		},
		"a no": func(s Store, a Ask) error { _, err := s.Decline(t.Context(), a.ID, a.Tenant, a.Phone, now); return err },
		"a cancel": func(s Store, a Ask) error {
			_, err := s.Cancel(t.Context(), a.ID, a.Tenant, a.Computer, now)
			return err
		},
		"a phone removed": func(s Store, a Ask) error { _, err := s.EndFor(t.Context(), a.Tenant, a.Phone, now); return err },
		"a computer removed": func(s Store, a Ask) error {
			_, err := s.EndFor(t.Context(), a.Tenant, a.Computer, now)
			return err
		},
		"stale": func(s Store, a Ask) error { _, err := s.Stale(t.Context(), a.ID, a.Tenant, a.Phone, now); return err },
	} {
		t.Run(name, func(t *testing.T) {
			var told []string
			s := Telling(NewMemoryStore(), func(a Ask) { told = append(told, a.ID) })
			for _, from := range []string{"", "ask_before"} {
				a := Ask{ID: NewID(), Tenant: "t1", Subject: "u_ana", Computer: "dev_mac" + from, Phone: "dev_phone", Service: ServicePlanque, Method: "POST", Path: "/x" + from,
					BodySHA256: BodySHA256(nil), CreatedAt: now, ExpiresAt: now.Add(Lifetime), From: from}
				if err := s.Open(t.Context(), a, now); err != nil {
					t.Fatal(err)
				}
				// Another request's answer ends nothing.
				if _, done, err := s.Close(t.Context(), a.ID, a.Phone, a.Method, "/other", a.BodySHA256, now); err != nil || done {
					t.Fatal(done, err)
				}
				if err := end(s, a); err != nil {
					t.Fatal(err)
				}
				_ = end(s, a) // it's over already
				if want := map[string]int{"": 0, "ask_before": 1}[from]; len(told) != want {
					t.Errorf("after one from %q: told %v", from, told)
				}
			}
		})
	}
}
