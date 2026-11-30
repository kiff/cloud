package purchase

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"time"

	"github.com/kiff/cloud/api/internal/permit"
)

// ReceiptSchema is the signed receipt's schema id.
const ReceiptSchema = "kiff.purchase-receipt.v1"

// Receipt is KIFF's signed account of a purchase: what was decided and what
// happened, unknown said as unknown. Sig is Ed25519 over the canonical JSON
// of the receipt without Sig.
type Receipt struct {
	Schema       string            `json:"schema"`
	ReceiptID    string            `json:"receipt_id"`
	CaseID       string            `json:"case_id"`
	Version      int               `json:"version"`
	Digest       string            `json:"digest"`
	Path         string            `json:"path"`
	DecidedBy    string            `json:"decided_by"`
	Approver     Approver          `json:"approver"`
	Merchant     ReceiptMerchant   `json:"merchant"`
	Amounts      Amounts           `json:"amounts"`
	States       States            `json:"states"`
	Order        *Order            `json:"order,omitempty"`
	Shown        Shown             `json:"shown"`
	Verification string            `json:"verification"`
	IssuedAt     string            `json:"issued_at"`
	Words        map[string]string `json:"words"`
	Kid          string            `json:"kid"`
	Sig          string            `json:"sig,omitempty"`
}

// Shown is what the owner, or the Card's limits, decided on: the case as its
// approval drew it, kept on the receipt so it shows exactly what was approved
// beside what happened. The seller and its site, each item with its quantity
// and amount, the price as the checkout gave it (and whether its tax was in
// its total or on top), the margin the Card allowed
// over it and for what, the maximum, the currency, and when it was decided.
type Shown struct {
	Merchant  ShownMerchant `json:"merchant"`
	Lines     []Line        `json:"lines"`
	Price     ShownPrice    `json:"price"`
	Currency  string        `json:"currency"`
	DecidedAt string        `json:"decided_at,omitempty"`
}

// ShownMerchant is the seller as the case named it.
type ShownMerchant struct {
	Name    string `json:"name"`
	Site    string `json:"site"`
	Country string `json:"country"`
}

// ShownPrice is the checkout's figures as approved, in minor units. Margin is
// how much more the total could be, and for what, without a new decision;
// absent when none was allowed.
type ShownPrice struct {
	Lines    int64 `json:"lines"`
	Shipping int64 `json:"shipping"`
	Tax      int64 `json:"tax"`
	// TaxIncluded: the tax is in Total (VAT included), as KIFF read it from
	// the figures; false is on top, or no tax.
	TaxIncluded bool       `json:"tax_included,omitempty"`
	Total       int64      `json:"total"`
	Margin      *PriceRule `json:"margin,omitempty"`
	Max         int64      `json:"max"`
}

// Approver is who decided, as the reader sees it.
type Approver struct {
	Role   string `json:"role"`
	Self   bool   `json:"self"`
	Method string `json:"method"`
}

// ReceiptMerchant puts the issuer's merchant beside the case's, so a
// mismatch is visible.
type ReceiptMerchant struct {
	Case   NameCategory `json:"case"`
	Issuer NameCategory `json:"issuer"`
}

// NameCategory is a merchant's name and category; on a token's case, the
// Stripe profile the token named, so a profile that paid someone else shows.
type NameCategory struct {
	Name          string `json:"name"`
	Category      string `json:"category"`
	StripeProfile string `json:"stripe_profile,omitempty"`
}

// Amounts are the receipt's figures, in minor units.
type Amounts struct {
	ApprovedMax int64  `json:"approved_max"`
	Authorized  int64  `json:"authorized"`
	Captured    int64  `json:"captured"`
	Refunded    int64  `json:"refunded"`
	Currency    string `json:"currency"`
}

// States are the three statuses, kept apart.
type States struct {
	Case  string `json:"case"`
	Money string `json:"money"`
	Order string `json:"order"`
}

// Order is the order the shop confirmed.
type Order struct {
	Reference   string `json:"reference"`
	ConfirmedAt string `json:"confirmed_at"`
}

// SignReceipt signs r with KIFF's receipt key, over its canonical JSON
// without the signature.
func SignReceipt(k permit.Key, r Receipt, at time.Time) (Receipt, error) {
	r.Schema, r.Kid, r.Sig = ReceiptSchema, k.ID, ""
	if r.IssuedAt == "" {
		r.IssuedAt = at.UTC().Format(time.RFC3339)
	}
	msg, err := receiptBytes(r)
	if err != nil {
		return Receipt{}, err
	}
	r.Sig = base64.RawURLEncoding.EncodeToString(ed25519.Sign(k.Priv, msg))
	return r, nil
}

// VerifyReceipt checks r's signature with KIFF's published key.
func VerifyReceipt(pub permit.PublicKey, r Receipt) error {
	if r.Kid != pub.ID {
		return errors.New("purchase: the receipt names another key")
	}
	sig, err := base64.RawURLEncoding.DecodeString(r.Sig)
	if err != nil {
		return errors.New("purchase: the receipt's signature isn't base64url")
	}
	r.Sig = ""
	msg, err := receiptBytes(r)
	if err != nil {
		return err
	}
	if !ed25519.Verify(pub.Pub, msg, sig) {
		return errors.New("purchase: the receipt's signature doesn't hold")
	}
	return nil
}

func receiptBytes(r Receipt) ([]byte, error) {
	b, err := json.Marshal(r)
	if err != nil {
		return nil, err
	}
	return permit.Canonicalize(b)
}
