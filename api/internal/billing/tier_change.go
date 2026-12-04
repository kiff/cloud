package billing

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"time"
)

// MetaTierChange marks a subscription schedule KIFF made for a Solo tier
// change at period end; its value is the change's key (TierChangeKey), so a
// retried request finds the change it already made. A schedule without it
// isn't KIFF's, and is never released or reused.
const MetaTierChange = "kiff_tier_change"

// TierChange is one Solo tier change on a subscription Stripe bills, on
// kiff.dev: the subscription, its Solo item, and the price of the tier it
// goes to, which is always one KIFF pinned at boot (TierPrices), never one a
// request named.
type TierChange struct {
	SubscriptionID string
	Customer       string
	// Item is the subscription's Solo item: Solo, Solo Plus or Solo Max.
	Item SubscriptionItem
	// PriceID is the new tier's pinned price.
	PriceID string
	// Key is the change's idempotency key (TierChangeKey): every write
	// Stripe gets for it carries a key made from it, so a double tap or a
	// retry changes the plan once and invoices once.
	Key string
	// At is the time an upgrade is priced at (Stripe's proration date): the
	// confirm sheet's, so what's invoiced is what the sheet showed. Zero:
	// now, for a preview only; ChangeTierNow refuses it.
	At time.Time
	// Discounts are the ids of the subscription's discounts (an account's
	// rate): a change at period end carries them into the new tier.
	Discounts []string
}

// TierChangeKey is the key every Stripe write of one change carries, made
// from the account and the key its request sent: two accounts' requests
// never share one, and the request's own key isn't sent to Stripe as it came.
func TierChangeKey(tenantID, requestKey string) string {
	sum := sha256.Sum256([]byte(tenantID + "\x00" + requestKey))
	return "kiff-tier-" + hex.EncodeToString(sum[:16])
}

// TierChanged is what Stripe says of a change it was asked for. It never
// says the tier the account has: that's set only from Stripe's signed event
// once the change is in effect (Processor).
type TierChanged struct {
	// Pending: an upgrade whose invoice isn't paid yet. Stripe holds the
	// change (payment_behavior=pending_if_incomplete) until it is, and drops
	// it if it isn't; the plan stays as it was.
	Pending bool
	// InvoiceURL is Stripe's page to pay a pending upgrade's invoice on (a
	// card that needs the bank's confirmation), when there is one.
	InvoiceURL string
	// From is when a change at period end takes effect.
	From time.Time
}

// Schedule is the part of a subscription schedule KIFF reads.
type Schedule struct {
	ID          string            `json:"id"`
	Status      string            `json:"status"`
	EndBehavior string            `json:"end_behavior"`
	Metadata    map[string]string `json:"metadata"`
	Phases      []SchedulePhase   `json:"phases"`
	// CurrentPhase is the phase in force now, none before the schedule starts.
	CurrentPhase *struct {
		StartDate int64 `json:"start_date"`
		EndDate   int64 `json:"end_date"`
	} `json:"current_phase"`
}

// SchedulePhase is one phase of a schedule: from when to when, on which
// prices.
type SchedulePhase struct {
	StartDate int64 `json:"start_date"`
	EndDate   int64 `json:"end_date"`
	Items     []struct {
		Price    string `json:"price"`
		Quantity int    `json:"quantity"`
	} `json:"items"`
	// Discounts are the phase's discounts: an existing one by its id, a
	// coupon, or a promotion code. A schedule made from a subscription
	// carries the subscription's.
	Discounts []PhaseDiscount `json:"discounts"`
	// AutomaticTax is whether Stripe works out the phase's tax.
	AutomaticTax struct {
		Enabled bool `json:"enabled"`
	} `json:"automatic_tax"`
}

// PhaseDiscount is one discount on a schedule's phase; one of its fields is
// set.
type PhaseDiscount struct {
	Coupon        string `json:"coupon,omitempty"`
	Discount      string `json:"discount,omitempty"`
	PromotionCode string `json:"promotion_code,omitempty"`
}

// KIFFs says the schedule is a tier change KIFF made (MetaTierChange).
func (s Schedule) KIFFs() bool { return s.Metadata[MetaTierChange] != "" }

// Bare says the schedule is one Stripe made from the subscription and nothing
// changed since: one phase, on the subscription's own prices, no metadata. It
// changes nothing about the plan. A change at period end whose second write
// failed leaves one, and its retry finishes it.
func (s Schedule) Bare() bool {
	return len(s.Metadata) == 0 && len(s.Phases) == 1
}

// Live says the schedule still governs its subscription.
func (s Schedule) Live() bool { return s.Status == "not_started" || s.Status == "active" }

// SubscriptionSchedule reads schedule id as Stripe has it now.
func (s *Stripe) SubscriptionSchedule(ctx context.Context, id string) (Schedule, error) {
	var sc Schedule
	if id == "" {
		return sc, errors.New("stripe: no schedule")
	}
	err := s.call(ctx, http.MethodGet, "/v1/subscription_schedules/"+url.PathEscape(id), nil, &sc)
	return sc, err
}

// ChangeTierNow moves the subscription to the new tier's price at once: a new
// period starts today (billing_cycle_anchor=now), and its invoice is the new
// tier's month less the unused part of the old one (always_invoice). With
// pending_if_incomplete, Stripe changes nothing until that invoice is paid,
// so a refused card leaves the plan as it was. Only the Solo item changes.
func (s *Stripe) ChangeTierNow(ctx context.Context, c TierChange) (TierChanged, error) {
	if c.SubscriptionID == "" || c.Item.ID == "" || c.PriceID == "" || c.Key == "" || c.At.IsZero() {
		return TierChanged{}, errors.New("stripe: a tier change now needs its subscription, item, price, key and time")
	}
	form := url.Values{
		"proration_date":       {strconv.FormatInt(c.At.Unix(), 10)},
		"items[0][id]":         {c.Item.ID},
		"items[0][price]":      {c.PriceID},
		"items[0][quantity]":   {"1"},
		"billing_cycle_anchor": {"now"},
		"proration_behavior":   {"always_invoice"},
		"payment_behavior":     {"pending_if_incomplete"},
		"expand[]":             {"latest_invoice"},
	}
	var out struct {
		PendingUpdate *struct{} `json:"pending_update"`
		LatestInvoice *struct {
			Status           string `json:"status"`
			HostedInvoiceURL string `json:"hosted_invoice_url"`
		} `json:"latest_invoice"`
	}
	if err := s.callKeyed(ctx, http.MethodPost, "/v1/subscriptions/"+url.PathEscape(c.SubscriptionID), form, &out, c.Key+"-now"); err != nil {
		return TierChanged{}, err
	}
	res := TierChanged{Pending: out.PendingUpdate != nil}
	if res.Pending && out.LatestInvoice != nil && out.LatestInvoice.Status == "open" {
		res.InvoiceURL = out.LatestInvoice.HostedInvoiceURL
	}
	return res, nil
}

// ScheduleVersion is the Stripe API version the schedule's phases are set
// at. A phase's length is its duration from 2025-07-30.basil on, and the
// older iterations is refused from 2025-09-30.clover on, so neither works at
// every version an account can default to: this call names its own.
const ScheduleVersion = "2025-09-30.clover"

// ChangeTierAtPeriodEnd puts the change on a subscription schedule: this
// tier until the period ends, then the new one, after which the schedule
// lets the subscription go on by itself (end_behavior=release). Nothing is
// invoiced now, and the period's credits stay as they are. scheduleID is a
// bare schedule an earlier try of the same change left (Schedule.Bare), or
// "" to make one.
func (s *Stripe) ChangeTierAtPeriodEnd(ctx context.Context, c TierChange, scheduleID string) (TierChanged, error) {
	if c.SubscriptionID == "" || c.Item.ID == "" || c.PriceID == "" || c.Key == "" {
		return TierChanged{}, errors.New("stripe: a tier change needs its subscription, item, price and key")
	}
	var sc Schedule
	if scheduleID == "" {
		if err := s.callKeyed(ctx, http.MethodPost, "/v1/subscription_schedules", url.Values{"from_subscription": {c.SubscriptionID}}, &sc, c.Key+"-schedule"); err != nil {
			return TierChanged{}, err
		}
	} else {
		var err error
		if sc, err = s.SubscriptionSchedule(ctx, scheduleID); err != nil {
			return TierChanged{}, err
		}
	}
	if len(sc.Phases) == 0 || sc.ID == "" {
		return TierChanged{}, fmt.Errorf("stripe: schedule %q has no phase", sc.ID)
	}
	now := sc.Phases[0]
	if now.EndDate == 0 {
		return TierChanged{}, fmt.Errorf("stripe: schedule %q's phase has no end", sc.ID)
	}
	form := url.Values{
		"end_behavior":                     {"release"},
		"metadata[" + MetaTierChange + "]": {c.Key},
		"phases[0][start_date]":            {strconv.FormatInt(now.StartDate, 10)},
		"phases[0][end_date]":              {strconv.FormatInt(now.EndDate, 10)},
		"phases[0][proration_behavior]":    {"none"},
		// One month: every tier price is monthly (ResolveTierPrices).
		"phases[1][duration][interval]":       {"month"},
		"phases[1][duration][interval_count]": {"1"},
		"phases[1][proration_behavior]":       {"none"},
		// VAT as every checkout has it (automatic_tax), set on both phases
		// rather than left to what a phase inherits.
		"phases[0][automatic_tax][enabled]": {"true"},
		"phases[1][automatic_tax][enabled]": {"true"},
	}
	// Both phases keep the subscription's discounts (an account's rate):
	// setting phases without them would drop them. An existing discount is
	// carried by its id, so it keeps its own end; the subscription's own
	// list covers a phase that doesn't name them.
	for i, d := range phaseDiscounts(now.Discounts, c.Discounts) {
		for p := 0; p < 2; p++ {
			switch {
			case d.Discount != "":
				form.Set(fmt.Sprintf("phases[%d][discounts][%d][discount]", p, i), d.Discount)
			case d.Coupon != "":
				form.Set(fmt.Sprintf("phases[%d][discounts][%d][coupon]", p, i), d.Coupon)
			default:
				form.Set(fmt.Sprintf("phases[%d][discounts][%d][promotion_code]", p, i), d.PromotionCode)
			}
		}
	}
	// Both phases keep every price the subscription has; the second has the
	// new tier's in place of the Solo item's.
	replaced := false
	for i, it := range now.Items {
		setPhaseItem(form, 0, i, it.Price, it.Quantity)
		next := it.Price
		if it.Price == c.Item.Price.ID {
			next, replaced = c.PriceID, true
		}
		setPhaseItem(form, 1, i, next, it.Quantity)
	}
	if !replaced {
		return TierChanged{}, fmt.Errorf("stripe: schedule %q doesn't hold the subscription's solo price", sc.ID)
	}
	if err := s.callAt(ctx, http.MethodPost, "/v1/subscription_schedules/"+url.PathEscape(sc.ID), form, &sc, c.Key+"-phases", ScheduleVersion); err != nil {
		return TierChanged{}, err
	}
	return TierChanged{From: time.Unix(now.EndDate, 0).UTC()}, nil
}

// phaseDiscounts is the phase's discounts as the schedule lists them, once
// each; entries with nothing set are left out. A schedule made from the
// subscription lists the subscription's own discounts there (by coupon or by
// id), so the subscription's list is added only when the phase lists none:
// added beside them, one coupon would be on the phase twice, which Stripe
// refuses.
func phaseDiscounts(phase []PhaseDiscount, subscription []string) []PhaseDiscount {
	var out []PhaseDiscount
	seen := map[PhaseDiscount]bool{}
	for _, d := range phase {
		if (d == PhaseDiscount{}) || seen[d] {
			continue
		}
		seen[d] = true
		out = append(out, d)
	}
	if len(out) > 0 {
		return out
	}
	for _, id := range subscription {
		if d := (PhaseDiscount{Discount: id}); id != "" && !seen[d] {
			seen[d] = true
			out = append(out, d)
		}
	}
	return out
}

// setPhaseItem sets phase p's item i: its price, and its quantity when the
// schedule has one. A metered price has none (Stripe reads it as 0) and
// refuses one being set.
func setPhaseItem(form url.Values, p, i int, price string, quantity int) {
	form.Set(fmt.Sprintf("phases[%d][items][%d][price]", p, i), price)
	if quantity > 0 {
		form.Set(fmt.Sprintf("phases[%d][items][%d][quantity]", p, i), strconv.Itoa(quantity))
	}
}

// KeepTier releases a tier change KIFF scheduled (Schedule.KIFFs): the
// subscription goes on at its tier, as if the change was never asked for. A
// schedule that isn't KIFF's is never released.
func (s *Stripe) KeepTier(ctx context.Context, sc Schedule, key string) error {
	if !sc.KIFFs() {
		return fmt.Errorf("stripe: schedule %q isn't a tier change KIFF made", sc.ID)
	}
	return s.callKeyed(ctx, http.MethodPost, "/v1/subscription_schedules/"+url.PathEscape(sc.ID)+"/release", url.Values{}, nil, key+"-keep")
}

// TierPreview is what an upgrade now would invoice, for the confirm sheet:
// the amount in the currency's minor unit, VAT included.
type TierPreview struct {
	AmountDue int64  `json:"amount_due"`
	Currency  string `json:"currency"`
}

// PreviewTierNow asks Stripe what ChangeTierNow would invoice, writing
// nothing, priced at c.At (now when it's zero).
func (s *Stripe) PreviewTierNow(ctx context.Context, c TierChange) (TierPreview, error) {
	if c.SubscriptionID == "" || c.Customer == "" || c.Item.ID == "" || c.PriceID == "" {
		return TierPreview{}, errors.New("stripe: a preview needs the subscription, customer, item and price")
	}
	form := url.Values{
		"customer":                                   {c.Customer},
		"subscription":                               {c.SubscriptionID},
		"subscription_details[items][0][id]":         {c.Item.ID},
		"subscription_details[items][0][price]":      {c.PriceID},
		"subscription_details[items][0][quantity]":   {"1"},
		"subscription_details[billing_cycle_anchor]": {"now"},
		"subscription_details[proration_behavior]":   {"always_invoice"},
	}
	if !c.At.IsZero() {
		form.Set("subscription_details[proration_date]", strconv.FormatInt(c.At.Unix(), 10))
	}
	var p TierPreview
	err := s.call(ctx, http.MethodPost, "/v1/invoices/create_preview", form, &p)
	return p, err
}
