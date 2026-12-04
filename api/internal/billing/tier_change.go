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
	if c.SubscriptionID == "" || c.Item.ID == "" || c.PriceID == "" || c.Key == "" {
		return TierChanged{}, errors.New("stripe: a tier change needs its subscription, item, price and key")
	}
	form := url.Values{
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
		"phases[1][iterations]":            {"1"},
		"phases[1][proration_behavior]":    {"none"},
	}
	// Both phases keep every price the subscription has; the second has the
	// new tier's in place of the Solo item's.
	replaced := false
	for i, it := range now.Items {
		q := strconv.Itoa(max(it.Quantity, 1))
		form.Set(fmt.Sprintf("phases[0][items][%d][price]", i), it.Price)
		form.Set(fmt.Sprintf("phases[0][items][%d][quantity]", i), q)
		next := it.Price
		if it.Price == c.Item.Price.ID {
			next, replaced = c.PriceID, true
		}
		form.Set(fmt.Sprintf("phases[1][items][%d][price]", i), next)
		form.Set(fmt.Sprintf("phases[1][items][%d][quantity]", i), q)
	}
	if !replaced {
		return TierChanged{}, fmt.Errorf("stripe: schedule %q doesn't hold the subscription's solo price", sc.ID)
	}
	if err := s.callKeyed(ctx, http.MethodPost, "/v1/subscription_schedules/"+url.PathEscape(sc.ID), form, &sc, c.Key+"-phases"); err != nil {
		return TierChanged{}, err
	}
	return TierChanged{From: time.Unix(now.EndDate, 0).UTC()}, nil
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
// nothing.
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
	var p TierPreview
	err := s.call(ctx, http.MethodPost, "/v1/invoices/create_preview", form, &p)
	return p, err
}
