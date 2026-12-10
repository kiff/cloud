package purchase

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/url"
	"regexp"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/currency"
)

// CheckoutLabel is what planque signs a checkout block under, apart from
// its sealed fill's describe, so neither passes for the other.
const CheckoutLabel = "planque/checkout/v1"

// CheckoutLabelV2 is the block that carries its own amount in minor units,
// its expiry and a single-use nonce: the one a browser pay is counted by.
const CheckoutLabelV2 = "planque/checkout/v2"

// ToolBrowsePay is the relay's call that pays a checkout: deciding it opens
// its purchase case.
const ToolBrowsePay = "browse_pay"

// CheckoutBlock is planque's signed account of the checkout a pay acts on:
// what it read at browse_checkout and kept, for this account, this pay and
// this grant. A case is built from it alone, never from the taf's words.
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
	// TaxIncluded is whether the page says its tax is in its total ("incl.",
	// "TTC", "inkl."): true, false (on top), or omitted when it doesn't say.
	// The page's word, so KIFF holds it to the figures (FromCheckout).
	TaxIncluded *bool          `json:"tax_included,omitempty"`
	Merchant    *BlockMerchant `json:"merchant,omitempty"`
	Delivery    *Address       `json:"delivery,omitempty"`
	// DeliveryConflict is planque's word that the form's address fields
	// disagree (two shipping sets, or a hidden field naming another
	// address part): then it carries no delivery, and KIFF refuses.
	DeliveryConflict  bool      `json:"delivery_conflict,omitempty"`
	StripeProfile     string    `json:"stripe_profile,omitempty"`
	StripeProfileFrom string    `json:"stripe_profile_from,omitempty"`
	ReadAt            time.Time `json:"read_at"`
	// v2: the total in the currency's minor units, at the currency's own
	// scale, computed by planque before signing, so KIFF never counts a
	// decimal; the site's registrable domain; when the read stops holding;
	// and a nonce KIFF takes once.
	TotalMinor *int64     `json:"total_minor,omitempty"`
	Scale      *int       `json:"scale,omitempty"`
	SiteDomain string     `json:"site_domain,omitempty"`
	Expires    *time.Time `json:"expires,omitempty"`
	Nonce      string     `json:"nonce,omitempty"`
	// Tokens is planque's word that it can pay this checkout by token (its
	// token client is set). KIFF reads it, never assumes it: left out, the
	// path is a card fill.
	Tokens bool `json:"tokens,omitempty"`
}

// BlockMerchant is the shop as its page names itself.
type BlockMerchant struct {
	Name    string `json:"name"`
	Country string `json:"country,omitempty"`
}

// ErrBlock: a checkout block that isn't this pay's, or is too old.
var ErrBlock = errors.New("purchase: the checkout block isn't this pay's")

// Check says why b can't open a case for the pay op in tenant at now, or
// nil: its label, account and pay, and a read no older than a case's
// time, and not from the future.
func (b CheckoutBlock) Check(tenant, op string, now time.Time) error {
	bad := func(why string) error { return fmt.Errorf("%w: %s", ErrBlock, why) }
	switch {
	case b.V == CheckoutLabelV2:
		if why := b.v2(now); why != "" {
			return bad(why)
		}
	case b.V != CheckoutLabel:
		return bad("it isn't " + CheckoutLabel + " or " + CheckoutLabelV2)
	case b.TotalMinor != nil || b.Scale != nil || b.SiteDomain != "" || b.Expires != nil || b.Nonce != "":
		return bad("a v1 block carries none of v2's fields")
	}
	switch {
	case b.Tenant != tenant:
		return bad("it's for another account")
	case b.Op == "" || b.Op != op:
		return bad("it's for another pay")
	case b.ReadAt.IsZero() || now.Sub(b.ReadAt) > ValidFor*time.Second || b.ReadAt.Sub(now) > time.Minute:
		return bad("its read is older than a case's 15 minutes, or in the future")
	case strings.TrimSpace(b.Site) == "" || strings.TrimSpace(b.Ref) == "":
		return bad("it names no site or no control")
	}
	return nil
}

// v2 says why a v2 block's own fields don't hold at now, or "": its amount
// at the currency's own scale, its page under its site's registrable
// domain, an expiry within a case's 15 minutes of its read and not passed,
// and a nonce of 16 random bytes.
func (b CheckoutBlock) v2(now time.Time) string {
	cur := strings.ToUpper(strings.TrimSpace(b.Currency))
	switch {
	case b.TotalMinor == nil || *b.TotalMinor < 0:
		return "it gives no total in minor units"
	case b.Scale == nil || *b.Scale != Exponent(cur):
		return "its scale isn't " + cur + "'s"
	case !sameMinor(b.Total, cur, *b.TotalMinor):
		return "its total in minor units isn't the total it shows"
	case b.Expires == nil || !b.Expires.After(b.ReadAt) || b.Expires.Sub(b.ReadAt) > ValidFor*time.Second:
		return "its expiry isn't within a case's 15 minutes of its read"
	case !now.Before(*b.Expires):
		return "it has expired"
	case !nonce.MatchString(b.Nonce):
		return "its nonce isn't 16 bytes in base64url"
	}
	u, err := url.Parse(b.URL)
	if err != nil || u.Scheme != "https" || u.User != nil {
		return "its page isn't an https address"
	}
	host := strings.ToLower(strings.TrimSuffix(u.Hostname(), "."))
	// Signed in lower case, as a registrable domain is written: never folded here.
	domain := b.SiteDomain
	switch {
	case domain == "" || strings.Trim(domain, "abcdefghijklmnopqrstuvwxyz0123456789-.") != "":
		return "its site's domain isn't a lower-case host name"
	case host != strings.ToLower(strings.TrimSpace(b.Site)):
		return "its page isn't on its site"
	case host != domain && !strings.HasSuffix(host, "."+domain):
		return "its site isn't under its site's domain"
	}
	return ""
}

// sameMinor says the total a block shows is n in the currency's minor units.
func sameMinor(total, currency string, n int64) bool {
	v, err := MinorUnits(total, currency)
	return err == nil && v == n
}

// nonce is 16 bytes in base64url with no padding.
var nonce = regexp.MustCompile(`^[A-Za-z0-9_-]{21}[AQgw]$`)

// Exponent is the currency's minor unit, as MinorUnits counts it (ISO
// 4217), or -1 for a currency KIFF doesn't know, which no scale equals.
func Exponent(cur string) int {
	if e, ok := currency.Exponent(cur); ok {
		return e
	}
	return -1
}

// Read is the block as a checkout read. The path is the case's to decide:
// a token where the shop's own site names its Stripe profile and planque
// says it can pay by token, else a card fill. A token that's off steps to a
// card fill, never stops (design/payment-route-choice.md, rule c): without
// it, a shop naming its profile would stop at planque's "tokens are off"
// where a card fill would pay.
func (b CheckoutBlock) Read() CheckoutRead {
	r := CheckoutRead{Site: b.Site, Lines: b.Lines, Shipping: b.Shipping, Tax: b.Tax, TaxIncluded: b.TaxIncluded, Total: b.Total, Currency: b.Currency,
		StripeProfile: b.StripeProfile, StripeProfileFrom: b.StripeProfileFrom, Path: "card_fill", TotalMinor: b.TotalMinor}
	if b.Merchant != nil {
		r.Name, r.Country = b.Merchant.Name, b.Merchant.Country
	}
	if b.Delivery != nil {
		r.Delivery = *b.Delivery
	}
	r.DeliveryConflict = b.DeliveryConflict
	if b.StripeProfile != "" && b.Tokens {
		r.Path = "token"
	}
	return r
}

// CaseIDFor is the one case a pay opens: the same id each time the pay is
// decided, so a retry finds its case, never a second one.
func CaseIDFor(tenant, op string) string {
	sum := sha256.Sum256([]byte("kiff-purchase|" + tenant + "|" + op))
	return "pc_" + hex.EncodeToString(sum[:12])
}

// OpenOnce opens c's first version, or answers the case's latest version
// when the pay opened it already (a retry): one pay, one case.
func (s *Store) OpenOnce(ctx context.Context, c Case) (Row, error) {
	if r, err := s.Latest(ctx, c.Tenant, c.CaseID); err == nil {
		return r, nil
	} else if !errors.Is(err, ErrNoCase) {
		return Row{}, err
	}
	if _, err := s.Open(ctx, c); err != nil {
		// Two at once: the other opened it.
		if r, lerr := s.Latest(ctx, c.Tenant, c.CaseID); lerr == nil {
			return r, nil
		}
		return Row{}, err
	}
	return s.Latest(ctx, c.Tenant, c.CaseID)
}
