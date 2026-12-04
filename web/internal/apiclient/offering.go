package apiclient

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
)

// Offering is what KIFF sells the signed-in person's account in a channel
// (GET /v1/offering): the plans and packs, in display order, with the
// lines a plan screen draws, in the language asked for. On the web channel
// each item carries Stripe's price as KIFF pinned it. Buy marks what this
// account can buy here now; an item without it draws no Buy.
type Offering struct {
	Channel string `json:"channel"`
	Store   string `json:"store"`
	// Country is the buyer's country the words were decided for, for
	// display only; "" when none was known.
	Country string `json:"country,omitempty"`
	// BilledBy is who bills the account's plan (stripe, apple, google or
	// contract); "" with no plan.
	BilledBy string         `json:"billed_by,omitempty"`
	Items    []OfferingItem `json:"items"`
	Words    OfferingWords  `json:"words"`
}

// OfferingItem is one plan or pack.
type OfferingItem struct {
	ID   string `json:"id"`
	Kind string `json:"kind"` // "plan" or "pack"
	Name string `json:"name"`
	// Who is who a plan is for; WhoKey and BadgeKey are the lines' keys in
	// KIFF's catalog.
	Who     string `json:"who,omitempty"`
	WhoKey  string `json:"who_key,omitempty"`
	Credits int64  `json:"credits"`
	// Line is the credits as a row: "3,000 credits a month", "500 credits".
	Line string `json:"line,omitempty"`
	// BarPct is a plan's credits against the largest plan's, 0-100.
	BarPct   float64        `json:"bar_pct,omitempty"`
	Included []string       `json:"included,omitempty"`
	Product  string         `json:"product,omitempty"`
	Price    *OfferingPrice `json:"price,omitempty"`
	Current  bool           `json:"current,omitempty"`
	Badge    string         `json:"badge,omitempty"`
	BadgeKey string         `json:"badge_key,omitempty"`
	// Featured is the one plan a plan screen opens on.
	Featured bool `json:"featured,omitempty"`
	Buy      bool `json:"buy,omitempty"`
	// Change is what choosing a plan does to the account's plan ("upgrade"
	// or "downgrade"); "" when there's no plan to change. ChangeNote says it
	// in the reader's language ("Your new monthly credits start now.").
	Change     string `json:"change,omitempty"`
	ChangeNote string `json:"change_note,omitempty"`
}

// OfferingPrice is an item's price in the web channel: Text in the reader's
// language ("€49"), and the price of 1,000 credits ("€16.33").
type OfferingPrice struct {
	Cents       int64  `json:"cents"`
	Currency    string `json:"currency"`
	Text        string `json:"text"`
	PerThousand string `json:"per_thousand,omitempty"`
	// VAT is "included" when the price includes VAT.
	VAT string `json:"vat,omitempty"`
}

// OfferingWords are the lines that depend on the account or the channel;
// each is "" when it doesn't apply.
type OfferingWords struct {
	Renews     string `json:"renews,omitempty"`
	PacksTitle string `json:"packs_title,omitempty"`
	PacksSub   string `json:"packs_sub,omitempty"`
	// CancelFirst and BilledElsewhere stand where the plans' buttons would.
	CancelFirst     string `json:"cancel_first,omitempty"`
	BilledElsewhere string `json:"billed_elsewhere,omitempty"`
	// None is drawn when nothing is on sale here.
	None     string `json:"none,omitempty"`
	PerMonth string `json:"per_month,omitempty"`
}

// Plans are the offering's plans, in order.
func (o *Offering) Plans() []OfferingItem { return o.ofKind("plan") }

// Packs are the offering's packs, in order.
func (o *Offering) Packs() []OfferingItem { return o.ofKind("pack") }

func (o *Offering) ofKind(kind string) []OfferingItem {
	if o == nil {
		return nil
	}
	var out []OfferingItem
	for _, it := range o.Items {
		if it.Kind == kind {
			out = append(out, it)
		}
	}
	return out
}

// Item is the item with id, and whether there is one.
func (o *Offering) Item(id string) (OfferingItem, bool) {
	if o != nil && id != "" {
		for _, it := range o.Items {
			if it.ID == id {
				return it, true
			}
		}
	}
	return OfferingItem{}, false
}

// Buyable says a Buy may be drawn and posted for it here, on the web: KIFF's
// buy, a product, and not the account's plan; and for a plan, no plan to
// replace. A web checkout starts a subscription and never changes one, so a
// plan is never bought while the account's plan is billed (by kiff.dev or
// another channel, whatever buy says), a plan is current, or KIFF names a
// change. These are the web cases of the shared buy vector
// (testdata/offering/offering-buy.json, from tafs's vectors/offering-buy.json).
func (o *Offering) Buyable(it OfferingItem) bool {
	if o == nil || !it.Buy || it.Product == "" || it.Current {
		return false
	}
	switch it.Kind {
	case "pack":
		return true
	case "plan":
		_, current := o.CurrentPlan()
		return o.BilledBy == "" && it.Change == "" && !current
	}
	return false
}

// Changeable says a plan's tier may be changed in place here, on kiff.dev:
// Stripe bills the account's Solo, and KIFF names the change and sells it
// (which it does only while tier_changes_web is on). The API checks it all
// again.
func (o *Offering) Changeable(it OfferingItem) bool {
	return o != nil && o.BilledBy == "stripe" && it.Kind == "plan" && it.Buy && !it.Current &&
		(it.Change == "upgrade" || it.Change == "downgrade")
}

// CurrentPlan is the plan the account is on, when the offering lists it.
func (o *Offering) CurrentPlan() (OfferingItem, bool) {
	for _, it := range o.Plans() {
		if it.Current {
			return it, true
		}
	}
	return OfferingItem{}, false
}

// OfferingBearer reads what KIFF sells the caller's account in channel
// ("web"), with its lines in lang (a KIFF language tag).
//
// Errors: 401 → ErrUnauthorized; any other non-2xx wraps the status.
func (c *Client) OfferingBearer(ctx context.Context, bearer, channel, lang string) (*Offering, error) {
	q := url.Values{"channel": {channel}}
	if lang != "" {
		q.Set("lang", lang)
	}
	body, err := c.do(ctx, bearer, http.MethodGet, "/v1/offering?"+q.Encode(), nil)
	if err != nil {
		return nil, err
	}
	var o Offering
	if err := json.Unmarshal(body, &o); err != nil {
		return nil, fmt.Errorf("apiclient: decode offering: %w", err)
	}
	return &o, nil
}
