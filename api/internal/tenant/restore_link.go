package tenant

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"strings"
	"time"
)

// An account deleted from the dashboard is restored, inside its grace window,
// by the link in the email sent at the deletion. The link carries a token:
// the account's id and 256 random bits. KIFF keeps only the token's SHA-256,
// on the account, and a restore takes it away in the same write that makes
// the account active again, so the link works once. It stops working when
// the grace window ends, once the sweep begins erasing, and when the account
// is restored any other way. A restore signs nobody in and makes no key: the
// person signs in as before, from a device the account approves.

// MetadataKeyRestoreLink is the SHA-256, in hex, of the token in the restore
// link the account's deletion email carries. Absent: no link restores it.
const MetadataKeyRestoreLink = "restore_link_sha256"

// restoreSecretBytes is the token's random part: 256 bits.
const restoreSecretBytes = 32

// ErrRestoreRefused: no account this link restores. It's the same whether
// the link was used, its window ended, the account is being erased, was
// deleted from the app, or doesn't exist, so the answer says none of these.
var ErrRestoreRefused = errors.New("tenant: this link restores no account")

// NewRestoreLink makes the token for an account's restore link and the hash
// KIFF keeps of it.
func NewRestoreLink(tenantID string) (token, hash string, err error) {
	if tenantID == "" || strings.Contains(tenantID, ".") {
		return "", "", errors.New("tenant: a restore link needs the account's id")
	}
	b := make([]byte, restoreSecretBytes)
	if _, err := rand.Read(b); err != nil {
		return "", "", err
	}
	token = tenantID + "." + base64.RawURLEncoding.EncodeToString(b)
	return token, RestoreLinkHash(token), nil
}

// RestoreLinkHash is the hash KIFF keeps of a restore link's token.
func RestoreLinkHash(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// ParseRestoreLink reads the account a restore link's token names: false
// for anything not shaped as NewRestoreLink makes it.
func ParseRestoreLink(token string) (tenantID string, ok bool) {
	id, secret, found := strings.Cut(token, ".")
	if !found || id == "" || len(id) > 64 || strings.ContainsAny(id, "/?#% ") {
		return "", false
	}
	b, err := base64.RawURLEncoding.DecodeString(secret)
	if err != nil || len(b) != restoreSecretBytes {
		return "", false
	}
	return id, true
}

// LinkRestorer restores an account by its link, in one write: only while it
// is deleted_pending, deleted from the dashboard or a key, not being erased,
// inside its grace window, and holding exactly hash; and it takes the hash
// away as it makes the account active. ErrRestoreRefused otherwise, with
// nothing changed.
type LinkRestorer interface {
	RestoreByLink(ctx context.Context, id, hash string, now time.Time) error
}

// restorableByLink is the rule RestoreByLink holds, on t as read.
func restorableByLink(t Tenant, hash string, now time.Time) bool {
	if t.Status != StatusDeletedPending || AppDeletion(t) {
		return false
	}
	if via, _ := t.Metadata[MetadataKeyDeletedVia].(string); via != DeletedViaWeb {
		return false
	}
	// The key's presence refuses, empty or not, as Postgres's NOT (metadata ? key).
	if _, intent := t.Metadata[MetadataKeyDeleteIntent]; intent {
		return false
	}
	if _, erasing := t.Metadata[MetadataKeyErasingAt]; erasing {
		return false
	}
	ends, _ := t.Metadata[MetadataKeyGraceWindowEnds].(string)
	if at, err := time.Parse(time.RFC3339, ends); err != nil || !now.Before(at) {
		return false
	}
	kept, _ := t.Metadata[MetadataKeyRestoreLink].(string)
	return kept != "" && len(kept) == len(hash) && kept == hash
}
