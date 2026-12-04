package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/offering"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

// TierChanger changes a Solo tier on a subscription Stripe bills;
// *billing.Stripe is one.
type TierChanger interface {
	Subscription(ctx context.Context, id string) (billing.Subscription, error)
	SubscriptionSchedule(ctx context.Context, id string) (billing.Schedule, error)
	ChangeTierNow(ctx context.Context, c billing.TierChange) (billing.TierChanged, error)
	ChangeTierAtPeriodEnd(ctx context.Context, c billing.TierChange, scheduleID string) (billing.TierChanged, error)
	KeepTier(ctx context.Context, sc billing.Schedule, key string) error
	PreviewTierNow(ctx context.Context, c billing.TierChange) (billing.TierPreview, error)
}

// BillingTierHandler changes a Solo plan's tier on kiff.dev in place:
//
//	GET  /v1/me/billing/tier?plan=solo_max  → what the change would do, for the confirm sheet
//	POST /v1/me/billing/tier {"plan": "solo" | "solo_plus" | "solo_max"}, with an Idempotency-Key header
//
// An upgrade is now: a new period starts today, its invoice is the new tier's
// month less the unused part of the old one, and Stripe changes nothing until
// that invoice is paid. A downgrade is at period end, on a subscription
// schedule; asking for the tier the plan has while one waits keeps it
// (releases the schedule). One change at a time: while one waits (an unpaid
// upgrade, or a schedule), any other is refused.
//
// The answer says what was asked of Stripe, never the tier the account has:
// that, and its credits, come only from Stripe's signed event once the change
// is in effect (billing.Processor), which reads the tier from the
// subscription's price as it does for a checkout.
//
// Only for whoever manages billing; only for an account Stripe bills at Solo
// (one an app store bills is changed in that store: billed_elsewhere, before
// Stripe is asked anything); only on a tier price KIFF pinned at boot, never
// one the request names. While the tier_changes_web switch is off, both
// routes answer 404 and ask Stripe nothing.
type BillingTierHandler struct {
	tenants    tenant.Store
	stripe     TierChanger
	soloPrices billing.TierPrices
	logger     *slog.Logger
	// on says tier_changes_web is on; nil: it's off.
	on func(ctx context.Context) bool
	// tiersOn says solo_tiers is on: Solo Plus and Solo Max are sold.
	tiersOn func(ctx context.Context) bool
	// offered says a plan is on sale on the web now (sold.<plan>.web).
	offered func(ctx context.Context, item string) bool
}

// NewBillingTierHandler returns nil when Stripe isn't configured, leaving the
// routes unmounted.
func NewBillingTierHandler(tenants tenant.Store, stripe TierChanger, soloPrices billing.TierPrices, logger *slog.Logger) *BillingTierHandler {
	if tenants == nil || stripe == nil {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &BillingTierHandler{tenants: tenants, stripe: stripe, soloPrices: soloPrices, logger: logger}
}

// WithSwitches reads tier_changes_web (on), solo_tiers (tiersOn) and what's on
// sale on the web (sold.<item>.web). A reader that can't read the switches
// says each is off, so the routes fail closed.
func (h *BillingTierHandler) WithSwitches(on, tiersOn func(ctx context.Context) bool, items []offering.Item, sold func(ctx context.Context, name string) bool) *BillingTierHandler {
	if h == nil {
		return h
	}
	h.on, h.tiersOn = on, tiersOn
	if sold != nil {
		h.offered = func(ctx context.Context, item string) bool {
			return offering.IsOffered(items, func(name string) bool { return sold(ctx, name) }, offering.Request{Channel: offering.Web}, item)
		}
	}
	return h
}

// Register mounts the routes.
func (h *BillingTierHandler) Register(mux *http.ServeMux) {
	if h == nil {
		return
	}
	mux.HandleFunc("GET /v1/me/billing/tier", h.preview)
	mux.HandleFunc("POST /v1/me/billing/tier", h.change)
}

// webPlanTier is the tier a web plan names; only Solo's three.
var webPlanTier = map[string]tenant.SoloTier{"solo": tenant.TierSolo, "solo_plus": tenant.TierPlus, "solo_max": tenant.TierMax}

// tierAsk is a change resolved against the account and its subscription.
type tierAsk struct {
	tenantID string
	plan     string
	to, from tenant.SoloTier
	change   billing.TierChange
	sub      billing.Subscription
	// schedule is the live schedule on the subscription, if any.
	schedule *billing.Schedule
}

// refuse writes a refusal: its code, and words where KIFF has them.
func refuse(w http.ResponseWriter, status int, code, message string) {
	body := map[string]string{"error": code}
	if message != "" {
		body["message"] = message
	}
	writeJSON(w, status, body)
}

// resolve checks who asks and for what, then reads the subscription from
// Stripe: false when it wrote a refusal. Every check that needs no Stripe
// call comes before the first one.
//
// A change (key true) needs a request's Idempotency-Key, checked right after
// the switch: one without it reads neither the account nor Stripe.
func (h *BillingTierHandler) resolve(w http.ResponseWriter, r *http.Request, plan string, key bool) (tierAsk, bool) {
	ctx := r.Context()
	id, err := auth.IdentityFrom(ctx)
	if err != nil || id.Tenant == "" {
		refuse(w, http.StatusUnauthorized, "sign in to an account", "")
		return tierAsk{}, false
	}
	if id.AgentID != "" || (id.MemberRole != "" && !membership.Can(id.MemberRole, membership.CapBilling)) || (id.MemberRole == "" && !id.ManagesAccount()) {
		refuse(w, http.StatusForbidden, "choosing the plan is the account's billing admin's", "")
		return tierAsk{}, false
	}
	if h.on == nil || !h.on(ctx) {
		http.NotFound(w, r)
		return tierAsk{}, false
	}
	if key && !idempotencyKeyOK(r.Header.Get("Idempotency-Key")) {
		refuse(w, http.StatusBadRequest, "idempotency_key_required", "")
		return tierAsk{}, false
	}
	to, known := webPlanTier[plan]
	if !known {
		refuse(w, http.StatusBadRequest, "unknown_plan", "")
		return tierAsk{}, false
	}
	say := words.PlanWordsFor(r.Header.Get("Accept-Language"))
	t, err := h.tenants.Get(ctx, id.Tenant)
	if err != nil {
		h.logger.ErrorContext(ctx, "billing: tier change: read account failed", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		refuse(w, http.StatusInternalServerError, "tier change unavailable", "")
		return tierAsk{}, false
	}
	switch src := tenant.BillingSourceOf(t); src {
	case tenant.BillingApple, tenant.BillingGoogle:
		// A plan a store bills is changed in that store, never here.
		refuse(w, http.StatusConflict, "billed_elsewhere", say.StoreFirst(string(src)))
		return tierAsk{}, false
	case tenant.BillingStripe:
	default:
		refuse(w, http.StatusConflict, "no_web_plan", "")
		return tierAsk{}, false
	}
	subID, _ := t.Metadata[billing.MetaStripeSubscriptionID].(string)
	status, _ := t.Metadata[billing.MetaBillingStatus].(string)
	switch {
	case tenant.PlanFor(t).Canonical != tenant.PlanSolo:
		refuse(w, http.StatusConflict, "not_solo", "")
		return tierAsk{}, false
	case status == billing.StatusPastDue:
		// The last invoice isn't paid: no change until it is.
		refuse(w, http.StatusConflict, "past_due", "")
		return tierAsk{}, false
	case status != billing.StatusActive || subID == "":
		refuse(w, http.StatusConflict, "no_web_plan", "")
		return tierAsk{}, false
	}
	price, pinned := h.soloPrices.IDFor(plan)
	if !pinned {
		refuse(w, http.StatusConflict, "plan_not_sold", "")
		return tierAsk{}, false
	}
	sub, err := h.stripe.Subscription(ctx, subID)
	if err != nil {
		h.logger.ErrorContext(ctx, "billing: tier change: read subscription failed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
		refuse(w, http.StatusBadGateway, "could not read the plan", "")
		return tierAsk{}, false
	}
	solo, _, item := sub.Plan()
	from, pinnedNow := h.soloPrices[item.Price.ID]
	if strings.ToLower(sub.Status) != billing.StatusActive || solo != string(tenant.PlanSolo) || !pinnedNow {
		// Stripe doesn't bill Solo on a price KIFF pinned: nothing is
		// changed here, and the processor sorts it out.
		h.logger.WarnContext(ctx, "billing: tier change: the subscription isn't an active solo on a pinned price",
			slog.String("tenant", t.ID), slog.String("subscription", sub.ID), slog.String("status", sub.Status))
		refuse(w, http.StatusConflict, "no_web_plan", "")
		return tierAsk{}, false
	}
	ask := tierAsk{tenantID: t.ID, plan: plan, to: to, from: from, sub: sub,
		change: billing.TierChange{SubscriptionID: sub.ID, Customer: sub.Customer, Item: item, PriceID: price}}
	if sub.Schedule != "" {
		sc, err := h.stripe.SubscriptionSchedule(ctx, sub.Schedule)
		if err != nil {
			h.logger.ErrorContext(ctx, "billing: tier change: read schedule failed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
			refuse(w, http.StatusBadGateway, "could not read the plan", "")
			return tierAsk{}, false
		}
		if sc.Live() {
			ask.schedule = &sc
		}
	}
	if to != from && to != tenant.TierSolo && (h.tiersOn == nil || !h.tiersOn(ctx)) {
		refuse(w, http.StatusConflict, "tiers_not_sold", say.NotOnSale)
		return tierAsk{}, false
	}
	if to != from && (h.offered == nil || !h.offered(ctx, plan)) {
		refuse(w, http.StatusConflict, "plan_not_sold", words.OfferingWordsFor(r.Header.Get("Accept-Language")).Line(words.OfferNotSold))
		return tierAsk{}, false
	}
	return ask, true
}

// tierPreviewBody is what a change would do: when, what's invoiced now (an
// upgrade), and the credits the new tier includes each period.
type tierPreviewBody struct {
	Change string `json:"change"`
	Plan   string `json:"plan"`
	// From is when a change at period end takes effect.
	From *time.Time `json:"from,omitempty"`
	// Charge is an upgrade's invoice now: the new tier's month less the
	// unused part of the old one, VAT included, in the currency's minor unit,
	// and as the reader's language writes it (Accept-Language), as the
	// offering writes its prices.
	Charge *tierCharge `json:"charge,omitempty"`
	// Credits are the new tier's included credits, each period.
	Credits int64 `json:"credits"`
}

// tierCharge is an amount invoiced now.
type tierCharge struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Text     string `json:"text"`
}

func (h *BillingTierHandler) preview(w http.ResponseWriter, r *http.Request) {
	ask, ok := h.resolve(w, r, r.URL.Query().Get("plan"), false)
	if !ok {
		return
	}
	body := tierPreviewBody{Plan: ask.plan, Credits: meter.SoloIncluded(ask.to)}
	switch {
	case ask.sub.PendingUpdate != nil || (ask.schedule != nil && !(ask.schedule.KIFFs() && ask.to == ask.from)):
		refuse(w, http.StatusConflict, "change_pending", "")
		return
	case ask.to == ask.from && ask.schedule != nil:
		body.Change = "keep"
	case ask.to == ask.from:
		body.Change = "none"
	case tierRank(ask.to) > tierRank(ask.from):
		p, err := h.stripe.PreviewTierNow(r.Context(), ask.change)
		if err != nil {
			h.logger.ErrorContext(r.Context(), "billing: tier change preview failed", slog.String("tenant", ask.tenantID), slog.String("err", err.Error()))
			refuse(w, http.StatusBadGateway, "could not price the change", "")
			return
		}
		body.Change = "now"
		cur := strings.ToLower(p.Currency)
		exp, _ := currency.Exponent(cur)
		say := words.OfferingWordsFor(r.Header.Get("Accept-Language"))
		body.Charge = &tierCharge{Amount: p.AmountDue, Currency: cur, Text: cardwords.Money(p.AmountDue, cur, exp, words.Of(words.Lang(say.Tag)))}
	default:
		body.Change = "period_end"
		if _, end, ok := ask.sub.Period(); ok {
			body.From = &end
		}
	}
	writeJSON(w, http.StatusOK, body)
}

// idempotencyKeyOK says a request's Idempotency-Key is one: 8 to 200
// printable characters, no spaces.
func idempotencyKeyOK(k string) bool {
	if len(k) < 8 || len(k) > 200 {
		return false
	}
	for _, c := range k {
		if c <= ' ' || c > '~' {
			return false
		}
	}
	return true
}

func (h *BillingTierHandler) change(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Plan string `json:"plan"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&body); err != nil {
		refuse(w, http.StatusBadRequest, "invalid body", "")
		return
	}
	ask, ok := h.resolve(w, r, body.Plan, true)
	if !ok {
		return
	}
	ctx := r.Context()
	ask.change.Key = billing.TierChangeKey(ask.tenantID, r.Header.Get("Idempotency-Key"))
	log := h.logger.With(slog.String("tenant", ask.tenantID), slog.String("subscription", ask.sub.ID), slog.String("from", string(ask.from)), slog.String("to", string(ask.to)))
	if ask.sub.PendingUpdate != nil {
		// An upgrade waits for its invoice: nothing else until it's paid or
		// Stripe drops it.
		refuse(w, http.StatusConflict, "change_pending", "")
		return
	}
	var bare string
	if sc := ask.schedule; sc != nil {
		switch {
		case sc.KIFFs() && sc.Metadata[billing.MetaTierChange] == ask.change.Key:
			// This same request, made before: the change it made.
			out := map[string]any{"change": "period_end"}
			if len(sc.Phases) > 0 && sc.Phases[0].EndDate > 0 {
				out["from"] = time.Unix(sc.Phases[0].EndDate, 0).UTC()
			}
			writeJSON(w, http.StatusOK, out)
			return
		case sc.KIFFs() && ask.to == ask.from:
			// Keep the tier the plan has: the change at period end is
			// dropped.
			if err := h.stripe.KeepTier(ctx, *sc, ask.change.Key); err != nil {
				log.ErrorContext(ctx, "billing: keep tier failed", slog.String("err", err.Error()))
				refuse(w, http.StatusBadGateway, "could not change the plan", "")
				return
			}
			log.InfoContext(ctx, "billing: tier change at period end dropped; tier kept")
			writeJSON(w, http.StatusOK, map[string]string{"change": "kept"})
			return
		case sc.Bare() && tierRank(ask.to) < tierRank(ask.from):
			// An earlier try of a downgrade made the schedule and stopped:
			// finish it on that schedule.
			bare = sc.ID
		default:
			refuse(w, http.StatusConflict, "change_pending", "")
			return
		}
	}
	switch {
	case ask.to == ask.from:
		writeJSON(w, http.StatusOK, map[string]string{"change": "none"})
	case tierRank(ask.to) > tierRank(ask.from):
		res, err := h.stripe.ChangeTierNow(ctx, ask.change)
		if err != nil {
			var se *billing.StripeError
			if errors.As(err, &se) && se.Status == http.StatusPaymentRequired {
				// The card was declined: Stripe changed nothing.
				log.InfoContext(ctx, "billing: tier upgrade declined; plan unchanged")
				refuse(w, http.StatusPaymentRequired, "payment_declined", "")
				return
			}
			log.ErrorContext(ctx, "billing: tier upgrade failed", slog.String("err", err.Error()))
			refuse(w, http.StatusBadGateway, "could not change the plan", "")
			return
		}
		log.InfoContext(ctx, "billing: tier upgrade asked", slog.Bool("pending", res.Pending))
		out := map[string]any{"change": "now", "pending": res.Pending}
		if res.InvoiceURL != "" {
			out["invoice_url"] = res.InvoiceURL
		}
		writeJSON(w, http.StatusOK, out)
	default:
		res, err := h.stripe.ChangeTierAtPeriodEnd(ctx, ask.change, bare)
		if err != nil {
			log.ErrorContext(ctx, "billing: tier downgrade failed", slog.String("err", err.Error()))
			refuse(w, http.StatusBadGateway, "could not change the plan", "")
			return
		}
		log.InfoContext(ctx, "billing: tier downgrade scheduled", slog.Time("at", res.From))
		writeJSON(w, http.StatusOK, map[string]any{"change": "period_end", "from": res.From})
	}
}
