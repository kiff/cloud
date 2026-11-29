package purchase

import (
	"testing"
	"time"
)

// Stripe's money is the fact, the task's report a claim: ordered only when
// both agree, not ordered only with no money standing, and anything else
// waits, then asks the owner.
func TestJudge(t *testing.T) {
	none := Settlement{Money: MoneyNone}
	authorized := Settlement{Money: MoneyAuthorized, Authorized: 250}
	captured := Settlement{Money: MoneyCaptured, Authorized: 250, Captured: 250}
	reversed := Settlement{Money: MoneyReversed}
	const wait = 10 * time.Minute
	cases := []struct {
		name  string
		p     Pulled
		s     Settlement
		age   time.Duration
		want  Verdict
		ended string
	}{
		{"ordered and authorized", Pulled{Outcome: "ordered"}, authorized, time.Minute, VerdictOrdered, ""},
		{"ordered and captured", Pulled{Outcome: "ordered"}, captured, time.Hour, VerdictOrdered, ""},
		{"not ordered, no money", Pulled{Outcome: "not_ordered"}, none, time.Minute, VerdictNotOrdered, ""},
		{"not ordered, reversed", Pulled{Outcome: "not_ordered"}, reversed, time.Minute, VerdictNotOrdered, ""},
		{"the issuer's check", Pulled{Outcome: "issuer_check"}, none, time.Minute, VerdictNotOrdered, EndedIssuerCheck},
		{"ordered, Stripe shows nothing, early", Pulled{Outcome: "ordered"}, none, time.Minute, VerdictWait, ""},
		{"ordered, Stripe shows nothing, late", Pulled{Outcome: "ordered"}, none, time.Hour, VerdictAsk, ""},
		{"not ordered but authorized, late", Pulled{Outcome: "not_ordered"}, authorized, time.Hour, VerdictAsk, ""},
		{"the issuer's check but authorized, late", Pulled{Outcome: "issuer_check"}, authorized, time.Hour, VerdictAsk, ""},
		{"submitted, early", Pulled{Outcome: "submitted"}, none, time.Minute, VerdictWait, ""},
		{"submitted, late, money standing", Pulled{Outcome: "submitted"}, captured, time.Hour, VerdictAsk, ""},
		{"unknown, late", Pulled{Outcome: "unknown"}, none, time.Hour, VerdictAsk, ""},
		{"unknown, early: asked now", Pulled{Outcome: "unknown"}, none, time.Minute, VerdictAsk, ""},
		{"never started, no money", Pulled{Outcome: "not_started"}, none, time.Minute, VerdictNotOrdered, ""},
		{"never started, yet money stands, late", Pulled{Outcome: "not_started"}, authorized, time.Hour, VerdictAsk, ""},
	}
	for _, c := range cases {
		got, ended := Judge(c.p, c.s, c.age, wait)
		if got != c.want || ended != c.ended {
			t.Errorf("%s: %s %q, want %s %q", c.name, got, ended, c.want, c.ended)
		}
	}
}
