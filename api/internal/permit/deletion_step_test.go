package permit_test

import (
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/permit"
)

// KIFF's deletion step is bound to one step on one account for one receiver,
// for a minute: it verifies with KIFF's keys for that account until it
// expires, and nothing else passes for it, not a permit or a run grant signed
// with the same key, nor another account's step.
func TestDeletionStep(t *testing.T) {
	now := time.Date(2026, 12, 5, 15, 0, 0, 0, time.UTC)
	const iss, aud = "https://api.kiff.dev", "https://cloud.tafs.kiff.dev/v1/kiff-deletion"
	key, other := newKey(t, "k2"), newKey(t, "kx")
	keys := []permit.PublicKey{key.Public()}

	tok, err := key.SignDeletionStep(iss, aud, "ten_1", permit.StepHalt, now)
	if err != nil {
		t.Fatal(err)
	}
	s, err := permit.VerifyDeletionStep(tok, iss, "ten_1", keys, now.Add(59*time.Second))
	if err != nil {
		t.Fatal(err)
	}
	if s.Aud != aud || s.Tenant != "ten_1" || s.Step != permit.StepHalt || s.Exp-s.Iat != 60 || s.Jti == "" {
		t.Fatalf("claims: %+v", s)
	}

	refused := map[string]func() error{
		"expired": func() error {
			_, err := permit.VerifyDeletionStep(tok, iss, "ten_1", keys, now.Add(60*time.Second))
			return err
		},
		"another account": func() error {
			_, err := permit.VerifyDeletionStep(tok, iss, "ten_2", keys, now)
			return err
		},
		"another issuer": func() error {
			_, err := permit.VerifyDeletionStep(tok, "https://other.example", "ten_1", keys, now)
			return err
		},
		"a key KIFF doesn't publish": func() error {
			t2, _ := other.SignDeletionStep(iss, aud, "ten_1", permit.StepHalt, now)
			_, err := permit.VerifyDeletionStep(t2, iss, "ten_1", keys, now)
			return err
		},
		"a run grant with the same key": func() error {
			t2, _, _ := key.SignRunGrant(iss, "ten_1", "agt_1", "sub_1", now)
			_, err := permit.VerifyDeletionStep(t2, iss, "ten_1", keys, now)
			return err
		},
		"a halt confirm with the same key": func() error {
			t2, _ := key.SignHaltConfirm(iss, "ten_1", "", now, now)
			_, err := permit.VerifyDeletionStep(t2, iss, "ten_1", keys, now)
			return err
		},
	}
	for name, f := range refused {
		if err := f(); !errors.Is(err, permit.ErrInvalidToken) {
			t.Errorf("%s: %v", name, err)
		}
	}
	// A step is never a permit.
	if _, err := permit.VerifyPermit(tok, keys, now); !errors.Is(err, permit.ErrInvalidToken) {
		t.Errorf("a step taken as a permit: %v", err)
	}
	// Only the three steps, for a named receiver and account.
	for _, bad := range [][3]string{{aud, "ten_1", "delete"}, {"", "ten_1", permit.StepErase}, {aud, "", permit.StepErase}} {
		if _, err := key.SignDeletionStep(iss, bad[0], bad[1], bad[2], now); err == nil {
			t.Errorf("signed %v", bad)
		}
	}
}
