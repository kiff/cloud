package purchase

import (
	_ "embed"
	"encoding/json"
	"net/url"
	"strings"
)

// Who buys and who sells, for the order screen's EU lines
// (design/purchase-companion-eu.md §0 and §3). Neither is read from the
// checkout page or the taf: who buys is the Card's, which the owner signed,
// and who sells is a row KIFF keeps for the shop, read from its own pages
// once and reviewed before it ships.

// Whom a purchase is made as (Buyer.As).
const (
	BuyerPerson   = "person"
	BuyerBusiness = "business"
)

// Buyer is whom a purchase is made as: a person, or a business named by the
// Card's invoice.
type Buyer struct {
	As      string `json:"as"`
	Company string `json:"company,omitempty"`
}

// BuyerOf is the case's buyer from the Card's answer (mandate's
// PurchaseRule.As) and its invoice's name: nil when the Card doesn't say.
func BuyerOf(as, invoiceName string) *Buyer {
	switch as {
	case BuyerPerson:
		return &Buyer{As: BuyerPerson}
	case BuyerBusiness:
		return &Buyer{As: BuyerBusiness, Company: strings.TrimSpace(invoiceName)}
	}
	return nil
}

// Seller is a shop's row: its legal name, the page with its address and
// contact (Notice), its terms of sale, how many days its own returns give
// (0: it takes none; nil: not read, never a guess), and the day it was read.
// Marketplace marks a shop that also sells for others: on a partner's item
// the shop isn't the seller, so its row names no seller (For) until the
// checkout itself says who sells. Withdrawal14 is true only when the shop's
// own terms, read that day, grant a person 14 days to withdraw: the order
// screen says a person may withdraw only then, never from the law alone (it
// doesn't hold outside the EU, nor for items the law excludes).
type Seller struct {
	LegalName   string `json:"legal_name"`
	Notice      string `json:"notice"`
	Terms       string `json:"terms"`
	ReturnsDays *int   `json:"returns_days"`
	ReadOn      string `json:"read_on"`
	Marketplace bool   `json:"marketplace,omitempty"`
	// omitempty: a row without it reads as before, so a case signed before it keeps its digest.
	Withdrawal14 bool `json:"withdrawal_14,omitempty"`
}

// MaxReturnsDays bounds a row's returns window: a year.
const MaxReturnsDays = 365

// problem says why a row isn't one KIFF can say, or "".
func (s Seller) problem() string {
	switch {
	case strings.TrimSpace(s.LegalName) == "" || s.LegalName != strings.TrimSpace(s.LegalName):
		return "no legal name"
	case !httpsPage(s.Notice):
		return "its notice isn't an https page"
	case !httpsPage(s.Terms):
		return "its terms aren't an https page"
	case s.ReturnsDays != nil && (*s.ReturnsDays < 0 || *s.ReturnsDays > MaxReturnsDays):
		return "its returns window isn't 0 to 365 days"
	case s.Marketplace:
		return "a marketplace's row names no seller"
	case len(s.ReadOn) != len("2006-01-02"):
		return "no day it was read"
	}
	return ""
}

func httpsPage(raw string) bool {
	u, err := url.Parse(raw)
	return err == nil && u.Scheme == "https" && u.Host != "" && u.User == nil && !strings.ContainsAny(raw, " \t\n")
}

// ShopRows are KIFF's rows, by the shop's site and country as a checkout
// reads them ("site|CC", the site in lower case).
type ShopRows map[string]Seller

// For is the row for a checkout's site and country, or nil: the exact site,
// never a host under it or above it, and never a marketplace's.
func (r ShopRows) For(site, country string) *Seller {
	s, ok := r[strings.ToLower(strings.TrimSpace(site))+"|"+strings.ToUpper(strings.TrimSpace(country))]
	if !ok || s.Marketplace {
		return nil
	}
	if s.ReturnsDays != nil {
		n := *s.ReturnsDays
		s.ReturnsDays = &n
	}
	return &s
}

//go:embed shop_rows.json
var shopRowsJSON []byte

// DefaultShopRows are the rows KIFF ships (shop_rows.json), each reviewed
// before it does. A row that isn't one KIFF can say is left out.
func DefaultShopRows() ShopRows {
	var rows ShopRows
	if json.Unmarshal(shopRowsJSON, &rows) != nil {
		return ShopRows{}
	}
	for k, s := range rows {
		if s.Marketplace {
			continue // kept, so For can tell it from a shop KIFF has no row for
		}
		if s.problem() != "" {
			delete(rows, k)
		}
	}
	return rows
}
