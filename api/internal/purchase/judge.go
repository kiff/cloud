package purchase

import "time"

// Pulled is what planque answered KIFF's pull of a case's pay
// (planque/purchase_result): the task's claim of what happened. It's never
// the fact: Stripe's card events are.
type Pulled struct {
	Outcome  string // submitted, ordered, not_ordered, issuer_check, unknown
	Last4    string
	OrderRef string
}

// Verdict is what reconciliation does with a case it pulled.
type Verdict string

const (
	// VerdictOrdered: the task says ordered and Stripe shows the money.
	VerdictOrdered Verdict = "ordered"
	// VerdictNotOrdered: the task says nothing was bought and no money
	// stands on the card.
	VerdictNotOrdered Verdict = "not_ordered"
	// VerdictWait: no settled answer yet, within the shop's delay: pull
	// again later.
	VerdictWait Verdict = "wait"
	// VerdictAsk: past the shop's delay with no settled answer (none, or the
	// task and Stripe disagree): the owner is asked "Did this happen?".
	VerdictAsk Verdict = "ask"
)

// Judge decides a pulled case: the task's claim against Stripe's money for
// the case's card (s), age since the pay was submitted, and the shop's delay
// (wait). Paid is never read on the task's word alone, nor not-paid while
// an authorization stands.
func Judge(p Pulled, s Settlement, age, wait time.Duration) (Verdict, string) {
	money := s.Authorized > 0 || s.Captured > 0
	switch {
	case p.Outcome == "ordered" && money:
		return VerdictOrdered, ""
	case (p.Outcome == "not_ordered" || p.Outcome == "issuer_check") && !money:
		ended := ""
		if p.Outcome == "issuer_check" {
			ended = EndedIssuerCheck
		}
		return VerdictNotOrdered, ended
	}
	if age < wait {
		return VerdictWait, ""
	}
	return VerdictAsk, ""
}
