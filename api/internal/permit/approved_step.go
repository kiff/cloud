package permit

import "time"

// ApprovedStepType is the typ of KIFF's word that a person approved a draft, by a yes KIFF verified. It is signed with the permit
// key, so tafs cloud checks it against the keys it already trusts, and a permit verifier refuses it, its typ not being Type.
const ApprovedStepType = "kiff-approved-step+jwt"

// ApprovedStep says to one receiver (aud) that there's an approval to read: Draft's, of one account. It's no order and carries nothing
// of what was approved: the receiver reads how the draft stands from KIFF, with this same step, and acts on that.
type ApprovedStep struct {
	Iss    string `json:"iss"`
	Aud    string `json:"aud"`
	Iat    int64  `json:"iat"`
	Exp    int64  `json:"exp"`
	Jti    string `json:"jti"`
	Tenant string `json:"tenant"`
	Draft  string `json:"draft"`
}

// SignApprovedStep returns KIFF's step, from iss at now, for aud to take on tenant's draft. It's good for as long as a deletion's step
// is (DeletionStepLifetime).
func (k Key) SignApprovedStep(iss, aud, tenant, draft string, now time.Time) (string, error) {
	if aud == "" || tenant == "" || draft == "" {
		return "", ErrInvalidToken
	}
	return k.sign(ApprovedStepType, ApprovedStep{Iss: iss, Aud: aud, Iat: now.Unix(), Exp: now.Add(DeletionStepLifetime).Unix(), Jti: NewJTI(), Tenant: tenant, Draft: draft})
}

// VerifyApprovedStep checks a step against KIFF's keys, its issuer, its lifetime and the account it names, and returns it. KIFF's read
// of an approved draft takes only this: never a permit, a resume's step nor any other token.
func VerifyApprovedStep(token, iss, tenant string, keys []PublicKey, now time.Time) (ApprovedStep, error) {
	var s ApprovedStep
	if err := verify(token, ApprovedStepType, keys, &s); err != nil {
		return ApprovedStep{}, err
	}
	if s.Iss != iss || s.Tenant == "" || s.Tenant != tenant || s.Draft == "" || s.Aud == "" || s.Jti == "" ||
		s.Exp < s.Iat || time.Duration(s.Exp-s.Iat)*time.Second > DeletionStepLifetime || now.Unix() >= s.Exp {
		return ApprovedStep{}, ErrInvalidToken
	}
	return s, nil
}
