package purchase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
)

// The pay that executes a case (Thune, planque-pay): browse_pay with a
// purchase argument, {lease, checkout, delivery, card_id}, which planque's
// pay task acts on alone. KIFF builds it from the case (PayArg) and signs a
// pay that carries one only when it's exactly that (AllowsPay): the case's
// lease and its holder, its amount, currency, shop and digest, the
// checkout planque signed for it, its delivery address and its issued card.
// A purchase argument from anywhere else is refused, never trimmed.

// PayLease is the lease as planque-pay carries it.
type PayLease struct {
	Tenant   string `json:"tenant"`
	Case     string `json:"case"`
	Version  int    `json:"version"`
	Holder   string `json:"holder"`
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Host     string `json:"host"`
	Digest   string `json:"digest"`
}

// PayPurchase is the pay's purchase argument.
type PayPurchase struct {
	Lease    PayLease        `json:"lease"`
	Checkout json.RawMessage `json:"checkout"`
	Delivery Address         `json:"delivery"`
	CardID   string          `json:"card_id"`
}

// ErrNotPayable: no purchase argument for this case now (not executing, past
// its time, no card yet, no checkout kept), or the one given isn't the case's.
var ErrNotPayable = errors.New("purchase: no pay for this case now, or not this case's")

// CheckoutOf is the checkout part of planque's block, as planque's pay
// compares it (browser.Checkout's fields).
func CheckoutOf(b CheckoutBlock) (json.RawMessage, error) {
	return json.Marshal(struct {
		Lines             []CheckoutLine `json:"lines"`
		Total             string         `json:"total"`
		Currency          string         `json:"currency"`
		Shipping          string         `json:"shipping,omitempty"`
		Tax               string         `json:"tax,omitempty"`
		Merchant          *BlockMerchant `json:"merchant,omitempty"`
		Delivery          *Address       `json:"delivery,omitempty"`
		StripeProfile     string         `json:"stripe_profile,omitempty"`
		StripeProfileFrom string         `json:"stripe_profile_from,omitempty"`
	}{b.Lines, b.Total, b.Currency, b.Shipping, b.Tax, b.Merchant, b.Delivery, b.StripeProfile, b.StripeProfileFrom})
}

// PayArg is the purchase argument for r's pay: r executing within its time,
// its card issued, the checkout kept.
func PayArg(r Row, checkout json.RawMessage, now time.Time) (PayPurchase, error) {
	if r.State != StateExecuting || r.LeaseHolder == "" || !now.Before(r.ValidUntil) || r.IssuedCard == "" || len(checkout) == 0 {
		return PayPurchase{}, ErrNotPayable
	}
	return PayPurchase{
		Lease: PayLease{Tenant: r.Case.Tenant, Case: r.Case.CaseID, Version: r.Case.Version, Holder: r.LeaseHolder,
			Amount: r.Case.Price.Total, Currency: r.Case.Currency, Host: strings.ToLower(r.Case.Merchant.Site), Digest: r.Digest},
		Checkout: checkout,
		Delivery: r.Case.Delivery,
		CardID:   r.IssuedCard,
	}, nil
}

// AllowsPay says arg is exactly r's purchase argument now: every field, by
// value, with no field more. Anything else is ErrNotPayable.
func AllowsPay(r Row, checkout, arg json.RawMessage, now time.Time) error {
	want, err := PayArg(r, checkout, now)
	if err != nil {
		return err
	}
	var got PayPurchase
	dec := json.NewDecoder(bytes.NewReader(arg))
	dec.DisallowUnknownFields()
	if dec.Decode(&got) != nil || dec.More() {
		return ErrNotPayable
	}
	if got.Lease != want.Lease || got.Delivery != want.Delivery || got.CardID != want.CardID || !sameJSON(got.Checkout, want.Checkout) {
		return ErrNotPayable
	}
	return nil
}

// sameJSON compares two JSON values by value: key order and spacing aside.
func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	if json.Unmarshal(a, &x) != nil || json.Unmarshal(b, &y) != nil {
		return false
	}
	xa, _ := json.Marshal(x)
	ya, _ := json.Marshal(y)
	return bytes.Equal(xa, ya)
}

// KeepCheckout keeps the checkout planque signed for a case version, once.
func (s *Store) KeepCheckout(ctx context.Context, tenant, caseID string, version int, checkout json.RawMessage) error {
	_, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET checkout = $4 WHERE tenant_id = $1 AND case_id = $2 AND version = $3 AND checkout IS NULL`,
		tenant, caseID, version, []byte(checkout))
	return err
}

// Pay is r's purchase argument from the store: the case version's kept
// checkout with its row.
func (s *Store) Pay(ctx context.Context, tenant, caseID string, version int) (Row, json.RawMessage, error) {
	r, err := s.Get(ctx, tenant, caseID, version)
	if err != nil {
		return Row{}, nil, err
	}
	var checkout []byte
	if err := s.Pool.QueryRow(ctx, `SELECT checkout FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 AND version = $3`,
		tenant, caseID, version).Scan(&checkout); err != nil {
		return Row{}, nil, err
	}
	return r, checkout, nil
}

// OwnerApproval is the hold the owner approved for a case version: its
// exception id, when the owner decided it; "" when Card limits did. A
// case's pay carries it, since planque runs a pay only under the owner's
// approval.
func (s *Store) OwnerApproval(ctx context.Context, tenant, caseID string, version int) (string, error) {
	var exception string
	var by *string
	err := s.Pool.QueryRow(ctx, `SELECT exception_id, decided->>'decided_by' FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 AND version = $3`,
		tenant, caseID, version).Scan(&exception, &by)
	if err != nil {
		return "", err
	}
	if by == nil || *by != ByOwner {
		return "", nil
	}
	return exception, nil
}
