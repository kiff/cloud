package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/offering"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

// checkoutFromUpgrade is the checkout body's "from" when the web's point of
// sale, app.kiff.dev/upgrade, started it (a Solo tier or a pack): Stripe
// then sends the browser back there, saying what was paid for, or as it was
// when the person cancels. Without it (Settings, the dashboard, the apps),
// or with any other value, a checkout returns to Settings. The addresses are
// fixed: the body only picks one of the two, and no address is ever taken
// from it.
const (
	checkoutFromUpgrade = "upgrade"

	upgradePath     = "/upgrade"
	upgradePaidPlan = "/upgrade?paid=plan"
	upgradePaidPack = "/upgrade?paid=pack"

	settingsPath     = "/dashboard/settings"
	settingsPlanDone = "/dashboard/settings?billing=done"
	settingsPackDone = "/dashboard/settings?pack=done"
)

// returnURLs are where Stripe sends the browser back to after a Solo tier
// (pack false) or a pack: /upgrade's addresses when /upgrade started the
// checkout, Settings' otherwise.
func (h *BillingCheckoutHandler) returnURLs(fromUpgrade, pack bool) (success, cancel string) {
	switch {
	case fromUpgrade && pack:
		return h.appBaseURL + upgradePaidPack, h.appBaseURL + upgradePath
	case fromUpgrade:
		return h.appBaseURL + upgradePaidPlan, h.appBaseURL + upgradePath
	case pack:
		return h.appBaseURL + settingsPackDone, h.appBaseURL + settingsPath
	default:
		return h.appBaseURL + settingsPlanDone, h.appBaseURL + settingsPath
	}
}

// CheckoutOpener opens a Stripe Checkout session; *billing.Stripe is one.
type CheckoutOpener interface {
	CreateCheckout(ctx context.Context, c billing.Checkout) (string, error)
	CreatePackCheckout(ctx context.Context, c billing.PackCheckout) (string, error)
}

// MembersLister lists an account's live members; the membership store is one.
type MembersLister interface {
	List(ctx context.Context, tenantID string) ([]membership.Member, error)
}

// BillingCheckoutHandler opens the v1 checkout on the web:
//
//	POST /v1/me/billing/checkout {"plan": "team", "seats": n}                    → {"url": …}
//	POST /v1/me/billing/checkout {"plan": "solo" | "solo_plus" | "solo_max"}    → {"url": …}
//	POST /v1/me/billing/checkout {"pack": "credits-500", "request_id": "pr_…"}  → {"url": …}
//
// No plan has a free trial: a plan is billed from its first day, with a
// card taken at checkout. An account moving from the App Store's Solo to
// Team keeps the Solo days it paid for as Team days (TrialEnd with
// AppleCredit). Team's
// seats start at the account's admins and editors, at least 2. An account
// that already has a subscription changes it in the billing portal
// instead, and one Apple bills is never sold a plan here. A pack is a
// one-time payment, whoever bills the plan; with a member's request, it
// answers it. Stripe's checkout is on the web: no phone reaches this
// route.
//
// Solo, and the packs of credits, are sold here as in the app stores: one
// offering everywhere. Solo Plus and Solo Max are sold here while the
// solo_tiers switch is on. Solo at any tier goes only to an account no app
// store bills: the plan names one of KIFF's own prices (billing.WebPlanPrice),
// never a price, amount or product the request sends, and the tier comes from
// the subscription's price on Stripe's signed event (billing.Processor). A
// Solo an app store bills is changed in that store.
type BillingCheckoutHandler struct {
	tenants    tenant.Store
	stripe     CheckoutOpener
	members    MembersLister
	catalog    packs.Catalog
	requests   packs.Requests
	appBaseURL string
	logger     *slog.Logger
	now        func() time.Time
	// tiersOn says the solo_tiers switch is on. Nil: Solo Plus and Solo Max
	// aren't sold here (WithTiers).
	tiersOn func(ctx context.Context) bool
	// soloPrices and packPrices are the prices pinned at boot (WithPrices): a
	// plan or pack is sold here only on its pinned price. Nil: none is.
	soloPrices billing.TierPrices
	packPrices billing.PackPrices
	// offered says an item is on sale on the web now (WithOffering). Nil:
	// nothing is, so no checkout opens.
	offered func(ctx context.Context, item string) bool
	// rates are the accounts' rates, and ratesOn the ops_discounts switch
	// (WithRates): a checkout carries the account's rate while it's in
	// force and covers what's bought. Nil or off: none does.
	rates   billing.DiscountStore
	ratesOn func(ctx context.Context) bool
}

// WithRates has a checkout carry the account's rate (set in /ops) while the
// ops_discounts switch is on.
func (h *BillingCheckoutHandler) WithRates(rates billing.DiscountStore, on func(ctx context.Context) bool) *BillingCheckoutHandler {
	if h != nil {
		h.rates, h.ratesOn = rates, on
	}
	return h
}

// rateFor is the account's rate a checkout carries now: open, in force,
// with its coupon made, and covering the plan (plan) or the packs. None when
// rates are off. A rate that can't be read is an error: the checkout
// doesn't open at a price the account wasn't promised.
func (h *BillingCheckoutHandler) rateFor(ctx context.Context, tenantID string, plan bool) (*billing.Discount, error) {
	if h.rates == nil || h.ratesOn == nil || !h.ratesOn(ctx) {
		return nil, nil
	}
	d, ok, err := h.rates.Open(ctx, tenantID)
	if err != nil {
		return nil, err
	}
	if !ok || d.CouponID == "" || !d.ActiveAt(h.now().UTC()) || (plan && !d.CoversPlan()) || (!plan && !d.CoversPacks()) {
		return nil, nil
	}
	return &d, nil
}

// noRate answers a checkout whose rate can't be read.
func (h *BillingCheckoutHandler) noRate(w http.ResponseWriter, r *http.Request, tenantID string, err error) {
	h.logger.ErrorContext(r.Context(), "billing: checkout: the account's rate can't be read", slog.String("tenant", tenantID), slog.String("err", err.Error()))
	writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "checkout unavailable"})
}

// WithOffering opens a checkout only for what's on sale on the web now
// (offering.IsOffered, from the sold.<item>.web switches): a cell switched
// off refuses its checkout. A reader that can't read the switches says every
// one is off, so a checkout fails closed.
func (h *BillingCheckoutHandler) WithOffering(items []offering.Item, on func(ctx context.Context, name string) bool) *BillingCheckoutHandler {
	if h != nil && on != nil {
		h.offered = func(ctx context.Context, item string) bool {
			return offering.IsOffered(items, func(name string) bool { return on(ctx, name) }, offering.Request{Channel: offering.Web}, item)
		}
	}
	return h
}

// onSale says item is on sale on the web now; never without WithOffering.
func (h *BillingCheckoutHandler) onSale(ctx context.Context, item string) bool {
	return h.offered != nil && h.offered(ctx, item)
}

// WithPrices sells Solo at a tier, and a pack, only on the price pinned at boot
// for it (billing.ResolveTierPrices, ResolvePackPrices): one KIFF didn't pin is
// refused before any checkout opens, so nobody pays for what isn't granted.
func (h *BillingCheckoutHandler) WithPrices(solo billing.TierPrices, packs billing.PackPrices) *BillingCheckoutHandler {
	if h != nil {
		h.soloPrices, h.packPrices = solo, packs
	}
	return h
}

// WithTiers sells Solo Plus and Solo Max while on says the solo_tiers switch
// is on.
func (h *BillingCheckoutHandler) WithTiers(on func(ctx context.Context) bool) *BillingCheckoutHandler {
	if h != nil {
		h.tiersOn = on
	}
	return h
}

// WithPacks sells the packs in catalog, answering requests.
func (h *BillingCheckoutHandler) WithPacks(catalog packs.Catalog, requests packs.Requests) *BillingCheckoutHandler {
	if h != nil {
		h.catalog, h.requests = catalog, requests
	}
	return h
}

// NewBillingCheckoutHandler returns nil when stripe isn't configured,
// leaving the route unmounted.
func NewBillingCheckoutHandler(tenants tenant.Store, stripe CheckoutOpener, members MembersLister, appBaseURL string, logger *slog.Logger) *BillingCheckoutHandler {
	if tenants == nil || stripe == nil {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &BillingCheckoutHandler{tenants: tenants, stripe: stripe, members: members,
		appBaseURL: strings.TrimRight(appBaseURL, "/"), logger: logger, now: time.Now}
}

// WithClock sets the clock, for tests.
func (h *BillingCheckoutHandler) WithClock(now func() time.Time) *BillingCheckoutHandler {
	h.now = now
	return h
}

// Register mounts the route.
func (h *BillingCheckoutHandler) Register(mux *http.ServeMux) {
	if h == nil {
		return
	}
	mux.HandleFunc("POST /v1/me/billing/checkout", h.checkout)
}

func (h *BillingCheckoutHandler) checkout(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || id.Tenant == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to an account"})
		return
	}
	if id.AgentID != "" || (id.MemberRole != "" && !membership.Can(id.MemberRole, membership.CapBilling)) || (id.MemberRole == "" && !id.ManagesAccount()) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "choosing the plan is the account's billing admin's"})
		return
	}
	var body struct {
		Plan      string `json:"plan"`
		Yearly    bool   `json:"yearly"`
		Seats     int    `json:"seats"`
		Pack      string `json:"pack"`
		RequestID string `json:"request_id"`
		From      string `json:"from"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10)).Decode(&body); err == nil && body.Pack != "" && body.Plan == "" {
		h.packCheckout(w, r, id, body.Pack, strings.TrimSpace(body.RequestID), body.From == checkoutFromUpgrade)
		return
	} else if _, solo := billing.WebPlanPrice(body.Plan); err == nil && solo {
		h.soloCheckout(w, r, id, body.Plan, body.Yearly, body.From == checkoutFromUpgrade)
		return
	} else if err != nil || body.Plan != "team" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": `send {"plan": "team", "seats": 1} or {"pack": "<pack>"}`})
		return
	}
	if body.Yearly {
		// v1 sells monthly only.
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "plans are monthly"})
		return
	}
	if !h.onSale(r.Context(), offering.Company) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "plan_not_sold",
			"message": words.OfferingWordsFor(r.Header.Get("Accept-Language")).Line(words.OfferNotSold)})
		return
	}
	t, err := h.tenants.Get(r.Context(), id.Tenant)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "billing: checkout: read account failed", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "checkout unavailable"})
		return
	}
	l := tenant.PlanFor(t)
	if l.Canonical == tenant.PlanInternal || l.Canonical == tenant.PlanCompany {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this account's plan is arranged with KIFF"})
		return
	}
	if tenant.BillingSourceOf(t) == tenant.BillingGoogle {
		// One billing source per account: Google Play's Solo is managed
		// in Google Play (no move to Team here yet).
		writeJSON(w, http.StatusConflict, map[string]string{"error": "billed_by_google",
			"message": "Google Play bills this account's plan. Cancel it in Google Play first to choose a plan here."})
		return
	}
	apple := tenant.BillingSourceOf(t) == tenant.BillingApple
	if apple && (body.Plan != "team" || l.Canonical != tenant.PlanSolo) {
		// One billing source per account: Solo stays Apple's, and only a paid
		// Solo moves to Team here. A store free trial (none is offered on Solo
		// today) would become paid Solo beside Team.
		writeJSON(w, http.StatusConflict, map[string]string{"error": "billed_by_apple",
			"message": "Apple bills this account's plan. Cancel it with Apple first to choose a plan here."})
		return
	}
	if !apple {
		switch status, _ := t.Metadata[billing.MetaBillingStatus].(string); status {
		case billing.StatusActive, billing.StatusPastDue, "trialing":
			writeJSON(w, http.StatusConflict, map[string]string{"error": "already_subscribed", "message": "Change the plan in the billing portal."})
			return
		}
	}
	// Company is bought from Settings, and comes back there: /upgrade's
	// paid page is for Solo's tiers and the packs.
	c := billing.Checkout{TenantID: t.ID, Plan: body.Plan, Seats: body.Seats,
		SuccessURL: h.appBaseURL + settingsPlanDone, CancelURL: h.appBaseURL + settingsPath}
	c.CustomerID, _ = t.Metadata[billing.MetaStripeCustomerID].(string)
	now := h.now().UTC()
	if apple {
		// Solo → Team (the shared-tafs design, the owner's option a): Team starts now,
		// and the Solo days Apple was paid for are Team days, unbilled. The
		// person cancels Solo with Apple: KIFF can't, and says how.
		if until, ok := appstore.PaidSoloUntil(t); ok && until.After(now.Add(time.Hour)) {
			c.TrialEnd, c.AppleCredit = until, true
		}
	}
	// No free trial: a plan is billed from its first day.
	if body.Plan == "team" {
		c.Seats = max(c.Seats, h.peopleWhoRunThings(r.Context(), t.ID), tenant.TeamMinSeats)
	}
	rate, err := h.rateFor(r.Context(), t.ID, true)
	if err != nil {
		h.noRate(w, r, t.ID, err)
		return
	}
	c.Discount = rate
	url, err := h.stripe.CreateCheckout(r.Context(), c)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "billing: checkout failed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "could not open checkout"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": url})
}

// soloCheckout opens Solo's checkout at a tier: one plan at a time, Plus and
// Max only while the tiers are sold, and never on an account an app store
// bills or a plan Stripe already bills (that's changed in the billing portal).
func (h *BillingCheckoutHandler) soloCheckout(w http.ResponseWriter, r *http.Request, id auth.Identity, plan string, yearly, fromUpgrade bool) {
	// KIFF's words for a refusal, in the reader's language (words.PlanWords).
	say := words.PlanWordsFor(r.Header.Get("Accept-Language"))
	if _, tier := billing.TierPrice(plan); tier && (h.tiersOn == nil || !h.tiersOn(r.Context())) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "tiers_not_sold", "message": say.NotOnSale})
		return
	}
	if !h.onSale(r.Context(), plan) {
		// Its sold.<plan>.web switch is off, or the switches can't be read.
		writeJSON(w, http.StatusConflict, map[string]string{"error": "plan_not_sold",
			"message": words.OfferingWordsFor(r.Header.Get("Accept-Language")).Line(words.OfferNotSold)})
		return
	}
	if yearly {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "plans are monthly"})
		return
	}
	t, err := h.tenants.Get(r.Context(), id.Tenant)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "billing: solo checkout: read account failed", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "checkout unavailable"})
		return
	}
	l := tenant.PlanFor(t)
	switch {
	case l.Canonical == tenant.PlanInternal || l.Canonical == tenant.PlanCompany:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this account's plan is arranged with KIFF"})
		return
	case tenant.BillingSourceOf(t) == tenant.BillingGoogle:
		// One billing source per account: a Solo Google Play bills is
		// changed in the tafs app on Android.
		writeJSON(w, http.StatusConflict, map[string]string{"error": "billed_by_google", "message": say.StoreFirst("google")})
		return
	case tenant.BillingSourceOf(t) == tenant.BillingApple:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "billed_by_apple", "message": say.StoreFirst("apple")})
		return
	}
	switch status, _ := t.Metadata[billing.MetaBillingStatus].(string); status {
	case billing.StatusActive, billing.StatusPastDue, "trialing":
		// A plan Stripe bills already (Company, or a tier): never a second
		// subscription. The billing portal doesn't switch Solo tiers, so the
		// way to another is to cancel this one there and choose the new one
		// once it ends.
		writeJSON(w, http.StatusConflict, map[string]string{"error": "already_subscribed", "message": say.CancelFirst})
		return
	}
	price, pinned := h.soloPrices.IDFor(plan)
	if !pinned {
		// The price isn't one KIFF pinned at boot: a payment on it would be
		// refused (billing.Processor), so no checkout opens.
		writeJSON(w, http.StatusConflict, map[string]string{"error": "plan_not_sold"})
		return
	}
	c := billing.Checkout{TenantID: t.ID, Plan: plan, PriceID: price}
	c.SuccessURL, c.CancelURL = h.returnURLs(fromUpgrade, false)
	c.CustomerID, _ = t.Metadata[billing.MetaStripeCustomerID].(string)
	rate, err := h.rateFor(r.Context(), t.ID, true)
	if err != nil {
		h.noRate(w, r, t.ID, err)
		return
	}
	c.Discount = rate
	url, err := h.stripe.CreateCheckout(r.Context(), c)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "billing: solo checkout failed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "could not open checkout"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": url})
}

// peopleWhoRunThings counts the account's admins and editors; 0 when it
// can't tell.
func (h *BillingCheckoutHandler) peopleWhoRunThings(ctx context.Context, tenantID string) int {
	if h.members == nil {
		return 0
	}
	ms, err := h.members.List(ctx, tenantID)
	if err != nil {
		return 0
	}
	n := 0
	for _, m := range ms {
		if paysForSeat(m.Role) {
			n++
		}
	}
	return n
}

// packCheckout opens a pack's one-time payment. Only a pack with a Stripe
// price is sold here: the packs of credits the stores sell, to an account on
// Solo, whoever bills it (a pack is a one-time payment, not a plan). Packs of
// tasks are no longer sold, and the First month pack is Google Play's. With a
// request, the request must be open on the account.
func (h *BillingCheckoutHandler) packCheckout(w http.ResponseWriter, r *http.Request, id auth.Identity, packID, requestID string, fromUpgrade bool) {
	pack, ok := h.catalog.Pack(packID)
	if !ok {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "no such pack"})
		return
	}
	price, pinned := h.packPrices.IDFor(pack.ID)
	if pack.StripePrice == "" || !pinned || !h.onSale(r.Context(), pack.ID) {
		// No Stripe price, none KIFF pinned at boot at the table's amount, or
		// its sold.<pack>.web switch off (or unreadable): not sold here.
		writeJSON(w, http.StatusConflict, map[string]string{"error": "pack_not_sold"})
		return
	}
	t, err := h.tenants.Get(r.Context(), id.Tenant)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "billing: pack checkout: read account failed", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "checkout unavailable"})
		return
	}
	switch {
	case pack.Credits > 0 && tenant.PlanFor(t).Canonical != tenant.PlanSolo:
		// Credits are Solo's: the apps offer a pack only while Solo runs
		// (can_buy.packs), and so does kiff.dev.
		writeJSON(w, http.StatusConflict, map[string]string{"error": "packs_need_solo",
			"message": words.OfferingWordsFor(r.Header.Get("Accept-Language")).Line(words.OfferPacksNeedSolo)})
		return
	case pack.Credits <= 0 && tenant.PlanFor(t).IncludedTasks == 0:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "this account's tasks have no limit"})
		return
	}
	if requestID != "" {
		if h.requests == nil {
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "request not found"})
			return
		}
		req, err := h.requests.Get(r.Context(), t.ID, requestID, h.now())
		switch {
		case errors.Is(err, packs.ErrRequestNotFound):
			writeJSON(w, http.StatusNotFound, map[string]string{"error": "request not found"})
			return
		case err != nil:
			h.logger.ErrorContext(r.Context(), "billing: pack checkout: read request failed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "checkout unavailable"})
			return
		case req.Status != packs.RequestOpen:
			writeJSON(w, http.StatusConflict, map[string]any{"error": "request_answered", "request": req})
			return
		}
	}
	c := billing.PackCheckout{TenantID: t.ID, Pack: pack.ID, PriceID: price, RequestID: requestID, AnsweredBy: id.Subject}
	c.SuccessURL, c.CancelURL = h.returnURLs(fromUpgrade, true)
	c.CustomerID, _ = t.Metadata[billing.MetaStripeCustomerID].(string)
	rate, err := h.rateFor(r.Context(), t.ID, false)
	if err != nil {
		h.noRate(w, r, t.ID, err)
		return
	}
	c.Discount = rate
	url, err := h.stripe.CreatePackCheckout(r.Context(), c)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "billing: pack checkout failed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "could not open checkout"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"url": url})
}
