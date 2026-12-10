package contract

import (
	"encoding/json"
	"time"
)

// CheckoutLabel and CheckoutLabelV2 are the labels planque signs a checkout
// block under; KIFF reads a block only under the label it was signed with.
const (
	CheckoutLabel   = "planque/checkout/v1"
	CheckoutLabelV2 = "planque/checkout/v2"
)

// PayCheckoutFields are the fields of a checkout block a case's pay carries
// (KIFF's purchase.CheckoutOf) and planque's pay holds its kept read to,
// field by field (planque's browser.Checkout, Checkout.Same): every field of
// CheckoutBlock but BlockOwnFields. A field one side sends and the other
// doesn't compare, or compares and isn't sent, fails every pay whose read has
// it (30 Nov, a test purchase: tax_included wasn't sent, and a page that
// stated its VAT was refused after the owner approved it).
var PayCheckoutFields = []string{"lines", "total", "currency", "shipping", "tax", "tax_included", "merchant", "delivery", "delivery_conflict", "stripe_profile", "stripe_profile_from"}

// BlockOwnFields are the block's own fields: who signed it, for which op and
// page, when, and planque's reading of its total. Never part of the checkout
// a pay compares.
var BlockOwnFields = []string{"v", "tenant", "op", "grant", "site", "url", "ref", "read_at", "total_minor", "scale", "site_domain", "expires", "nonce", "tokens"}

// CheckoutBlock is planque's signed account of the checkout a pay acts on, as
// it travels to KIFF: the shape both sides build and read. KIFF's own copy
// (api/internal/purchase) is held to it field by field by KIFF's test.
type CheckoutBlock struct {
	V        string         `json:"v"`
	Tenant   string         `json:"tenant"`
	Op       string         `json:"op"`
	Grant    string         `json:"grant"`
	Site     string         `json:"site"`
	URL      string         `json:"url"`
	Ref      string         `json:"ref"`
	Lines    []CheckoutLine `json:"lines"`
	Total    string         `json:"total"`
	Currency string         `json:"currency"`
	Shipping string         `json:"shipping,omitempty"`
	Tax      string         `json:"tax,omitempty"`
	// TaxIncluded is the page's own word: true ("incl.", "TTC"), false (on
	// top), or left out when the page doesn't say. KIFF holds it to the figures.
	TaxIncluded *bool          `json:"tax_included,omitempty"`
	Merchant    *BlockMerchant `json:"merchant,omitempty"`
	Delivery    *Address       `json:"delivery,omitempty"`
	// DeliveryConflict is planque's word that the form's address fields
	// disagree: then it carries no delivery, and KIFF refuses.
	DeliveryConflict  bool       `json:"delivery_conflict,omitempty"`
	StripeProfile     string     `json:"stripe_profile,omitempty"`
	StripeProfileFrom string     `json:"stripe_profile_from,omitempty"`
	ReadAt            time.Time  `json:"read_at"`
	TotalMinor        *int64     `json:"total_minor,omitempty"`
	Scale             *int       `json:"scale,omitempty"`
	SiteDomain        string     `json:"site_domain,omitempty"`
	Expires           *time.Time `json:"expires,omitempty"`
	Nonce             string     `json:"nonce,omitempty"`
	// Tokens is planque's word that it can pay this checkout by token (its
	// token client is set). Left out, it can't, and KIFF pays by card fill
	// even where the shop names its Stripe profile: a token that's off steps
	// to card fill, never stops.
	Tokens bool `json:"tokens,omitempty"`
}

// CheckoutLine is one row of the checkout: its price is the row's total.
type CheckoutLine struct {
	Item     string `json:"item"`
	Quantity int    `json:"quantity"`
	Price    string `json:"price"`
}

// BlockMerchant is the shop as its page names itself.
type BlockMerchant struct {
	Name    string `json:"name"`
	Country string `json:"country,omitempty"`
}

// Address is a delivery address as read from the page's shipping fields.
type Address struct {
	Name       string `json:"name"`
	Line1      string `json:"line1"`
	Line2      string `json:"line2"`
	PostalCode string `json:"postal_code"`
	City       string `json:"city"`
	Region     string `json:"region"`
	Country    string `json:"country"`
}

// CheckoutVector is one case of the checkout contract: the block planque
// signs (unsigned here; the harness signs it with a test key and fixes its
// times), and what KIFF answers when a pay opens a purchase from it. Its
// shops, addresses and accounts are made up.
type CheckoutVector struct {
	ID   string `json:"id"`
	Note string `json:"note"`
	// Block is the exact block, but read_at (and a v2 block's expires and
	// nonce): the harness sets read_at ReadAgo seconds before now (60 when 0).
	Block   json.RawMessage `json:"block"`
	ReadAgo int             `json:"read_ago,omitempty"`
	// Pay is the relay's pay the block comes with, never taken from the block:
	// its connection's grant and its page (url, ref). Unset fields are the
	// file's default pay.
	Pay CheckoutPay `json:"pay,omitempty"`
	// CardCurrency is the currency the Card the pay runs under buys in; ""
	// is the file's default.
	CardCurrency string       `json:"card_currency,omitempty"`
	Want         CheckoutWant `json:"want"`
}

// CheckoutPay is the relay's pay a block comes with: the connection it's
// sent through (its grant) and the page and control it pays (url, ref).
type CheckoutPay struct {
	Grant string `json:"grant,omitempty"`
	URL   string `json:"url,omitempty"`
	Ref   string `json:"ref,omitempty"`
}

// CheckoutWant is KIFF's answer: "opened", with the case's total in minor
// units, whether its tax was read as included, and its delivery address; or
// "refused", with the reason and words its message holds.
type CheckoutWant struct {
	Outcome     string   `json:"outcome"`
	Total       int64    `json:"total,omitempty"`
	TaxIncluded *bool    `json:"tax_included,omitempty"`
	Delivery    *Address `json:"delivery,omitempty"`
	Reason      string   `json:"reason,omitempty"`
	Says        string   `json:"says,omitempty"`
}

// CheckoutFile is checkouts.json: its cases, and the ids of cases that wait
// on a build (pending), which both sides skip and coverage counts as uncovered.
type CheckoutFile struct {
	// Pay and CardCurrency are each case's unless it says otherwise.
	Pay          CheckoutPay `json:"pay"`
	CardCurrency string      `json:"card_currency"`
	// CardDeliverTo is the delivery address saved on the Card every case runs
	// under: a checkout's shipping fields must be it.
	CardDeliverTo Address          `json:"card_deliver_to"`
	Cases         []CheckoutVector `json:"cases"`
	Pending       []string         `json:"pending"`
}

// PayOf is the case's pay, the file's default for each field it leaves out.
func (f CheckoutFile) PayOf(c CheckoutVector) CheckoutPay {
	p := f.Pay
	if c.Pay.Grant != "" {
		p.Grant = c.Pay.Grant
	}
	if c.Pay.URL != "" {
		p.URL = c.Pay.URL
	}
	if c.Pay.Ref != "" {
		p.Ref = c.Pay.Ref
	}
	return p
}

// CurrencyOf is the currency the case's Card buys in.
func (f CheckoutFile) CurrencyOf(c CheckoutVector) string {
	if c.CardCurrency != "" {
		return c.CardCurrency
	}
	return f.CardCurrency
}

// CheckoutVectors is the checkout cases.
func CheckoutVectors() (CheckoutFile, error) {
	var f CheckoutFile
	b, err := vectorFiles.ReadFile("testdata/checkouts.json")
	if err != nil {
		return f, err
	}
	err = json.Unmarshal(b, &f)
	return f, err
}
