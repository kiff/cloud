package purchase

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/kiff/cloud/contract"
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
// compares it (browser.Checkout's fields), every one of them: planque's
// Checkout.Same holds the case's checkout to its kept read field by field, so
// one left out here fails every pay whose read has it (30 Nov, a test
// purchase: tax_included was left out, and a page that stated its VAT was
// refused checkout_changed after the owner approved it).
func CheckoutOf(b CheckoutBlock) (json.RawMessage, error) {
	return json.Marshal(struct {
		Lines             []CheckoutLine `json:"lines"`
		Total             string         `json:"total"`
		Currency          string         `json:"currency"`
		Shipping          string         `json:"shipping,omitempty"`
		Tax               string         `json:"tax,omitempty"`
		TaxIncluded       *bool          `json:"tax_included,omitempty"`
		Merchant          *BlockMerchant `json:"merchant,omitempty"`
		Delivery          *Address       `json:"delivery,omitempty"`
		DeliveryConflict  bool           `json:"delivery_conflict,omitempty"`
		StripeProfile     string         `json:"stripe_profile,omitempty"`
		StripeProfileFrom string         `json:"stripe_profile_from,omitempty"`
	}{b.Lines, b.Total, b.Currency, b.Shipping, b.Tax, b.TaxIncluded, b.Merchant, b.Delivery, b.DeliveryConflict, b.StripeProfile, b.StripeProfileFrom})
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

// PayPage is where a case's pay goes: the relay audience its checkout block
// came through, and the checkout page and control it acts on.
type PayPage struct {
	Audience string
	URL      string
	Ref      string
	// Tool is the pay's tool as the connection serves it for its grant
	// ("browse_pay", or with the grant's mark): the case's pay permit is
	// bound to it, since the relay checks a permit against the name called.
	// Empty on a case opened before it was kept: the plain name.
	Tool string
	// Run is the run the pay was asked in, as the taf's runtime names it, or
	// "" (Store.boughtInThisRun).
	Run string
}

// KeepOpening keeps, once, what a case version's pay is minted from: the
// checkout planque signed, and the pay's page.
func (s *Store) KeepOpening(ctx context.Context, tenant, caseID string, version int, checkout json.RawMessage, page PayPage) error {
	_, err := s.Pool.Exec(ctx, `UPDATE purchase.cases SET checkout = $4, pay_audience = $5, pay_url = $6, pay_ref = $7, pay_tool = $8, agent_run = $9
		WHERE tenant_id = $1 AND case_id = $2 AND version = $3 AND checkout IS NULL`,
		tenant, caseID, version, []byte(checkout), page.Audience, page.URL, page.Ref, page.Tool, page.Run)
	return err
}

// PageOf is a case version's pay page, as kept at opening.
func (s *Store) PageOf(ctx context.Context, tenant, caseID string, version int) (PayPage, error) {
	var p PayPage
	err := s.Pool.QueryRow(ctx, `SELECT pay_audience, pay_url, pay_ref, pay_tool, agent_run FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 AND version = $3`,
		tenant, caseID, version).Scan(&p.Audience, &p.URL, &p.Ref, &p.Tool, &p.Run)
	return p, err
}

// PayTool is the tool a case's pay permit is bound to: the pay's own name as
// kept at opening, else the plain name.
func (p PayPage) PayTool() string {
	if contract.IsBrowsePay(p.Tool) {
		return p.Tool
	}
	return ToolBrowsePay
}

// PayOp and CardOp are the operations a case's pay and card are permitted
// under: the pay's call's own, each once.
func PayOp(holder string) string  { return holder + ":pay" }
func CardOp(holder string) string { return holder + ":card" }

// PayCall is the executing pay's whole call, from the case alone: its
// arguments ({url, ref, planque_op, purchase}) and its audience.
func PayCall(r Row, checkout json.RawMessage, page PayPage, now time.Time) (json.RawMessage, error) {
	p, err := PayArg(r, checkout, now)
	if err != nil {
		return nil, err
	}
	if page.Audience == "" || page.URL == "" || page.Ref == "" {
		return nil, ErrNotPayable
	}
	return json.Marshal(map[string]any{"url": page.URL, "ref": page.Ref, "planque_op": PayOp(r.LeaseHolder), "purchase": p})
}

// CardsAudience is planque's card audience for a relay audience
// ("<planque>/mcp/<tenant>/<grant>" → "<planque>/thune/cards").
func CardsAudience(relay string) string {
	i := strings.LastIndex(relay, "/mcp/")
	if i <= 0 {
		return ""
	}
	return relay[:i] + "/thune/cards"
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

// CardDecided says whether a case version was decided by its Card's limits.
func (s *Store) CardDecided(ctx context.Context, tenant, caseID string, version int) (bool, error) {
	var by *string
	err := s.Pool.QueryRow(ctx, `SELECT decided->>'decided_by' FROM purchase.cases WHERE tenant_id = $1 AND case_id = $2 AND version = $3`,
		tenant, caseID, version).Scan(&by)
	return err == nil && by != nil && *by == ByCardLimits, err
}

// KeepMinted keeps the permit minted for (tenant, op) until it expires.
func (s *Store) KeepMinted(ctx context.Context, tenant, op, token string, expires time.Time) error {
	_, err := s.Pool.Exec(ctx, `INSERT INTO purchase.minted (tenant_id, op, permit, expires_at) VALUES ($1, $2, $3, $4) ON CONFLICT DO NOTHING`,
		tenant, op, token, expires.UTC())
	return err
}

// Minted is the permit kept for (tenant, op) while it's still good, or "".
func (s *Store) Minted(ctx context.Context, tenant, op string) (string, error) {
	var token string
	err := s.Pool.QueryRow(ctx, `SELECT permit FROM purchase.minted WHERE tenant_id = $1 AND op = $2 AND expires_at > $3`, tenant, op, s.now()).Scan(&token)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", nil
	}
	return token, err
}
