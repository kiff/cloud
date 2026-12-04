package appstore

import (
	"crypto/sha256"
	"encoding/hex"
	"log/slog"
)

// TransactionRef is how a store transaction is named in the logs: the first
// 12 hex digits of its id's SHA-256, never the id. Play's id is the purchase
// token itself, a credential, so no store's id is ever logged whole; the
// stores and the ledger keep the full id, and a log line is matched to it by
// hashing the stored id the same way.
func TransactionRef(id string) string {
	sum := sha256.Sum256([]byte(id))
	return hex.EncodeToString(sum[:])[:12]
}

// transactionRef is the log field for a transaction: transaction_ref.
func transactionRef(id string) slog.Attr {
	return slog.String("transaction_ref", TransactionRef(id))
}
