package purchase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// A shop KIFF knows: for each site and seller the account bought from, the
// issuer's merchant identities it has seen on a settled, reconciled order (a
// network merchant id and an acquiring institution), and those the owner
// allowed. A marketplace's sellers are each their own key, and a key holds a
// set, so a shop with two acquirers is two entries, never one pin.
//
// An authorization at a key with entries must be one of them: any other is
// declined (DeclineMerchant) and asked of the owner, whose yes, signed with
// the approval key, adds it. A key with none is a first purchase there: the
// case's name, country and category hold it, as before. Entries are learned
// only from a key's first settled, reconciled order, never from an
// authorization alone and never added silently later; each change is kept
// in purchase.merchant_changes (who, when, from which case).
//
// An identity is its network merchant id and its acquirer. One with no
// network id is never learned, asked about or allowed, and at a key with
// entries it's a mismatch. An empty acquirer alone is kept as it is: the
// issuer may leave network data out, and then the same shop sends none
// each time, so it matches only an entry learned or allowed without one.
//
// Learning runs from the reconciler's ordered verdict only (money and the
// shop's answer agreeing). A case the owner settled as ordered by hand
// ("Did this happen?") teaches nothing: its key stays a first purchase's.

// MerchantID is one issuer identity of a shop.
type MerchantID struct {
	NetworkID string `json:"network_id"`
	Acquirer  string `json:"acquirer"`
}

// MerchantKey is the site and seller a case buys from: the site in lower
// case, the seller as its folded name.
type MerchantKey struct {
	Site   string `json:"site"`
	Seller string `json:"seller"`
}

// KeyOf is c's merchant key.
func KeyOf(c Case) MerchantKey {
	seller := c.Merchant.Match.NameKey
	if seller == "" {
		seller = Fold(c.Merchant.Name)
	}
	return MerchantKey{Site: strings.ToLower(strings.TrimSpace(c.Merchant.Site)), Seller: seller}
}

// MerchantAsk is an authorization declined because its merchant identity
// isn't one KIFF knows for the key: the owner's question, with the
// descriptor the issuer named, until they allow it.
type MerchantAsk struct {
	ID         string      `json:"id"`
	Key        MerchantKey `json:"key"`
	Merchant   MerchantID  `json:"merchant"`
	Descriptor string      `json:"descriptor"`
	CaseID     string      `json:"case_id"`
	Version    int         `json:"version"`
	State      string      `json:"state"`
	At         time.Time   `json:"at"`
}

// Merchant ask states.
const (
	AskPending = "pending"
	AskAllowed = "allowed"
)

// Who changed a key's set.
const (
	ChangeLearned = "learned"
	ChangeAllowed = "allowed"
)

// ErrNoAsk: no pending merchant ask by that id for the account.
var ErrNoAsk = errors.New("purchase: no such merchant ask pending")

// askID is the ask's id for a key and identity: the same mismatch asks once.
func askID(tenant string, k MerchantKey, m MerchantID) string {
	h := sha256.Sum256([]byte(strings.Join([]string{tenant, k.Site, k.Seller, m.NetworkID, m.Acquirer}, "\x00")))
	return "pma_" + hex.EncodeToString(h[:12])
}

// AllowLine is the line the owner signs, with the approval key, to allow an
// ask's merchant identity for its key.
func AllowLine(tenant string, a MerchantAsk) string {
	return strings.Join([]string{"merchant", tenant, a.ID, a.Key.Site, a.Key.Seller, a.Merchant.NetworkID, a.Merchant.Acquirer}, ":")
}

// knownCheck is the live check of an authorization against its key's set,
// in the authorization's transaction: ok when the key has no entries yet
// (a first purchase there) or the authorization's identity is one of them.
// A mismatch records the owner's ask, once.
func knownCheck(ctx context.Context, tx pgx.Tx, r Row, a Auth, now time.Time) (bool, error) {
	k := KeyOf(r.Case)
	rows, err := tx.Query(ctx, `SELECT network_id, acquirer FROM purchase.known_merchants WHERE tenant_id = $1 AND site = $2 AND seller = $3`,
		r.Case.Tenant, k.Site, k.Seller)
	if err != nil {
		return false, err
	}
	var known []MerchantID
	for rows.Next() {
		var m MerchantID
		if err := rows.Scan(&m.NetworkID, &m.Acquirer); err != nil {
			rows.Close()
			return false, err
		}
		known = append(known, m)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return false, err
	}
	if len(known) == 0 {
		return true, nil
	}
	got := MerchantID{NetworkID: oneLine(a.MerchantNetworkID, 64), Acquirer: oneLine(a.Acquirer, 64)}
	// No network merchant id is no identity: at a key KIFF knows it's a
	// mismatch, never a match, and there's nothing for the owner to allow.
	if got.NetworkID == "" {
		return false, nil
	}
	for _, m := range known {
		if m == got {
			return true, nil
		}
	}
	_, err = tx.Exec(ctx, `INSERT INTO purchase.merchant_asks (ask_id, tenant_id, site, seller, network_id, acquirer, descriptor, case_id, version, state, at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, 'pending', $10) ON CONFLICT (ask_id) DO NOTHING`,
		askID(r.Case.Tenant, k, got), r.Case.Tenant, k.Site, k.Seller, got.NetworkID, got.Acquirer, oneLine(a.MerchantName, 100), r.Case.CaseID, r.Case.Version, now)
	return false, err
}

// LearnMerchant keeps the merchant identity of a case's approved
// authorization for its key, when the case settled ordered with exactly the
// money captured and no exception, and only while the key has no entries:
// a key learns from its first settled, reconciled order, never later.
// Reports whether it learned.
func (s *Store) LearnMerchant(ctx context.Context, tenant, caseID string, version int, money Settlement) (bool, error) {
	if money.Money != MoneyCaptured || money.Exception {
		return false, nil
	}
	r, err := s.Get(ctx, tenant, caseID, version)
	if err != nil {
		return false, err
	}
	if r.Outcome != OutcomeOrdered {
		return false, nil
	}
	k := KeyOf(r.Case)
	if k.Site == "" || k.Seller == "" {
		return false, nil
	}
	learned := false
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var m MerchantID
		var descriptor string
		err := tx.QueryRow(ctx, `SELECT merchant_network_id, acquirer, merchant_name FROM purchase.authorizations
			WHERE tenant_id = $1 AND case_id = $2 AND version = $3 AND approved ORDER BY at LIMIT 1`, tenant, caseID, version).Scan(&m.NetworkID, &m.Acquirer, &descriptor)
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		// No network merchant id is nothing to learn: the key stays a first
		// purchase's (name, country and category).
		if m.NetworkID == "" {
			return nil
		}
		// One learner per key at a time; then only an empty key learns.
		if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext($1))`, tenant+"|"+k.Site+"|"+k.Seller); err != nil {
			return err
		}
		tag, err := tx.Exec(ctx, `INSERT INTO purchase.known_merchants (tenant_id, site, seller, network_id, acquirer, descriptor, at)
			SELECT $1, $2, $3, $4, $5, $6, $7
			WHERE NOT EXISTS (SELECT 1 FROM purchase.known_merchants WHERE tenant_id = $1 AND site = $2 AND seller = $3)`,
			tenant, k.Site, k.Seller, m.NetworkID, m.Acquirer, descriptor, s.now())
		if err != nil || tag.RowsAffected() == 0 {
			return err
		}
		learned = true
		return changed(ctx, tx, tenant, k, m, ChangeLearned, "kiff", caseID, version, s.now())
	})
	return learned, err
}

// changed keeps one change of a key's set: what was added, how, by whom,
// from which case, and when.
func changed(ctx context.Context, tx pgx.Tx, tenant string, k MerchantKey, m MerchantID, how, by, caseID string, version int, at time.Time) error {
	_, err := tx.Exec(ctx, `INSERT INTO purchase.merchant_changes (tenant_id, site, seller, network_id, acquirer, change, by_whom, case_id, version, at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`, tenant, k.Site, k.Seller, m.NetworkID, m.Acquirer, how, by, caseID, version, at)
	return err
}

// MerchantAsks are the account's pending merchant asks, newest first.
func (s *Store) MerchantAsks(ctx context.Context, tenant string) ([]MerchantAsk, error) {
	rows, err := s.Pool.Query(ctx, `SELECT ask_id, site, seller, network_id, acquirer, descriptor, case_id, version, state, at FROM purchase.merchant_asks
		WHERE tenant_id = $1 AND state = 'pending' ORDER BY at DESC LIMIT 50`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MerchantAsk
	for rows.Next() {
		var a MerchantAsk
		if err := rows.Scan(&a.ID, &a.Key.Site, &a.Key.Seller, &a.Merchant.NetworkID, &a.Merchant.Acquirer, &a.Descriptor, &a.CaseID, &a.Version, &a.State, &a.At); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// MerchantAsk is one of the account's pending merchant asks.
func (s *Store) MerchantAsk(ctx context.Context, tenant, id string) (MerchantAsk, error) {
	var a MerchantAsk
	err := s.Pool.QueryRow(ctx, `SELECT ask_id, site, seller, network_id, acquirer, descriptor, case_id, version, state, at FROM purchase.merchant_asks
		WHERE tenant_id = $1 AND ask_id = $2 AND state = 'pending'`, tenant, id).
		Scan(&a.ID, &a.Key.Site, &a.Key.Seller, &a.Merchant.NetworkID, &a.Merchant.Acquirer, &a.Descriptor, &a.CaseID, &a.Version, &a.State, &a.At)
	if errors.Is(err, pgx.ErrNoRows) {
		return MerchantAsk{}, ErrNoAsk
	}
	return a, err
}

// AllowMerchant adds a pending ask's identity to its key's set, as the
// owner allowed it (by, their subject), once: the ask is answered, and the
// change kept. ErrNoAsk when it isn't pending.
func (s *Store) AllowMerchant(ctx context.Context, tenant, id, by string) error {
	now := s.now()
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var a MerchantAsk
		err := tx.QueryRow(ctx, `UPDATE purchase.merchant_asks SET state = 'allowed', answered_at = $3, answered_by = $4
			WHERE tenant_id = $1 AND ask_id = $2 AND state = 'pending'
			RETURNING site, seller, network_id, acquirer, descriptor, case_id, version`, tenant, id, now, by).
			Scan(&a.Key.Site, &a.Key.Seller, &a.Merchant.NetworkID, &a.Merchant.Acquirer, &a.Descriptor, &a.CaseID, &a.Version)
		if errors.Is(err, pgx.ErrNoRows) {
			return ErrNoAsk
		}
		if err != nil {
			return err
		}
		if a.Merchant.NetworkID == "" {
			// Never asked (knownCheck records none), and never allowed.
			return ErrNoAsk
		}
		if _, err := tx.Exec(ctx, `INSERT INTO purchase.known_merchants (tenant_id, site, seller, network_id, acquirer, descriptor, at)
			VALUES ($1, $2, $3, $4, $5, $6, $7) ON CONFLICT DO NOTHING`, tenant, a.Key.Site, a.Key.Seller, a.Merchant.NetworkID, a.Merchant.Acquirer, a.Descriptor, now); err != nil {
			return err
		}
		return changed(ctx, tx, tenant, a.Key, a.Merchant, ChangeAllowed, by, a.CaseID, a.Version, now)
	})
}

// Descriptor is the name the issuer showed for a key's known shop (what the
// owner's statement shows), or "" when KIFF hasn't settled an order there.
func (s *Store) Descriptor(ctx context.Context, tenant string, k MerchantKey) (string, error) {
	var d string
	err := s.Pool.QueryRow(ctx, `SELECT descriptor FROM purchase.known_merchants WHERE tenant_id = $1 AND site = $2 AND seller = $3 AND descriptor <> ''
		ORDER BY at LIMIT 1`, tenant, k.Site, k.Seller).Scan(&d)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return d, err
}
