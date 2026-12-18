package auth

import (
	"context"
	"errors"
	"time"
)

// OpsRelyingParty is the relying party an operator's money write in /ops is
// approved under: KIFF's passkeys (RP ID kiff.dev), in a browser on the
// console's own origin, app.kiff.dev. A ceremony on any other origin, the
// apps' included, doesn't count here.
var OpsRelyingParty = RelyingParty{ID: KiffRelyingParty.ID, Origins: []string{"https://app.kiff.dev"}}

// ErrOpsPasskey is a money write in /ops without a fresh approval from one
// of the operator's own account passkeys.
var ErrOpsPasskey = errors.New("auth: this needs a fresh approval with your passkey")

// VerifyOpsPasskey checks a money write in /ops: header (PasskeyAssertionHeader)
// is one of the operator's own passkeys registered for their account (never a
// computer's own, never another person's, never removed), approving exactly
// this request (kiff.request.v1 over the operator's account, method, uri and
// body hash) within MaxAnswerSkew of now, through VerifyAssertion's checks
// (user verified, rpIdHash, challenge, origin, signature). It approves one
// request: a header approving two ("with=") is refused.
//
// It answers the replay identity and when the approval can no longer verify:
// the caller records it as used (SignedRequests.Use) before it writes, so an
// approval is spent once, on one process or many.
func VerifyOpsPasskey(ctx context.Context, store PasskeyStore, rp RelyingParty, id Identity, method, uri, bodySHA256, header string, now time.Time) (used []byte, validUntil time.Time, err error) {
	if store == nil || id.Tenant == "" || id.Subject == "" || header == "" {
		return nil, time.Time{}, ErrOpsPasskey
	}
	h, err := parsePasskeyHeader(header)
	if err != nil || h.With != "" {
		return nil, time.Time{}, ErrOpsPasskey
	}
	at, err := time.Parse(time.RFC3339, h.At)
	if err != nil {
		return nil, time.Time{}, ErrOpsPasskey
	}
	if d := now.Sub(at); d > MaxAnswerSkew || d < -MaxAnswerSkew {
		return nil, time.Time{}, ErrOpsPasskey
	}
	credential, err := b64url(h.Assertion.CredentialID)
	if err != nil || len(credential) == 0 {
		return nil, time.Time{}, ErrOpsPasskey
	}
	key, err := store.Find(ctx, id.Tenant, credential)
	if errors.Is(err, ErrPasskeyNotFound) {
		return nil, time.Time{}, ErrOpsPasskey
	}
	if err != nil {
		return nil, time.Time{}, err
	}
	// A passkey in its hold approves nothing, here as everywhere.
	if !key.Approves(now) || key.Subject != id.Subject || key.DeviceID != "" {
		return nil, time.Time{}, ErrOpsPasskey
	}
	ok, _, err := VerifyAssertion(rp, key.Passkey, id.Tenant, h.Assertion, requestMessage(id.Tenant, method, uri, bodySHA256, h.At))
	if err != nil {
		return nil, time.Time{}, errors.Join(ErrOpsPasskey, err)
	}
	if err := store.SetSignCount(ctx, id.Tenant, key.ID, ok.SignCount, ok.Synced); err != nil {
		return nil, time.Time{}, err
	}
	return ok.Used, at.Add(MaxAnswerSkew), nil
}
