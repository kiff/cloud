package purchase

import (
	"context"
	"time"

	"github.com/jackc/pgx/v5"
)

// Card exceptions are the captures the owner must see that no case's
// settlement shows: money that moved past KIFF's live answer, where the case
// has nothing to say. Each pauses buying until the owner resumes it, and is
// read as a code and facts (the account's read, GET /v1/me's purchases):
// tafs cloud words them, in every app language, as it words a pay's outcome.
const (
	// CaptureNoCase is a capture on a card no case issued: a card KIFF
	// made for buying that no purchase is tied to. The account's buying by
	// card pauses (AllCards), since no Card can be named.
	CaptureNoCase = "capture_no_case"
	// CaptureAfterEnd is a capture on a case KIFF has as not bought (not
	// bought, expired, refused or superseded): its Card's buying pauses.
	CaptureAfterEnd = "capture_after_end"
)

// AllCards is the pause of every Card of an account (purchase.paused's
// card_id '*').
const AllCards = "*"

// notBought says a case's state is one where KIFF's answer was that nothing
// was bought. A done case's capture is its purchase's; an unknown one's is
// what tells KIFF it was bought; neither is an exception here.
func notBought(state string) bool {
	switch state {
	case StateNotBought, StateExpired, StateRefused, StateSuperseded:
		return true
	}
	return false
}

// CardException is one capture the owner must see: its code, and facts
// only. The amount is in minor units of the card's currency; the shop's own
// amount and currency are given only when it charged in another.
type CardException struct {
	ID       string `json:"id"`
	Code     string `json:"code"`
	Card     string `json:"card"`
	Case     string `json:"case,omitempty"`
	Agent    string `json:"agent,omitempty"`
	Merchant string `json:"merchant"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	// MerchantAmount and MerchantCurrency: the shop charged in another
	// currency (its FX). Absent when it's the card's.
	MerchantAmount   int64     `json:"merchant_amount,omitempty"`
	MerchantCurrency string    `json:"merchant_currency,omitempty"`
	At               time.Time `json:"at"`
}

// keepException keeps a card exception once, by its event id, and pauses
// card (a Card's id, or AllCards) for tenant in the same transaction. A
// pause already there keeps its first reason.
func keepException(ctx context.Context, tx pgx.Tx, tenant, code, card, caseID, agent string, e MoneyEvent, now time.Time) error {
	if err := lockPauses(ctx, tx, tenant); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `INSERT INTO purchase.card_exceptions (event_id, tenant_id, code, card_id, issued_card, case_id, agent,
		merchant_name, amount, currency, merchant_amount, merchant_currency, at)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) ON CONFLICT DO NOTHING`,
		e.EventID, tenant, code, card, e.Card, caseID, agent, e.MerchantName, e.Amount, e.Currency, e.MerchantAmount, e.MerchantCurrency, now); err != nil {
		return err
	}
	_, err := tx.Exec(ctx, `INSERT INTO purchase.paused (tenant_id, card_id, reason, case_id, at) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (tenant_id, card_id) DO NOTHING`, tenant, card, code, caseID, now)
	return err
}

// lockPauses has one transaction at a time pause tenant's buying or let it go on: a charge that comes as its person resumes is
// either among those they're asked to have read, or pauses it again after.
func lockPauses(ctx context.Context, tx pgx.Tx, tenant string) error {
	_, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('purchase-paused|' || $1))`, tenant)
	return err
}

// OpenExceptions reads an account's card exceptions the owner hasn't
// resumed from, oldest first.
func (s *Store) OpenExceptions(ctx context.Context, tenant string) ([]CardException, error) {
	rows, err := s.Pool.Query(ctx, `SELECT event_id, code, card_id, case_id, agent, merchant_name, amount, currency, merchant_amount, merchant_currency, at
		FROM purchase.card_exceptions WHERE tenant_id = $1 AND resumed_at IS NULL ORDER BY at, event_id`, tenant)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CardException{}
	for rows.Next() {
		var x CardException
		if err := rows.Scan(&x.ID, &x.Code, &x.Card, &x.Case, &x.Agent, &x.Merchant, &x.Amount, &x.Currency, &x.MerchantAmount, &x.MerchantCurrency, &x.At); err != nil {
			return nil, err
		}
		x.At = x.At.UTC()
		// The shop's own amount only when it charged in another currency.
		if x.MerchantCurrency == "" || x.MerchantCurrency == x.Currency {
			x.MerchantAmount, x.MerchantCurrency = 0, ""
		}
		out = append(out, x)
	}
	return out, rows.Err()
}
