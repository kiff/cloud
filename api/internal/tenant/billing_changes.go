package tenant

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// The kinds of change to what an account may spend that it keeps a record of (BillingChange).
const (
	// BillingChangeSpendLimit is a raise of Company's spend limit: From and To are the effective limits in cents,
	// a stored 0 read as the default it stands for.
	BillingChangeSpendLimit = "spend_limit"
	// BillingChangeVoiceIntoLimit is Company's setting that lets voice calls go past the credits, up to the spend
	// limit: From and To are 0 (off) or 1 (on).
	BillingChangeVoiceIntoLimit = "voice_into_limit"
)

// BillingChangesListed is as many changes as the account's read lists, newest first.
const BillingChangesListed = 50

// BillingChange is one change to what an account may spend, as its billing admins read it back: who made it (the
// person's subject, never an address), on which device or passkey (its own name, never a key id; "" from the web),
// what it changed from and to, the period it took effect in, and what that period had already spent past the
// included credits. It is written with the change, in the same transaction, so a change is never stored without it.
// It goes with the account (cloudMetaErased).
type BillingChange struct {
	ID          string
	Tenant      string
	At          time.Time
	By          string
	Via         string
	Kind        string
	From, To    int64
	PeriodStart time.Time
	BeyondCents int64
}

// ErrNoBillingChange: a change to what the account may spend was asked for without its record.
var ErrNoBillingChange = errors.New("tenant: a change to what the account may spend needs its record")

func (c BillingChange) valid() error {
	if (c.Kind != BillingChangeSpendLimit && c.Kind != BillingChangeVoiceIntoLimit) || strings.TrimSpace(c.By) == "" || c.At.IsZero() || c.PeriodStart.IsZero() {
		return ErrNoBillingChange
	}
	return nil
}

// onOff is a setting as a billing change records it: 1 on, 0 off.
func onOff(on bool) int64 {
	if on {
		return 1
	}
	return 0
}

// stamped is c for the account id, with an id of its own.
func (c BillingChange) stamped(id string) BillingChange {
	c.Tenant, c.At, c.PeriodStart = id, c.At.UTC(), c.PeriodStart.UTC()
	if c.ID == "" {
		c.ID = "bch_" + NewID()
	}
	return c
}

func insertBillingChange(ctx context.Context, tx pgx.Tx, c BillingChange) error {
	_, err := tx.Exec(ctx, `
		INSERT INTO `+MetaSchema+`.billing_changes (id, tenant_id, at, by_subject, via, kind, from_value, to_value, period_start, beyond_cents)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)`,
		c.ID, c.Tenant, c.At, c.By, c.Via, c.Kind, c.From, c.To, c.PeriodStart, c.BeyondCents)
	if err != nil {
		return fmt.Errorf("record billing change: %w", err)
	}
	return nil
}

// BillingChanges implements Store.
func (s *PostgresStore) BillingChanges(ctx context.Context, id string, limit int) ([]BillingChange, error) {
	if limit <= 0 || limit > BillingChangesListed {
		limit = BillingChangesListed
	}
	rows, err := s.pool.Query(ctx, `
		SELECT id, tenant_id, at, by_subject, via, kind, from_value, to_value, period_start, beyond_cents
		FROM `+MetaSchema+`.billing_changes WHERE tenant_id = $1 ORDER BY at DESC, id DESC LIMIT $2`, id, limit)
	if err != nil {
		return nil, fmt.Errorf("list billing changes: %w", err)
	}
	defer rows.Close()
	var out []BillingChange
	for rows.Next() {
		var c BillingChange
		if err := rows.Scan(&c.ID, &c.Tenant, &c.At, &c.By, &c.Via, &c.Kind, &c.From, &c.To, &c.PeriodStart, &c.BeyondCents); err != nil {
			return nil, fmt.Errorf("list billing changes: %w", err)
		}
		c.At, c.PeriodStart = c.At.UTC(), c.PeriodStart.UTC()
		out = append(out, c)
	}
	return out, rows.Err()
}

// BillingChanges implements Store.
func (s *MemoryStore) BillingChanges(_ context.Context, id string, limit int) ([]BillingChange, error) {
	if limit <= 0 || limit > BillingChangesListed {
		limit = BillingChangesListed
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	all := s.changes[id]
	var out []BillingChange
	for i := len(all) - 1; i >= 0 && len(out) < limit; i-- {
		out = append(out, all[i])
	}
	return out, nil
}
