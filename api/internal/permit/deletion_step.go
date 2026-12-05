package permit

import (
	"slices"
	"time"
)

// DeletionStepType is the typ of KIFF's step in an account deleted from its
// dashboard: halt it, resume it on a restore, or erase it once the grace
// window has ended. It is signed with the permit key, so tafs cloud and
// planque check it against the keys they already trust, and a permit
// verifier refuses it, its typ not being Type, so it is never a permit.
const DeletionStepType = "kiff-deletion-step+jwt"

// DeletionStepLifetime is how long a step is good for.
const DeletionStepLifetime = 60 * time.Second

// The steps a deletion takes.
const (
	StepHalt   = "halt"
	StepResume = "resume"
	StepErase  = "erase"
)

// DeletionSteps are the steps, in the order an account goes through them.
var DeletionSteps = []string{StepHalt, StepResume, StepErase}

// DeletionStep is one step on one account, for one receiver (aud).
type DeletionStep struct {
	Iss    string `json:"iss"`
	Aud    string `json:"aud"`
	Iat    int64  `json:"iat"`
	Exp    int64  `json:"exp"`
	Jti    string `json:"jti"`
	Tenant string `json:"tenant"`
	Step   string `json:"step"`
}

// SignDeletionStep returns KIFF's step, from iss at now, for aud to take on
// tenant.
func (k Key) SignDeletionStep(iss, aud, tenant, step string, now time.Time) (string, error) {
	if aud == "" || tenant == "" || !slices.Contains(DeletionSteps, step) {
		return "", ErrInvalidToken
	}
	return k.sign(DeletionStepType, DeletionStep{Iss: iss, Aud: aud, Iat: now.Unix(), Exp: now.Add(DeletionStepLifetime).Unix(),
		Jti: NewJTI(), Tenant: tenant, Step: step})
}

// VerifyDeletionStep checks a step against KIFF's keys, its issuer, its
// lifetime (at most DeletionStepLifetime, not yet expired) and the account
// it names, and returns it. KIFF's read-back of an account's deletion state
// takes only this: never a permit, nor any other token.
func VerifyDeletionStep(token, iss, tenant string, keys []PublicKey, now time.Time) (DeletionStep, error) {
	var s DeletionStep
	if err := verify(token, DeletionStepType, keys, &s); err != nil {
		return DeletionStep{}, err
	}
	if s.Iss != iss || s.Tenant == "" || s.Tenant != tenant || s.Aud == "" || s.Jti == "" || !slices.Contains(DeletionSteps, s.Step) ||
		s.Exp < s.Iat || time.Duration(s.Exp-s.Iat)*time.Second > DeletionStepLifetime || now.Unix() >= s.Exp {
		return DeletionStep{}, ErrInvalidToken
	}
	return s, nil
}
