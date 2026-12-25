package auth

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"strings"
	"time"
)

// Pair is one of the two requests a person signed under one fingerprint
// (kiff.requests.v1, RequestsMessage): which two, by their messages' hashes,
// and which of them this is.
//
// Each half is checked by the service it's for, and either may come first.
// Where one may only follow the other, the service that checked the first
// says so (Take), and the second is held to it (OtherTaken).
type Pair struct {
	tenant, person, session, at string
	own, other                  string // sha256 hex of each request's own message
}

// PairOf is the pair a request was signed in, and false when it was signed
// alone. header is the request's DeviceSignatureHeader or its
// PasskeyAssertionHeader, which the caller has verified.
func PairOf(id Identity, method, uri, bodySHA256, header string) (Pair, bool) {
	at, other := "", ""
	if h, err := parseSignatureHeader(header); err == nil {
		at, other = h.At, h.With
	} else if h, err := parsePasskeyHeader(header); err == nil {
		at, other = h.At, h.With
	}
	if other == "" {
		return Pair{}, false
	}
	own := sha256.Sum256(requestMessage(id.Tenant, method, uri, bodySHA256, at))
	return Pair{tenant: id.Tenant, person: id.Subject, session: id.DeviceSessionID, at: at, own: hex.EncodeToString(own[:]), other: other}, true
}

// takenID is the record that half, of these two requests, was taken. It names
// both, so a request taken alone, or with a third, is never this one.
func (p Pair) takenID(half string) []byte {
	sum := sha256.Sum256([]byte(strings.Join([]string{"kiff.request.taken.v1", p.person, p.session,
		string(RequestsMessage(p.tenant, p.at, p.own, p.other)), half}, "\n")))
	return sum[:]
}

// Take records that this request was taken: its signature checked, and
// nothing about it refused. It's kept for as long as the other can verify.
func (p Pair) Take(ctx context.Context, made SignedRequests, now time.Time) error {
	_, err := made.Use(ctx, p.takenID(p.own), now, now.Add(2*MaxAnswerSkew))
	return err
}

// OtherTaken reports whether the request signed with this one was taken.
func (p Pair) OtherTaken(ctx context.Context, made SignedRequests, now time.Time) (bool, error) {
	return made.Seen(ctx, p.takenID(p.other), now)
}
