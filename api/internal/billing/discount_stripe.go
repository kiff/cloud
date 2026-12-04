package billing

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
)

// DiscountCoupon is the Stripe coupon a rate is charged with: percent off,
// for the months up to its end, only on the products it covers, named as the
// customer reads it on the invoice ("20% off, until 30 Jun 2027"). A coupon,
// never a promotion code: nobody can type it.
type DiscountCoupon struct {
	Discount Discount
	// Products are the Stripe products of the prices it covers.
	Products []string
	// Name is what the invoice and the receipt print.
	Name string
}

// CreateDiscountCoupon makes the rate's coupon, keyed by the rate's id, so a
// retry makes one. It answers the coupon's id.
func (s *Stripe) CreateDiscountCoupon(ctx context.Context, c DiscountCoupon) (string, error) {
	d := c.Discount
	if d.ID == "" || d.TenantID == "" || len(c.Products) == 0 || c.Name == "" {
		return "", errors.New("stripe: a rate's coupon needs its id, account, products and name")
	}
	form := url.Values{
		"percent_off":                    {strconv.Itoa(d.Rate)},
		"duration":                       {"repeating"},
		"duration_in_months":             {strconv.Itoa(d.Months())},
		"name":                           {c.Name},
		"redeem_by":                      {strconv.FormatInt(d.EndsAt.Unix(), 10)},
		"metadata[" + MetaDiscount + "]": {d.ID},
		"metadata[" + MetaTenant + "]":   {d.TenantID},
	}
	for i, p := range c.Products {
		form.Set(fmt.Sprintf("applies_to[products][%d]", i), p)
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := s.callKeyed(ctx, http.MethodPost, "/v1/coupons", form, &out, "kiff-discount-"+d.ID+"-coupon"); err != nil {
		return "", err
	}
	if out.ID == "" {
		return "", errors.New("stripe: a coupon without an id")
	}
	return out.ID, nil
}

// DeleteDiscountCoupon deletes a rate's coupon, so no checkout can carry it
// again. Deleting it doesn't take it off a subscription (RemoveDiscount does).
// One already gone is done.
func (s *Stripe) DeleteDiscountCoupon(ctx context.Context, couponID string) error {
	if couponID == "" {
		return nil
	}
	err := s.call(ctx, http.MethodDelete, "/v1/coupons/"+url.PathEscape(couponID), nil, nil)
	var se *StripeError
	if errors.As(err, &se) && se.Status == http.StatusNotFound {
		return nil
	}
	return err
}

// ApplyDiscount puts a rate's coupon on the account's subscription, keyed
// by the rate, from its next invoice; nothing is prorated or invoiced now.
// The coupon becomes the subscription's only discount. While a schedule
// governs the subscription (a tier change waiting for the period's end), it's
// set on the schedule's phases instead, the one now and those after it, so the
// next phase keeps it (setScheduleDiscounts).
func (s *Stripe) ApplyDiscount(ctx context.Context, subscriptionID string, d Discount) error {
	if subscriptionID == "" || d.CouponID == "" {
		return errors.New("stripe: applying a rate needs the subscription and the coupon")
	}
	key := "kiff-discount-" + d.ID + "-apply"
	if done, err := s.setScheduleDiscounts(ctx, subscriptionID, []PhaseDiscount{{Coupon: d.CouponID}}, key); done || err != nil {
		return err
	}
	form := url.Values{"discounts[0][coupon]": {d.CouponID}, "proration_behavior": {"none"}}
	return s.callKeyed(ctx, http.MethodPost, "/v1/subscriptions/"+url.PathEscape(subscriptionID), form, nil, key)
}

// RemoveDiscount takes every discount off the subscription, keyed by the
// rate it ends: the next invoice is at full price. While a schedule governs
// the subscription, it takes them off the schedule's phases, the one now and
// those after it, so the next phase doesn't put the rate back.
func (s *Stripe) RemoveDiscount(ctx context.Context, subscriptionID string, d Discount) error {
	if subscriptionID == "" {
		return errors.New("stripe: removing a rate needs the subscription")
	}
	key := "kiff-discount-" + d.ID + "-remove"
	if done, err := s.setScheduleDiscounts(ctx, subscriptionID, nil, key); done || err != nil {
		return err
	}
	form := url.Values{"discounts": {""}, "proration_behavior": {"none"}}
	return s.callKeyed(ctx, http.MethodPost, "/v1/subscriptions/"+url.PathEscape(subscriptionID), form, nil, key)
}

// setScheduleDiscounts sets discounts on every phase of the schedule that
// governs the subscription, from the one in force now on (none: no
// discount), and says done. With no schedule, or one that no longer governs
// it, it does nothing and says not done: the subscription itself is written.
// Only a schedule KIFF made (a tier change) or a bare one is written. Each
// phase is sent back as the schedule has it (dates, prices, quantities, tax),
// with nothing prorated, at ScheduleVersion; keyed by key. Any other live
// schedule may carry phase settings KIFF doesn't send back, which a write
// would reset, so it's ErrScheduleNotKIFFs and nothing is written, neither
// the schedule nor the subscription.
func (s *Stripe) setScheduleDiscounts(ctx context.Context, subscriptionID string, discounts []PhaseDiscount, key string) (done bool, err error) {
	sub, err := s.Subscription(ctx, subscriptionID)
	if err != nil || sub.Schedule == "" {
		return false, err
	}
	sc, err := s.SubscriptionSchedule(ctx, sub.Schedule)
	if err != nil || !sc.Live() {
		return false, err
	}
	if !sc.KIFFs() && !sc.Bare() {
		return true, ErrScheduleNotKIFFs
	}
	var from int64
	if sc.CurrentPhase != nil {
		from = sc.CurrentPhase.StartDate
	}
	form := url.Values{"proration_behavior": {"none"}}
	n := 0
	for _, ph := range sc.Phases {
		if ph.StartDate < from || len(ph.Items) == 0 {
			continue
		}
		pre := fmt.Sprintf("phases[%d]", n)
		if n == 0 {
			form.Set(pre+"[start_date]", strconv.FormatInt(ph.StartDate, 10))
		}
		if ph.EndDate != 0 {
			form.Set(pre+"[end_date]", strconv.FormatInt(ph.EndDate, 10))
		}
		form.Set(pre+"[proration_behavior]", "none")
		form.Set(pre+"[automatic_tax][enabled]", strconv.FormatBool(ph.AutomaticTax.Enabled))
		for i, it := range ph.Items {
			setPhaseItem(form, n, i, it.Price, it.Quantity)
		}
		if len(discounts) == 0 {
			form.Set(pre+"[discounts]", "")
		}
		for i, d := range discounts {
			form.Set(fmt.Sprintf("%s[discounts][%d][coupon]", pre, i), d.Coupon)
		}
		n++
	}
	if n == 0 {
		return false, fmt.Errorf("stripe: schedule %q has no phase from now on", sc.ID)
	}
	return true, s.callAt(ctx, http.MethodPost, "/v1/subscription_schedules/"+url.PathEscape(sc.ID), form, nil, key+"-schedule", ScheduleVersion)
}

// CoveredPrice is one price a rate covers, as Stripe has it now: its id,
// its product (what the coupon applies to) and what it costs, in the
// currency's minor unit.
type CoveredPrice struct {
	ID         string
	Product    string
	UnitAmount int64
	Currency   string
}

// CoveredPrices reads the prices a rate covers from Stripe: those pinned at
// boot by id (ids), and the active price on each lookup key (lookupKeys:
// Company's seat). A price that can't be read, or has no product or no
// amount, is an error: a rate is checked against every price it covers or
// isn't set.
func (s *Stripe) CoveredPrices(ctx context.Context, ids, lookupKeys []string) ([]CoveredPrice, error) {
	var out []CoveredPrice
	add := func(id, product string, amount int64, cur string) error {
		if id == "" || product == "" || amount <= 0 {
			return fmt.Errorf("stripe: price %q has no product or no amount", id)
		}
		out = append(out, CoveredPrice{ID: id, Product: product, UnitAmount: amount, Currency: cur})
		return nil
	}
	for _, id := range ids {
		var p struct {
			ID         string `json:"id"`
			Product    string `json:"product"`
			UnitAmount int64  `json:"unit_amount"`
			Currency   string `json:"currency"`
		}
		if err := s.call(ctx, http.MethodGet, "/v1/prices/"+url.PathEscape(id), nil, &p); err != nil {
			return nil, err
		}
		if err := add(p.ID, p.Product, p.UnitAmount, p.Currency); err != nil {
			return nil, err
		}
	}
	for _, key := range lookupKeys {
		var list struct {
			Data []struct {
				ID         string `json:"id"`
				Product    string `json:"product"`
				UnitAmount int64  `json:"unit_amount"`
				Currency   string `json:"currency"`
			} `json:"data"`
		}
		if err := s.call(ctx, http.MethodGet, "/v1/prices", url.Values{"lookup_keys[]": {key}, "active": {"true"}}, &list); err != nil {
			return nil, err
		}
		if len(list.Data) != 1 {
			return nil, fmt.Errorf("stripe: no one active price %s", key)
		}
		p := list.Data[0]
		if err := add(p.ID, p.Product, p.UnitAmount, p.Currency); err != nil {
			return nil, err
		}
	}
	return out, nil
}
