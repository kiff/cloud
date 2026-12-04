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
func (s *Stripe) ApplyDiscount(ctx context.Context, subscriptionID string, d Discount) error {
	if subscriptionID == "" || d.CouponID == "" {
		return errors.New("stripe: applying a rate needs the subscription and the coupon")
	}
	form := url.Values{"discounts[0][coupon]": {d.CouponID}, "proration_behavior": {"none"}}
	return s.callKeyed(ctx, http.MethodPost, "/v1/subscriptions/"+url.PathEscape(subscriptionID), form, nil, "kiff-discount-"+d.ID+"-apply")
}

// RemoveDiscount takes every discount off the subscription, keyed by the
// rate it ends: the next invoice is at full price.
func (s *Stripe) RemoveDiscount(ctx context.Context, subscriptionID string, d Discount) error {
	if subscriptionID == "" {
		return errors.New("stripe: removing a rate needs the subscription")
	}
	form := url.Values{"discounts": {""}, "proration_behavior": {"none"}}
	return s.callKeyed(ctx, http.MethodPost, "/v1/subscriptions/"+url.PathEscape(subscriptionID), form, nil, "kiff-discount-"+d.ID+"-remove")
}

// PriceProducts are the Stripe products of prices, in order, read from
// Stripe: what a rate's coupon applies to.
func (s *Stripe) PriceProducts(ctx context.Context, prices []string) ([]string, error) {
	var out []string
	seen := map[string]bool{}
	for _, id := range prices {
		var p struct {
			Product string `json:"product"`
		}
		if err := s.call(ctx, http.MethodGet, "/v1/prices/"+url.PathEscape(id), nil, &p); err != nil {
			return nil, err
		}
		if p.Product == "" {
			return nil, fmt.Errorf("stripe: price %s has no product", id)
		}
		if !seen[p.Product] {
			seen[p.Product] = true
			out = append(out, p.Product)
		}
	}
	return out, nil
}
