package permit

import "time"

// ResumeStepType is the typ of KIFF's word that a person resumed an agent, or
// their whole account, by a signature KIFF took. It is signed with the permit
// key, so tafs cloud checks it against the keys it already trusts, and a
// permit verifier refuses it, its typ not being Type.
const ResumeStepType = "kiff-resume-step+jwt"

// ResumeStep says that a halt was lifted, to one receiver (aud): Agent's own,
// or with none the whole account's. It carries no hour: the receiver reads
// where the halt stands from KIFF, with this same step, and acts on that.
type ResumeStep struct {
	Iss    string `json:"iss"`
	Aud    string `json:"aud"`
	Iat    int64  `json:"iat"`
	Exp    int64  `json:"exp"`
	Jti    string `json:"jti"`
	Tenant string `json:"tenant"`
	Agent  string `json:"agent,omitempty"`
}

// SignResumeStep returns KIFF's step, from iss at now, for aud to take on
// tenant's agent ("" is the whole account). It's good for as long as a
// deletion's step is (DeletionStepLifetime).
func (k Key) SignResumeStep(iss, aud, tenant, agent string, now time.Time) (string, error) {
	if aud == "" || tenant == "" {
		return "", ErrInvalidToken
	}
	return k.sign(ResumeStepType, ResumeStep{Iss: iss, Aud: aud, Iat: now.Unix(), Exp: now.Add(DeletionStepLifetime).Unix(), Jti: NewJTI(), Tenant: tenant, Agent: agent})
}

// VerifyResumeStep checks a step against KIFF's keys, its issuer, its
// lifetime and the account it names, and returns it. KIFF's read-back of a
// halt takes only this: never a permit, a deletion's step nor any other token.
func VerifyResumeStep(token, iss, tenant string, keys []PublicKey, now time.Time) (ResumeStep, error) {
	var s ResumeStep
	if err := verify(token, ResumeStepType, keys, &s); err != nil {
		return ResumeStep{}, err
	}
	if s.Iss != iss || s.Tenant == "" || s.Tenant != tenant || s.Aud == "" || s.Jti == "" ||
		s.Exp < s.Iat || time.Duration(s.Exp-s.Iat)*time.Second > DeletionStepLifetime || now.Unix() >= s.Exp {
		return ResumeStep{}, ErrInvalidToken
	}
	return s, nil
}
