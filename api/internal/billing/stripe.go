package billing

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
)

// The v1 catalog's prices, by lookup key. The catalog
// script creates them, in test mode and
// live, and these keys are how KIFF finds them in either. v1 sells
// monthly only. The packs' one-time prices are named in the pack table
// (packs.Catalog), not here.
const (
	// PriceSoloMonthly is Solo on the web, the same plan the app stores sell
	// (one offering everywhere), to an account no app store bills.
	PriceSoloMonthly = "kiff_solo_monthly"
	// PriceSoloPlusMonthly and PriceSoloMaxMonthly are Solo's heavier tiers
	// on the web: the same plan, Solo, with more credits each period
	// (meter.SoloIncluded). Sold only while the solo_tiers switch is on, to
	// an account no app store bills (packs.Catalog's tiers are the stores').
	PriceSoloPlusMonthly = "kiff_solo_plus_monthly"
	PriceSoloMaxMonthly  = "kiff_solo_max_monthly"
	PriceTeamMonthly     = "kiff_team_monthly" // per seat: what kiff.dev sells as Company
	PriceActionOverage   = "kiff_action_overage"
	// PriceCreditOverage bills Company's credits past the period's
	// included ones (seats × meter.CompanyCreditsPerSeat), €0.01 each.
	PriceCreditOverage = "kiff_credit_overage"
	// PriceTaskOverage is retired: tasks past the included ones come from
	// packs. No new subscription carries it, and an existing one has it
	// dropped on its next update (DropTaskOverage).
	PriceTaskOverage = "kiff_task_overage"
)

// Checkout and payment metadata keys, set by KIFF on the pack checkouts it
// opens: the pack, and the member's request it answers with who answered.
const (
	MetaPack       = "kiff_pack"
	MetaRequest    = "kiff_request"
	MetaAnsweredBy = "kiff_answered_by"
)

// The meters' event names, which the overage prices are on.
const (
	MeterEventTask   = "kiff_task"
	MeterEventAction = "kiff_action"
	MeterEventCredit = "kiff_credit"
)

// MetaTenant is the subscription and checkout metadata key naming the
// KIFF account, set by KIFF on the sessions it creates, so every
// subscription event resolves its account.
const MetaTenant = "kiff_tenant"

// MetaAppleCredit marks a Team subscription whose first days are the
// unused days of the account's App Store Solo, credited when it moved to
// Team: it runs as Team, unbilled, until they end.
const MetaAppleCredit = "kiff_apple_credit"

// Stripe is the v1 offer's Stripe client: checkout for a plan, and Team's
// seats. Hand-rolled over the REST API like the rest of this package.
type Stripe struct {
	secretKey  string
	httpClient *http.Client
	apiBase    string

	mu     sync.Mutex
	prices map[string]string // lookup key → price id
}

// NewStripe returns a client for secretKey; nil when it's empty.
func NewStripe(secretKey string, opts ...PortalOption) *Stripe {
	if strings.TrimSpace(secretKey) == "" {
		return nil
	}
	p := &PortalClient{httpClient: &http.Client{Timeout: 15 * time.Second}, apiBase: stripeAPIBase}
	for _, o := range opts {
		o(p)
	}
	return &Stripe{secretKey: secretKey, httpClient: p.httpClient, apiBase: p.apiBase, prices: map[string]string{}}
}

// StripeError is Stripe's refusal: its HTTP status, its error code
// ("resource_missing", "charge_already_refunded", …) and its message.
type StripeError struct {
	Path    string
	Status  int
	Code    string
	Message string
}

func (e *StripeError) Error() string {
	return fmt.Sprintf("stripe %s: %s (status %d)", e.Path, e.Message, e.Status)
}

// call sends a form request and decodes the JSON answer into out.
func (s *Stripe) call(ctx context.Context, method, path string, form url.Values, out any) error {
	return s.callKeyed(ctx, method, path, form, out, "")
}

// callKeyed is call with an Idempotency-Key, so a retried write is done once.
func (s *Stripe) callKeyed(ctx context.Context, method, path string, form url.Values, out any, idempotencyKey string) error {
	return s.callAt(ctx, method, path, form, out, idempotencyKey, "")
}

// callAt is callKeyed at a fixed Stripe API version (Stripe-Version), for a
// request whose parameters differ between versions; "" is the account's own.
func (s *Stripe) callAt(ctx context.Context, method, path string, form url.Values, out any, idempotencyKey, version string) error {
	var body *strings.Reader
	target := s.apiBase + path
	if method == http.MethodGet {
		if len(form) > 0 {
			target += "?" + form.Encode()
		}
		body = strings.NewReader("")
	} else {
		body = strings.NewReader(form.Encode())
	}
	req, err := http.NewRequestWithContext(ctx, method, target, body)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+s.secretKey)
	req.Header.Set("Content-Type", "application/x-www-form-urlencoded")
	setAPIVersion(req)
	if idempotencyKey != "" {
		req.Header.Set("Idempotency-Key", idempotencyKey)
	}
	if version != "" {
		req.Header.Set("Stripe-Version", version)
	}
	resp, err := s.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("stripe %s: %w", path, err)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		var e struct {
			Error *struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		_ = json.NewDecoder(resp.Body).Decode(&e)
		se := &StripeError{Path: path, Status: resp.StatusCode, Message: "stripe error"}
		if e.Error != nil {
			se.Code = e.Error.Code
			if e.Error.Message != "" {
				se.Message = e.Error.Message
			}
		}
		return se
	}
	if out == nil {
		return nil
	}
	return json.NewDecoder(resp.Body).Decode(out)
}

// Price is the price id for a lookup key, read once and kept.
func (s *Stripe) Price(ctx context.Context, lookupKey string) (string, error) {
	s.mu.Lock()
	id, ok := s.prices[lookupKey]
	s.mu.Unlock()
	if ok {
		return id, nil
	}
	var out struct {
		Data []struct {
			ID string `json:"id"`
		} `json:"data"`
	}
	form := url.Values{"lookup_keys[]": {lookupKey}, "active": {"true"}}
	if err := s.call(ctx, http.MethodGet, "/v1/prices", form, &out); err != nil {
		return "", err
	}
	if len(out.Data) != 1 {
		return "", fmt.Errorf("stripe: no active price %s: run the catalog script", lookupKey)
	}
	s.mu.Lock()
	s.prices[lookupKey] = out.Data[0].ID
	s.mu.Unlock()
	return out.Data[0].ID, nil
}

// priceInfo is what KIFF checks of a price before it pins it: its ID, amount,
// currency, whether VAT is inside the amount, and one-time or monthly.
type priceInfo struct {
	ID          string `json:"id"`
	UnitAmount  int64  `json:"unit_amount"`
	Currency    string `json:"currency"`
	TaxBehavior string `json:"tax_behavior"`
	Type        string `json:"type"`
	Recurring   *struct {
		Interval      string `json:"interval"`
		IntervalCount int    `json:"interval_count"`
	} `json:"recurring"`
}

// priceOf reads the one active price on a lookup key, as it is now (never
// from the cache, which holds IDs only).
func (s *Stripe) priceOf(ctx context.Context, lookupKey string) (priceInfo, error) {
	var out struct {
		Data []priceInfo `json:"data"`
	}
	form := url.Values{"lookup_keys[]": {lookupKey}, "active": {"true"}}
	if err := s.call(ctx, http.MethodGet, "/v1/prices", form, &out); err != nil {
		return priceInfo{}, err
	}
	if len(out.Data) != 1 || out.Data[0].ID == "" {
		return priceInfo{}, fmt.Errorf("stripe: no active price %s: run the catalog script", lookupKey)
	}
	return out.Data[0], nil
}

// Checkout is a checkout for one account.
type Checkout struct {
	TenantID string
	// CustomerID is the account's Stripe customer, once it has one; else
	// Stripe makes one, from Email.
	CustomerID, Email string
	// Plan is "team" (Company), or Solo at a tier on the web: "solo",
	// "solo_plus" or "solo_max" (WebPlanPrice).
	Plan string
	// PriceID is Solo's price at that tier as KIFF pinned it at boot
	// (TierPrices.IDFor): a Solo checkout is opened on it alone, never on
	// whatever price the lookup key holds now.
	PriceID string
	// Seats is Team's people who run things; at least one.
	Seats int
	// TrialEnd starts the subscription billed from then: only for the App
	// Store Solo days an account already paid for (AppleCredit). Zero:
	// billed from now. No plan has a free trial.
	TrialEnd time.Time
	// AppleCredit marks TrialEnd as the end of the App Store Solo days the
	// account already paid for, credited as Team days, not a trial.
	AppleCredit bool
	// Discount is the account's rate on its plan, when one applies now: its
	// coupon goes on the subscription the checkout makes.
	Discount *Discount
	// SuccessURL and CancelURL are where Stripe sends the person back.
	SuccessURL, CancelURL string
}

// CreateCheckout opens a Stripe Checkout session for c and returns its URL.
// The subscription carries Company's seats and its two metered prices, KIFF
// actions and credits past the included ones; Stripe Tax computes VAT, the
// company's VAT id is collected, and a card is taken. A price Stripe doesn't
// have fails the checkout: Company is never sold without its overage.
func (s *Stripe) CreateCheckout(ctx context.Context, c Checkout) (string, error) {
	type lineItem struct {
		key      string
		quantity int
	}
	var items []lineItem
	pinned := ""
	if _, ok := WebPlanPrice(c.Plan); ok {
		// Solo at a tier: its one pinned monthly price, quantity one, and no
		// overage (Solo's credits past the included ones come from packs). No
		// trial.
		if !c.TrialEnd.IsZero() || c.AppleCredit {
			return "", fmt.Errorf("stripe: a solo tier is billed from its first day")
		}
		if c.PriceID == "" {
			return "", fmt.Errorf("stripe: %s has no pinned price", c.Plan)
		}
		pinned = c.PriceID
		items = []lineItem{{"", 1}}
	} else if c.Plan == "team" {
		items = []lineItem{{PriceTeamMonthly, max(c.Seats, tenant.TeamMinSeats)}, {PriceActionOverage, 0}, {PriceCreditOverage, 0}}
	} else {
		return "", fmt.Errorf("stripe: no plan %q to check out", c.Plan)
	}
	form := url.Values{}
	for i, item := range items {
		id := pinned
		if item.key != "" {
			var err error
			if id, err = s.Price(ctx, item.key); err != nil {
				return "", err
			}
		}
		form.Set(fmt.Sprintf("line_items[%d][price]", i), id)
		if item.quantity > 0 {
			form.Set(fmt.Sprintf("line_items[%d][quantity]", i), strconv.Itoa(item.quantity))
		}
	}
	form.Set("mode", "subscription")
	form.Set("client_reference_id", c.TenantID)
	form.Set("metadata["+MetaTenant+"]", c.TenantID)
	form.Set("subscription_data[metadata]["+MetaTenant+"]", c.TenantID)
	form.Set("automatic_tax[enabled]", "true")
	form.Set("tax_id_collection[enabled]", "true")
	form.Set("billing_address_collection", "required")
	noticeBeforePayment(form)
	cardOnly(form)
	form.Set("payment_method_collection", "always")
	form.Set("success_url", c.SuccessURL)
	form.Set("cancel_url", c.CancelURL)
	if c.CustomerID != "" {
		form.Set("customer", c.CustomerID)
		// Tax ids and the billing address are kept on the customer.
		form.Set("customer_update[address]", "auto")
		form.Set("customer_update[name]", "auto")
	} else if c.Email != "" {
		form.Set("customer_email", c.Email)
	}
	if !c.TrialEnd.IsZero() {
		form.Set("subscription_data[trial_end]", strconv.FormatInt(c.TrialEnd.Unix(), 10))
	}
	if c.AppleCredit && !c.TrialEnd.IsZero() {
		form.Set("subscription_data[metadata]["+MetaAppleCredit+"]", "1")
	}
	if d := c.Discount; d != nil && d.CouponID != "" {
		// The account's rate: its coupon, and never a promotion code field.
		form.Set("discounts[0][coupon]", d.CouponID)
		form.Set("metadata["+MetaDiscount+"]", d.ID)
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := s.call(ctx, http.MethodPost, "/v1/checkout/sessions", form, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", fmt.Errorf("stripe: checkout session without a url")
	}
	return out.URL, nil
}

// WebPlanPrice is the lookup key of Solo, at the tier plan names, on the
// web: "solo", or a tier (TierPrice). False for anything else.
func WebPlanPrice(plan string) (string, bool) {
	if plan == "solo" {
		return PriceSoloMonthly, true
	}
	return TierPrice(plan)
}

// JapanNotice is the line every checkout shows on Stripe's own page, above
// its pay button: the Terms the buyer accepts by paying, and Japan's seller
// notice, which its law asks a buyer to be able to read on the screen where
// they decide, both linked. Every web sale goes through Stripe's page,
// including a checkout an app opens directly, so it's shown there and not
// only on kiff.dev's pages. One line in English for every buyer: the session
// sets no locale, so Stripe shows its own words in the browser's language.
// The Japanese title links the notice in Japanese.
const JapanNotice = "By paying you accept KIFF's [Terms](https://kiff.dev/terms). " +
	"Japan: [seller notice](https://kiff.dev/legal/japan) · [特定商取引法に基づく表記](https://kiff.dev/legal/japan/ja)."

// noticeBeforePayment puts JapanNotice on a checkout's page.
func noticeBeforePayment(form url.Values) {
	form.Set("custom_text[submit][message]", JapanNotice)
}

// cardOnly offers a card and nothing else on every web checkout, whatever
// the Stripe account has switched on: the pricing page says "Pay by card",
// and a pack's credits come when it's paid, which a debit that confirms
// days later (and can fail after) wouldn't keep. Apple Pay and Google Pay
// still show, as Stripe offers them as cards. Another method is the
// owner's decision, made here, never in the dashboard alone.
func cardOnly(form url.Values) {
	form.Set("payment_method_types[0]", "card")
}

// TierPrice is the lookup key of the Solo tier sold on the web as plan
// ("solo_plus" or "solo_max"): KIFF's own config, the only place a tier's
// price comes from. False for anything else, which is never sold.
func TierPrice(plan string) (string, bool) {
	switch plan {
	case "solo_plus":
		return PriceSoloPlusMonthly, true
	case "solo_max":
		return PriceSoloMaxMonthly, true
	}
	return "", false
}

// PackCheckout is a checkout for one pack.
type PackCheckout struct {
	TenantID string
	// CustomerID is the account's Stripe customer, once it has one; else
	// Stripe makes one, from Email.
	CustomerID, Email string
	// Pack is the pack's id in the table, and PriceID its one-time price as
	// KIFF pinned it at boot (PackPrices.IDFor): never whatever price the
	// pack's lookup key holds now.
	Pack, PriceID string
	// RequestID is the member's request this pack answers, and AnsweredBy
	// who is buying it; both "" when it answers none.
	RequestID, AnsweredBy string
	// Discount is the account's rate on packs, when one applies now: the
	// session carries its coupon and its id, which the payment is granted
	// on (Processor.paidAsPinned).
	Discount *Discount
	// SuccessURL and CancelURL are where Stripe sends the person back.
	SuccessURL, CancelURL string
}

// CreatePackCheckout opens a one-time Stripe Checkout payment for a pack
// and returns its URL. The session and its payment carry the account and
// the pack, so the completed payment records the pack (Processor), and a
// refund finds it.
func (s *Stripe) CreatePackCheckout(ctx context.Context, c PackCheckout) (string, error) {
	if c.TenantID == "" || c.Pack == "" || c.PriceID == "" {
		return "", fmt.Errorf("stripe: a pack checkout needs its account, pack and pinned price")
	}
	price := c.PriceID
	form := url.Values{}
	form.Set("mode", "payment")
	form.Set("line_items[0][price]", price)
	form.Set("line_items[0][quantity]", "1")
	form.Set("client_reference_id", c.TenantID)
	meta := map[string]string{MetaTenant: c.TenantID, MetaPack: c.Pack}
	if c.RequestID != "" {
		meta[MetaRequest] = c.RequestID
		meta[MetaAnsweredBy] = c.AnsweredBy
	}
	if d := c.Discount; d != nil && d.CouponID != "" {
		// The account's rate: its coupon, and its id for the grant. Never a
		// promotion code field.
		form.Set("discounts[0][coupon]", d.CouponID)
		meta[MetaDiscount] = d.ID
	}
	for k, v := range meta {
		form.Set("metadata["+k+"]", v)
		form.Set("payment_intent_data[metadata]["+k+"]", v)
	}
	form.Set("automatic_tax[enabled]", "true")
	form.Set("tax_id_collection[enabled]", "true")
	form.Set("billing_address_collection", "required")
	noticeBeforePayment(form)
	cardOnly(form)
	form.Set("success_url", c.SuccessURL)
	form.Set("cancel_url", c.CancelURL)
	if c.CustomerID != "" {
		form.Set("customer", c.CustomerID)
		form.Set("customer_update[address]", "auto")
		form.Set("customer_update[name]", "auto")
	} else {
		// A customer, so a later plan or pack is billed to the same one.
		form.Set("customer_creation", "always")
		if c.Email != "" {
			form.Set("customer_email", c.Email)
		}
	}
	var out struct {
		URL string `json:"url"`
	}
	if err := s.call(ctx, http.MethodPost, "/v1/checkout/sessions", form, &out); err != nil {
		return "", err
	}
	if out.URL == "" {
		return "", fmt.Errorf("stripe: checkout session without a url")
	}
	return out.URL, nil
}

// DropTaskOverage brings sub's metered prices in line with the catalog,
// with nothing prorated: the retired task overage price goes (tasks are
// no longer metered, so it would bill nothing), and a Team (Company)
// subscription gains the credit overage price if it lacks it, so its
// credits past the included ones are billed. True when it changed one.
func (s *Stripe) DropTaskOverage(ctx context.Context, sub Subscription) (bool, error) {
	changed, team, credits := false, false, false
	for _, it := range sub.Items.Data {
		switch it.Price.LookupKey {
		case PriceTeamMonthly:
			team = true
		case PriceCreditOverage:
			credits = true
		case PriceTaskOverage:
			if it.ID == "" {
				continue
			}
			form := url.Values{"proration_behavior": {"none"}}
			if err := s.call(ctx, http.MethodDelete, "/v1/subscription_items/"+url.PathEscape(it.ID), form, nil); err != nil {
				return changed, err
			}
			changed = true
		}
	}
	if team && !credits && sub.ID != "" {
		price, err := s.Price(ctx, PriceCreditOverage)
		if err != nil {
			return changed, err
		}
		form := url.Values{"subscription": {sub.ID}, "price": {price}, "proration_behavior": {"none"}}
		if err := s.call(ctx, http.MethodPost, "/v1/subscription_items", form, nil); err != nil {
			return changed, err
		}
		changed = true
	}
	return changed, nil
}

// SetSeats sets the Team subscription's seats, at least one, from the next
// invoice: no proration, so a seat added mid-period is billed from the
// next one. Its metered prices are brought in line with the update
// (DropTaskOverage).
func (s *Stripe) SetSeats(ctx context.Context, subscriptionID string, seats int) error {
	sub, err := s.Subscription(ctx, subscriptionID)
	if err != nil {
		return err
	}
	seatsErr := s.setSeats(ctx, sub, seats)
	// After the seats, so a failure to drop the retired price never holds
	// a seat change back; the next update tries again.
	if _, err := s.DropTaskOverage(ctx, sub); err != nil && seatsErr == nil {
		return fmt.Errorf("stripe: the seats are set, but the metered prices stay as they were until the next update: %w", err)
	}
	return seatsErr
}

func (s *Stripe) setSeats(ctx context.Context, sub Subscription, seats int) error {
	seats = max(seats, tenant.TeamMinSeats)
	for _, it := range sub.Items.Data {
		if it.Price.LookupKey != PriceTeamMonthly {
			continue
		}
		if it.Quantity == seats {
			return nil
		}
		form := url.Values{"quantity": {strconv.Itoa(seats)}, "proration_behavior": {"none"}}
		return s.call(ctx, http.MethodPost, "/v1/subscription_items/"+url.PathEscape(it.ID), form, nil)
	}
	return fmt.Errorf("stripe: subscription %s has no Team seats", sub.ID)
}

// Subscription is what KIFF reads of a Stripe subscription.
type Subscription struct {
	ID       string `json:"id"`
	Customer string `json:"customer"`
	Status   string `json:"status"`
	// LatestInvoice is the subscription's last invoice, its first one just
	// after a checkout: what's refunded when a second subscription is
	// cancelled.
	LatestInvoice string            `json:"latest_invoice"`
	Metadata      map[string]string `json:"metadata"`
	TrialStart    int64             `json:"trial_start"`
	TrialEnd      int64             `json:"trial_end"`
	// The period is on the subscription in older API versions and on
	// each item in newer ones; Period reads either.
	CurrentPeriodStart int64 `json:"current_period_start"`
	CurrentPeriodEnd   int64 `json:"current_period_end"`
	Items              struct {
		Data []SubscriptionItem `json:"data"`
	} `json:"items"`
	// PendingUpdate is set while a change waits for its invoice to be paid
	// (payment_behavior=pending_if_incomplete); Schedule is the schedule
	// that governs the subscription, if one does (a tier change at period
	// end). Either is a change already asked for.
	PendingUpdate *struct {
		ExpiresAt int64 `json:"expires_at"`
	} `json:"pending_update"`
	Schedule string `json:"schedule"`
	// Discounts are the ids of the discounts on the subscription (an
	// account's rate), as Stripe lists them unexpanded.
	Discounts []string `json:"discounts"`
}

// SubscriptionItem is one price on a subscription.
type SubscriptionItem struct {
	ID                 string `json:"id"`
	Quantity           int    `json:"quantity"`
	CurrentPeriodStart int64  `json:"current_period_start"`
	CurrentPeriodEnd   int64  `json:"current_period_end"`
	Price              struct {
		ID        string `json:"id"`
		LookupKey string `json:"lookup_key"`
	} `json:"price"`
}

// Plan is the subscription's plan ("solo" or "team") and its seats, from
// its base price; "" when it has neither. Solo Plus and Solo Max are Solo
// (Tier says which).
func (s Subscription) Plan() (plan string, seats int, item SubscriptionItem) {
	for _, it := range s.Items.Data {
		switch it.Price.LookupKey {
		case PriceSoloMonthly, PriceSoloPlusMonthly, PriceSoloMaxMonthly:
			return "solo", 1, it
		case PriceTeamMonthly:
			return "team", it.Quantity, it
		}
	}
	return "", 0, SubscriptionItem{}
}

// TierItem is the subscription's item on a Solo tier's lookup key, and
// which tier that key names; false when it has none. The key alone grants
// nothing: a lookup key can be moved to another price, so the processor
// grants the tier only when the item's price ID is one KIFF pinned for it
// (TierPrices).
func (s Subscription) TierItem() (SubscriptionItem, tenant.SoloTier, bool) {
	for _, it := range s.Items.Data {
		switch it.Price.LookupKey {
		case PriceSoloPlusMonthly:
			return it, tenant.TierPlus, true
		case PriceSoloMaxMonthly:
			return it, tenant.TierMax, true
		}
	}
	return SubscriptionItem{}, tenant.TierSolo, false
}

// TierPrices are the price IDs of Solo, Solo Plus and Solo Max as Stripe has
// them for KIFF's lookup keys, resolved once at boot and kept: Solo at a tier
// is granted only for these. A deliberate price change is a restart, which resolves
// them again.
type TierPrices map[string]tenant.SoloTier

// ResolveTierPrices reads Solo's three prices' IDs: each active, monthly,
// with VAT inside the amount (KIFF's prices are VAT included). A tier whose
// price isn't so is left out, so it's never sold or granted on the web.
//
// Amounts are what each pinned price costs a buyer, by web plan ("solo",
// "solo_plus", "solo_max"), read in the same call as its ID: a price whose
// amount or currency can't be counted (currency.Exponent) has none, so no
// price is shown for it.
func (s *Stripe) ResolveTierPrices(ctx context.Context) (TierPrices, Amounts, error) {
	out, amounts := TierPrices{}, Amounts{}
	var errs []error
	for key, tier := range map[string]tenant.SoloTier{PriceSoloMonthly: tenant.TierSolo, PriceSoloPlusMonthly: tenant.TierPlus, PriceSoloMaxMonthly: tenant.TierMax} {
		p, err := s.priceOf(ctx, key)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if p.Type != "recurring" || p.Recurring == nil || p.Recurring.Interval != "month" || p.Recurring.IntervalCount != 1 || p.TaxBehavior != "inclusive" {
			errs = append(errs, fmt.Errorf("stripe: %s (%s) isn't monthly with VAT included: not pinned", key, p.ID))
			continue
		}
		out[p.ID] = tier
		amounts.add(webPlanOf[tier], p)
	}
	return out, amounts, errors.Join(errs...)
}

// webPlanOf is the web plan each tier is sold as.
var webPlanOf = map[tenant.SoloTier]string{tenant.TierSolo: "solo", tenant.TierPlus: "solo_plus", tenant.TierMax: "solo_max"}

// Amount is what a buyer pays for a price pinned at boot, VAT included:
// Minor in the currency's minor unit as ISO 4217 sets it (none for JPY or
// KRW), and Currency, its code in upper case.
type Amount struct {
	Minor    int64
	Currency string
}

// Amounts are the pinned prices' amounts, by what kiff.dev sells: a web
// plan ("solo", "solo_plus", "solo_max") or a pack's id. They're read with
// the price IDs at boot and kept, so the price shown is the price charged.
type Amounts map[string]Amount

// add keeps p's amount as item's, when it can be counted.
func (a Amounts) add(item string, p priceInfo) {
	code := strings.ToUpper(strings.TrimSpace(p.Currency))
	if _, ok := currency.Exponent(code); !ok || p.UnitAmount <= 0 || item == "" {
		return
	}
	a[item] = Amount{Minor: p.UnitAmount, Currency: code}
}

// IDFor is the pinned price ID of Solo at the tier a web plan names
// ("solo", "solo_plus", "solo_max"); false when that price isn't pinned.
func (p TierPrices) IDFor(plan string) (string, bool) {
	want := map[string]tenant.SoloTier{"solo": tenant.TierSolo, "solo_plus": tenant.TierPlus, "solo_max": tenant.TierMax}[plan]
	if want == "" {
		return "", false
	}
	for id, tier := range p {
		if tier == want {
			return id, true
		}
	}
	return "", false
}

// PackPrices are the one-time prices of the packs kiff.dev sells as Stripe has
// them for the catalog's lookup keys, price ID → pack ID, resolved once at
// boot and kept: a pack's checkout is opened, and its payment granted, only on
// these. A deliberate price change is a restart.
type PackPrices map[string]string

// IDFor is the pinned price ID of pack; false when it isn't pinned.
func (p PackPrices) IDFor(pack string) (string, bool) {
	for id, name := range p {
		if name == pack {
			return id, true
		}
	}
	return "", false
}

// ResolvePackPrices pins each pack kiff.dev sells (a Stripe price, an amount
// and currency in the table, and not sold once per account): its lookup key's
// one active price, one-time, at exactly the table's amount and currency, with
// VAT inside the amount. Any other pack is left out, so it's never sold or
// granted on the web. Amounts are each pinned pack's amount, by pack id, as
// ResolveTierPrices' are.
func (s *Stripe) ResolvePackPrices(ctx context.Context, sold []packs.Pack) (PackPrices, Amounts, error) {
	out, amounts := PackPrices{}, Amounts{}
	var errs []error
	for _, pack := range sold {
		if pack.StripePrice == "" || pack.Once {
			continue
		}
		if pack.Amount <= 0 || pack.Currency == "" {
			errs = append(errs, fmt.Errorf("stripe: pack %s has no amount and currency in the table: not pinned", pack.ID))
			continue
		}
		p, err := s.priceOf(ctx, pack.StripePrice)
		if err != nil {
			errs = append(errs, err)
			continue
		}
		if p.Type != "one_time" || p.UnitAmount != int64(pack.Amount) || !strings.EqualFold(p.Currency, pack.Currency) || p.TaxBehavior != "inclusive" {
			errs = append(errs, fmt.Errorf("stripe: %s (%s) is %s %d %s, %s; the table says one_time %d %s, inclusive: not pinned",
				pack.StripePrice, p.ID, p.Type, p.UnitAmount, p.Currency, p.TaxBehavior, pack.Amount, pack.Currency))
			continue
		}
		out[p.ID] = pack.ID
		amounts.add(pack.ID, p)
	}
	return out, amounts, errors.Join(errs...)
}

// CheckoutLines reads the price IDs a checkout session sold.
func (s *Stripe) CheckoutLines(ctx context.Context, sessionID string) ([]string, error) {
	if sessionID == "" {
		return nil, fmt.Errorf("stripe: checkout lines: no session")
	}
	var out struct {
		Data []struct {
			Price struct {
				ID string `json:"id"`
			} `json:"price"`
		} `json:"data"`
		HasMore bool `json:"has_more"`
	}
	if err := s.call(ctx, http.MethodGet, "/v1/checkout/sessions/"+url.PathEscape(sessionID)+"/line_items", url.Values{"limit": {"10"}}, &out); err != nil {
		return nil, err
	}
	if out.HasMore {
		return nil, fmt.Errorf("stripe: checkout lines: more than 10 on %s", sessionID)
	}
	ids := make([]string, 0, len(out.Data))
	for _, l := range out.Data {
		ids = append(ids, l.Price.ID)
	}
	return ids, nil
}

// CancelSubscription ends subscription id now, with nothing prorated. It's
// idempotent: a subscription already ended, or one Stripe no longer has, is
// done, so a retried event writes its record instead of erroring forever.
func (s *Stripe) CancelSubscription(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	sub, err := s.Subscription(ctx, id)
	if gone(err) {
		return nil
	} else if err != nil {
		return err
	}
	switch strings.ToLower(sub.Status) {
	case "canceled", "incomplete_expired":
		return nil
	}
	err = s.callKeyed(ctx, http.MethodDelete, "/v1/subscriptions/"+url.PathEscape(id), url.Values{"prorate": {"false"}}, nil, "kiff-cancel-"+id)
	if gone(err) {
		return nil
	}
	return err
}

// gone says Stripe has no such object any more.
func gone(err error) bool {
	var se *StripeError
	return errors.As(err, &se) && (se.Code == "resource_missing" || se.Status == http.StatusNotFound)
}

// RefundInvoice refunds all of invoice id's payment, once. Only a paid
// invoice is refunded: an unpaid one (an incomplete subscription's) charged
// nothing. It's idempotent: the refund carries an Idempotency-Key, and one
// already made is done.
func (s *Stripe) RefundInvoice(ctx context.Context, id string) error {
	if id == "" {
		return nil
	}
	var inv struct {
		Status        string `json:"status"`
		AmountPaid    int64  `json:"amount_paid"`
		PaymentIntent string `json:"payment_intent"`
		Charge        string `json:"charge"`
	}
	err := s.call(ctx, http.MethodGet, "/v1/invoices/"+url.PathEscape(id), nil, &inv)
	if gone(err) {
		return nil
	} else if err != nil {
		return err
	}
	if inv.Status != "paid" || inv.AmountPaid <= 0 {
		return nil
	}
	form := url.Values{}
	switch {
	case inv.PaymentIntent != "":
		form.Set("payment_intent", inv.PaymentIntent)
	case inv.Charge != "":
		form.Set("charge", inv.Charge)
	default:
		return nil
	}
	err = s.callKeyed(ctx, http.MethodPost, "/v1/refunds", form, nil, "kiff-refund-"+id)
	var se *StripeError
	if errors.As(err, &se) && se.Code == "charge_already_refunded" {
		return nil
	}
	return err
}

// Period is the subscription's current billing period: the subscription's
// own (older API versions), else its plan item's, else the first item's that
// has one (newer versions keep it on each item, and every item of a
// subscription shares it).
func (s Subscription) Period() (from, to time.Time, ok bool) {
	start, end := s.CurrentPeriodStart, s.CurrentPeriodEnd
	if start == 0 || end == 0 {
		_, _, it := s.Plan()
		start, end = it.CurrentPeriodStart, it.CurrentPeriodEnd
	}
	for _, it := range s.Items.Data {
		if start != 0 && end != 0 {
			break
		}
		start, end = it.CurrentPeriodStart, it.CurrentPeriodEnd
	}
	if start == 0 || end == 0 {
		return time.Time{}, time.Time{}, false
	}
	return time.Unix(start, 0).UTC(), time.Unix(end, 0).UTC(), true
}

// Subscription reads subscription id as Stripe has it now.
func (s *Stripe) Subscription(ctx context.Context, id string) (Subscription, error) {
	var sub Subscription
	err := s.call(ctx, http.MethodGet, "/v1/subscriptions/"+url.PathEscape(id), nil, &sub)
	return sub, err
}

// Charge is the part of a charge KIFF reads: whose it is, and the invoice it
// paid (a plan's), if any.
type Charge struct {
	ID       string `json:"id"`
	Customer string `json:"customer"`
	Invoice  string `json:"invoice"`
}

// Charge reads charge id as Stripe has it now.
func (s *Stripe) Charge(ctx context.Context, id string) (Charge, error) {
	var c Charge
	err := s.call(ctx, http.MethodGet, "/v1/charges/"+url.PathEscape(id), nil, &c)
	return c, err
}
