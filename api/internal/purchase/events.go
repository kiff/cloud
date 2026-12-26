package purchase

import (
	"context"
	"errors"
	"strings"
	"unicode"

	"github.com/jackc/pgx/v5"
)

// The issuer's money event kinds KIFF keeps.
const (
	EventCapture = "capture"
	EventRefund  = "refund"
)

// ErrCardNoCase: an issuer event for a card no case issued. It's kept, to
// be found and its card cancelled, and said at once.
var ErrCardNoCase = errors.New("purchase: an issuer event for a card in no case")

// ErrOtherAccount: an issuer event from another connected account than the
// case's business: not counted.
var ErrOtherAccount = errors.New("purchase: an issuer event from another account")

// Paused says why the Card's buying is paused, or "" when it isn't.
type Paused struct {
	Reason string
	CaseID string
}

// MoneyEvent is one of the issuer's money events on a card: a capture or a
// refund, its authorization ("" for a capture none covers), its amount in
// minor units of the card's currency, and the shop's own amount and currency
// (its FX) with the shop's name as the issuer wrote them.
type MoneyEvent struct {
	EventID       string
	Account       string
	Card          string
	Kind          string
	Authorization string
	Amount        int64
	// Currency is the card's currency, lower case as the issuer writes it.
	Currency string
	// MerchantAmount and MerchantCurrency are what the shop charged, in its
	// own currency: the same as Amount and Currency unless it charged in
	// another.
	MerchantAmount   int64
	MerchantCurrency string
	// MerchantName is the shop as the capture names it.
	MerchantName string
}

// RecordMoney keeps an issuer money event once, by its event id, for the case
// whose card it is, and settles the case's money again: a force capture or
// an over-capture pauses the Card's buying in the same transaction, so
// within limits buys nothing more until the owner resumes it. Two captures
// no case's settlement shows are kept as card exceptions for the owner, and
// pause too (card_exceptions.go): one on a card no case issued, on a known
// account (capture_no_case: the account's buying by card), and one on a case
// KIFF has as not bought (capture_after_end: its Card). A repeat of an event
// changes nothing. It answers the settlement, ErrCardNoCase for a card no
// case issued (kept with an empty case), or ErrOtherAccount.
func (s *Store) RecordMoney(ctx context.Context, e MoneyEvent) (Settlement, error) {
	if e.Kind != EventCapture && e.Kind != EventRefund {
		return Settlement{}, errors.New("purchase: a money event is a capture or a refund")
	}
	if e.Amount < 0 {
		e.Amount = -e.Amount
	}
	if e.MerchantAmount < 0 {
		e.MerchantAmount = -e.MerchantAmount
	}
	e.Currency, e.MerchantCurrency = strings.ToLower(e.Currency), strings.ToLower(e.MerchantCurrency)
	e.MerchantName = oneLine(e.MerchantName, 200)
	now := s.now()
	var out Settlement
	var noCase bool
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		r, err := scanRow(tx.QueryRow(ctx, `SELECT `+rowCols+` FROM purchase.cases WHERE issued_card = $1 AND issued_card <> '' FOR UPDATE`, e.Card))
		if errors.Is(err, ErrNoCase) {
			noCase = true
			tag, err := tx.Exec(ctx, `INSERT INTO purchase.card_events (event_id, tenant_id, case_id, version, card, kind, authorization_id, amount, at,
				currency, merchant_amount, merchant_currency, merchant_name)
				VALUES ($1, '', '', 0, $2, $3, $4, $5, $6, $7, $8, $9, $10) ON CONFLICT DO NOTHING`,
				e.EventID, e.Card, e.Kind, e.Authorization, e.Amount, now, e.Currency, e.MerchantAmount, e.MerchantCurrency, e.MerchantName)
			if err != nil || tag.RowsAffected() == 0 || e.Kind != EventCapture {
				return err
			}
			// A capture on a card no case issued: no Card can be named, so the account's buying by card pauses, when
			// the issuer's account is a business KIFF knows. An unknown account has no owner here to tell.
			// A business's issuing account is a custom connected account KIFF's platform made for it: only KIFF
			// issues cards on it, so a card there no case issued is still KIFF's to answer for, never the
			// business's own.
			var tenant string
			switch err := tx.QueryRow(ctx, `SELECT tenant_id FROM purchase.accounts WHERE account = $1`, e.Account).Scan(&tenant); {
			case errors.Is(err, pgx.ErrNoRows) || e.Account == "":
				return nil
			case err != nil:
				return err
			}
			return keepException(ctx, tx, tenant, CaptureNoCase, AllCards, "", "", e, now)
		}
		if err != nil {
			return err
		}
		c := r.Case
		var account string
		if err := tx.QueryRow(ctx, `SELECT account FROM purchase.accounts WHERE tenant_id = $1`, c.Tenant).Scan(&account); err != nil || !s.accountMatches(account, e.Account) {
			return ErrOtherAccount
		}
		tag, err := tx.Exec(ctx, `INSERT INTO purchase.card_events (event_id, tenant_id, case_id, version, card, kind, authorization_id, amount, at,
			currency, merchant_amount, merchant_currency, merchant_name)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13) ON CONFLICT DO NOTHING`,
			e.EventID, c.Tenant, c.CaseID, c.Version, e.Card, e.Kind, e.Authorization, e.Amount, now, e.Currency, e.MerchantAmount, e.MerchantCurrency, e.MerchantName)
		if err != nil {
			return err
		}
		if out, err = settleIn(ctx, tx, c); err != nil {
			return err
		}
		if out.Exception {
			if _, err := tx.Exec(ctx, `INSERT INTO purchase.paused (tenant_id, card_id, reason, case_id, at) VALUES ($1, $2, $3, $4, $5)
				ON CONFLICT (tenant_id, card_id) DO NOTHING`, c.Tenant, c.Card.ID, out.Money, c.CaseID, now); err != nil {
				return err
			}
		}
		// A capture on a case KIFF has as not bought: money moved where KIFF's answer was that nothing was bought.
		if tag.RowsAffected() == 1 && e.Kind == EventCapture && notBought(r.State) {
			return keepException(ctx, tx, c.Tenant, CaptureAfterEnd, c.Card.ID, c.CaseID, c.Agent, e, now)
		}
		return nil
	})
	if err != nil {
		return Settlement{}, err
	}
	if noCase {
		return Settlement{}, ErrCardNoCase
	}
	return out, nil
}

// Settlement reads a case version's money status from what KIFF kept: the
// authorizations it approved and the issuer's money events on its card.
func (s *Store) Settlement(ctx context.Context, tenant, caseID string, version int) (Settlement, error) {
	r, err := s.Get(ctx, tenant, caseID, version)
	if err != nil {
		return Settlement{}, err
	}
	var out Settlement
	err = pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		out, err = settleIn(ctx, tx, r.Case)
		return err
	})
	return out, err
}

// MoneyOf reads a case's money status, its latest version's, as Settlement
// does (CaseMoney), and what was paid: the captured sum once there is one,
// before it the authorized one, by the card's own events.
func (s *Store) MoneyOf(ctx context.Context, tenant, caseID string) (string, Paid, error) {
	r, err := s.Latest(ctx, tenant, caseID)
	if err != nil {
		return "", Paid{}, err
	}
	out, err := s.Settlement(ctx, tenant, caseID, r.Case.Version)
	if err != nil {
		return "", Paid{}, err
	}
	total := out.Captured
	if total == 0 {
		total = out.Authorized
	}
	return out.Money, Paid{Shop: r.Case.Merchant.Name, Currency: r.Case.Currency, Total: total}, nil
}

func settleIn(ctx context.Context, tx pgx.Tx, c Case) (Settlement, error) {
	var events []CardEvent
	approved := map[string]bool{}
	rows, err := tx.Query(ctx, `SELECT authorization_id, amount FROM purchase.authorizations WHERE tenant_id = $1 AND case_id = $2 AND version = $3 AND approved ORDER BY at`,
		c.Tenant, c.CaseID, c.Version)
	if err != nil {
		return Settlement{}, err
	}
	for rows.Next() {
		var id string
		var amount int64
		if err := rows.Scan(&id, &amount); err != nil {
			rows.Close()
			return Settlement{}, err
		}
		// One authorization's requests share its id: iauth_x#0, iauth_x#1.
		base, _, _ := strings.Cut(id, "#")
		approved[base] = true
		events = append(events, CardEvent{Kind: "authorization", Authorization: base, Amount: amount})
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Settlement{}, err
	}
	rows, err = tx.Query(ctx, `SELECT kind, authorization_id, amount FROM purchase.card_events WHERE tenant_id = $1 AND case_id = $2 AND version = $3 ORDER BY at, event_id`,
		c.Tenant, c.CaseID, c.Version)
	if err != nil {
		return Settlement{}, err
	}
	for rows.Next() {
		var e CardEvent
		if err := rows.Scan(&e.Kind, &e.Authorization, &e.Amount); err != nil {
			rows.Close()
			return Settlement{}, err
		}
		events = append(events, e)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return Settlement{}, err
	}
	return Settle(events, approved, c.Price.Max), nil
}

// PausedCard says whether a Card's buying is paused, and why: its own pause
// first, else the account's (AllCards).
func (s *Store) PausedCard(ctx context.Context, tenant, cardID string) (Paused, error) {
	var p Paused
	err := s.Pool.QueryRow(ctx, `SELECT reason, case_id FROM purchase.paused WHERE tenant_id = $1 AND card_id IN ($2, '*')
		ORDER BY card_id = '*' LIMIT 1`, tenant, cardID).Scan(&p.Reason, &p.CaseID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Paused{}, nil
	}
	return p, err
}

// Resume lifts a Card's pause (or the account's, AllCards), and closes the
// card exceptions that paused it: the owner's to do, after reading why.
func (s *Store) Resume(ctx context.Context, tenant, cardID string) error {
	return pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM purchase.paused WHERE tenant_id = $1 AND card_id = $2`, tenant, cardID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `UPDATE purchase.card_exceptions SET resumed_at = $3 WHERE tenant_id = $1 AND card_id = $2 AND resumed_at IS NULL`,
			tenant, cardID, s.now())
		return err
	})
}

// oneLine is an issuer's word as KIFF keeps it: one line, at most max runes.
// Format characters (bidi overrides, zero-width) are dropped: a shop's name
// reaches the owner, and U+202E could draw it as another shop's.
func oneLine(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, s)
	s = strings.Join(strings.FieldsFunc(s, func(r rune) bool { return unicode.IsSpace(r) || unicode.IsControl(r) }), " ")
	if r := []rune(s); len(r) > max {
		return string(r[:max])
	}
	return s
}
