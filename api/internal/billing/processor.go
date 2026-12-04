package billing

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Tenant metadata keys the processor writes. plan reuses the
// canonical key the limiter and dashboard already read; the rest are
// billing bookkeeping, never exposed on a public surface.
const (
	MetaStripeCustomerID     = "stripe_customer_id"
	MetaStripeSubscriptionID = "stripe_subscription_id"
	MetaBillingStatus        = "billing_status"
)

// Billing statuses written to MetaBillingStatus. These are
// informational/operational: the proposal limiter reads only the
// plan, never billing_status, so a past_due tenant keeps its paid
// allowance and overage behavior — a payment problem is a billing
// conversation, never a runtime limit_exceeded outage.
const (
	StatusActive   = "active"
	StatusPastDue  = "past_due"
	StatusCanceled = "canceled"
)

// metadataKeyPlan is the canonical plan key (tenant.MetadataKeyPlan).
const metadataKeyPlan = tenant.MetadataKeyPlan

// Result describes what Process did, for the handler's response and
// operational logging. Exactly one of Duplicate/Unmapped/Handled is
// the meaningful signal; Ignored marks an event type we accept but
// do not act on.
type Result struct {
	EventID   string
	EventType string
	TenantID  string
	Action    string // human-readable: "activated", "canceled", "grace", "renewed"
	Duplicate bool   // already processed — no-op
	Unmapped  bool   // could not resolve to a tenant — recorded for reconciliation
	Ignored   bool   // event type not acted on
}

// Processor applies verified Stripe events to tenant plan state.
type Processor struct {
	store   Store
	tenants tenant.Store
	logger  *slog.Logger
	// subs reads a subscription as Stripe has it now.
	// Nil: subscription events change only the billing status.
	subs SubscriptionReader
	// packs records the packs paid for, from the pack table catalog. Nil:
	// a pack's payment is recorded for reconciliation only.
	packs   packs.Ledger
	catalog packs.Catalog
	// credits records the packs of credits paid for on the web. Nil: such a
	// payment is recorded for reconciliation only.
	credits packs.CreditLedger
	// packPrices are the packs' prices pinned at boot, and lines reads the
	// prices a checkout sold: a pack of credits is granted only when its
	// session sold exactly its pinned price. Either nil: none is granted.
	packPrices PackPrices
	lines      CheckoutLineReader
	// discounts are the accounts' rates: a pack sold at one is granted only
	// when its session carried that rate's coupon at that rate. Nil: a
	// discounted session grants nothing.
	discounts DiscountStore
	// requests and alerts tell a member their request was approved when
	// a pack bought for it is recorded. Nil: nobody is told.
	requests packs.Requests
	alerts   alert.Notifier
	now      func() time.Time
	// tiersOn says the solo_tiers switch is on: Solo Plus and Solo Max are
	// sold on the web. Nil: off (WithTiers).
	tiersOn func(ctx context.Context) bool
	// livemode is the deployment's Stripe mode, from its key: an event of
	// the other mode is ignored (WithLivemode). Nil: not checked.
	livemode *bool
	// charges reads a charge, for a dispute's (which names only its charge).
	charges ChargeReader
	// tierPrices are Solo Plus's and Solo Max's price IDs, pinned at boot:
	// a tier is granted only for these (WithTierPrices). Empty: none is.
	tierPrices TierPrices
	// modeUnknown: a Stripe key is set whose mode can't be told, so no tier
	// is granted or taken back (fail closed).
	modeUnknown bool
	// cancels ends a subscription and refunds an invoice: a second
	// subscription on one account, and a tier taken back. Nil: logged only.
	cancels SubscriptionCanceler
}

// SubscriptionCanceler ends a subscription and refunds an invoice with
// Stripe; *Stripe is one.
type SubscriptionCanceler interface {
	CancelSubscription(ctx context.Context, id string) error
	RefundInvoice(ctx context.Context, id string) error
}

// WithTierPrices grants Solo Plus and Solo Max only for these price IDs,
// resolved from KIFF's lookup keys at boot (Stripe.ResolveTierPrices).
func (p *Processor) WithTierPrices(prices TierPrices) *Processor {
	p.tierPrices = prices
	return p
}

// WithModeUnknown is for a Stripe key whose mode can't be told: no tier is
// granted or taken back until it can.
func (p *Processor) WithModeUnknown() *Processor {
	p.modeUnknown = true
	return p
}

// WithCancels cancels a second subscription on one account (refunding its
// first invoice), and the subscription of a tier taken back.
func (p *Processor) WithCancels(c SubscriptionCanceler) *Processor {
	p.cancels = c
	return p
}

// ChargeReader reads a charge as Stripe has it; *Stripe is one.
type ChargeReader interface {
	Charge(ctx context.Context, id string) (Charge, error)
}

// WithTiers grants Solo's heavier tiers bought on the web while on says the
// solo_tiers switch is on. Without it, or while it's off, a tier is granted
// only to an account already billed at that tier (a renewal), as the stores'.
func (p *Processor) WithTiers(on func(ctx context.Context) bool) *Processor {
	p.tiersOn = on
	return p
}

// WithLivemode makes the processor act only on events of the deployment's
// mode: a test-mode event never grants on production, nor a live one on a
// test deployment.
func (p *Processor) WithLivemode(live bool) *Processor {
	p.livemode = &live
	return p
}

// WithCharges reads a dispute's charge, so a lost dispute on a Solo tier's
// invoice takes the plan back.
func (p *Processor) WithCharges(r ChargeReader) *Processor {
	p.charges = r
	return p
}

// WithRequestAlerts tells the account's alert targets when a pack bought
// for a member's request approves it.
func (p *Processor) WithRequestAlerts(requests packs.Requests, n alert.Notifier) *Processor {
	p.requests, p.alerts = requests, n
	return p
}

// TaskOverageDropper removes the retired task overage price from a
// subscription; *Stripe is one.
type TaskOverageDropper interface {
	DropTaskOverage(ctx context.Context, sub Subscription) (bool, error)
}

// WithPacks makes a completed pack payment record its pack in ledger, with
// its tasks from catalog, and a refund take it back.
func (p *Processor) WithPacks(ledger packs.Ledger, catalog packs.Catalog) *Processor {
	p.packs, p.catalog = ledger, catalog
	return p
}

// WithCredits makes a completed payment for a pack of credits record it in
// ledger, with its credits from the catalog, and a refund or a lost dispute
// take back what it has left, as the app stores' do.
func (p *Processor) WithCredits(ledger packs.CreditLedger) *Processor {
	p.credits = ledger
	return p
}

// CheckoutLineReader reads the price IDs a checkout session sold; *Stripe is
// one.
type CheckoutLineReader interface {
	CheckoutLines(ctx context.Context, sessionID string) ([]string, error)
}

// WithPackPrices grants a pack of credits bought on the web only when its
// checkout sold exactly the pack's price pinned at boot (prices), at the
// table's amount and currency, as lines reads it.
func (p *Processor) WithPackPrices(prices PackPrices, lines CheckoutLineReader) *Processor {
	p.packPrices, p.lines = prices, lines
	return p
}

// WithDiscounts grants a pack of credits sold at an account's rate, when its
// session matches the rate (paidAsPinned).
func (p *Processor) WithDiscounts(d DiscountStore) *Processor {
	p.discounts = d
	return p
}

// SubscriptionReader reads a Stripe subscription; *Stripe is one.
type SubscriptionReader interface {
	Subscription(ctx context.Context, id string) (Subscription, error)
}

// WithSubscriptions makes subscription events set the account's plan from
// the subscription as Stripe has it now, so their order doesn't matter.
func (p *Processor) WithSubscriptions(r SubscriptionReader) *Processor {
	if r != nil {
		p.subs = r
	}
	return p
}

// WithClock sets the clock, for tests.
func (p *Processor) WithClock(now func() time.Time) *Processor {
	p.now = now
	return p
}

// NewProcessor wires the billing store and the tenant store. Both
// required.
func NewProcessor(store Store, tenants tenant.Store, logger *slog.Logger) *Processor {
	if logger == nil {
		logger = slog.Default()
	}
	return &Processor{store: store, tenants: tenants, logger: logger, now: time.Now}
}

// Process handles one verified event idempotently. A duplicate
// delivery (same event id) is a no-op. An event that cannot be mapped
// to a tenant is recorded as unmapped (for operator reconciliation),
// not an error — returning an error would make Stripe retry a
// genuinely unmappable event forever. A real failure (store write
// error) returns an error so Stripe retries.
//
// Ordering matters for money state. We check Seen BEFORE applying and
// MarkProcessed only AFTER a successful apply:
//
//   - mark-after-apply: if the apply fails (DB blip, mid-request
//     restart, context cancel) the event stays unmarked, the handler
//     returns 500, and the Stripe retry re-applies it. Marking first
//     would silently dedupe the retry and lose the write — a
//     customer charged with no plan change, or a lost cancellation.
//   - seen-first: an already-applied event (including a later one
//     that superseded it) is skipped, so a redelivery cannot clobber
//     newer state with stale state.
//
// The seen-then-mark pair is not a single atomic transaction, but the
// applies are absolute and idempotent, so two concurrent
// first-deliveries that both pass Seen re-apply the same state
// harmlessly before both mark.
func (p *Processor) Process(ctx context.Context, e Event) (Result, error) {
	res := Result{EventID: e.ID, EventType: e.Type}

	seen, err := p.store.Seen(ctx, e.ID)
	if err != nil {
		return res, fmt.Errorf("billing: idempotency check: %w", err)
	}
	if seen {
		res.Duplicate = true
		return res, nil
	}

	res, err = p.apply(ctx, e, res)
	if err != nil {
		// Apply failed: do NOT mark. The Stripe retry will re-run it.
		return res, err
	}

	// Apply succeeded (including intentional no-ops like unmapped /
	// ignored): record the event so a later redelivery is skipped.
	if _, mErr := p.store.MarkProcessed(ctx, e.ID); mErr != nil {
		return res, fmt.Errorf("billing: mark processed: %w", mErr)
	}
	return res, nil
}

// apply routes a (not-yet-processed) event to its handler. Pure of
// idempotency bookkeeping — Process owns the seen/mark ordering.
func (p *Processor) apply(ctx context.Context, e Event, res Result) (Result, error) {
	if p.livemode != nil && e.Livemode != *p.livemode {
		// The other mode's event (a test-mode event on production, say): it
		// changes nothing here, and is recorded so it isn't retried.
		p.logger.WarnContext(ctx, "billing: an event of the other stripe mode; ignored",
			slog.String("event", e.ID), slog.String("type", e.Type), slog.Bool("livemode", e.Livemode))
		res.Ignored = true
		return res, nil
	}
	switch e.Type {
	case "checkout.session.completed", "checkout.session.async_payment_succeeded":
		if e.Data.Object.Mode == "payment" && e.Data.Object.Metadata[MetaPack] != "" {
			return p.packPaid(ctx, e, res)
		}
		if e.Type != "checkout.session.completed" {
			res.Ignored = true
			return res, nil
		}
		if t := e.Data.Object.Metadata[MetaTenant]; t != "" && p.subs != nil {
			return p.checkedOut(ctx, e, res, t)
		}
		return p.activate(ctx, e, res)
	case "customer.subscription.created", "customer.subscription.updated", "customer.subscription.deleted",
		"customer.subscription.paused", "customer.subscription.resumed":
		if p.subs != nil {
			return p.syncSubscription(ctx, e, res, e.Data.Object.ID)
		}
	}
	switch e.Type {
	case "customer.subscription.deleted":
		return p.setStatusByCustomer(ctx, e, res, StatusCanceled, "canceled", tenant.PlanTrial)
	case "customer.subscription.updated":
		// Status drives grace vs recovery; plan is left untouched.
		switch strings.ToLower(e.Data.Object.Status) {
		case StatusPastDue, "unpaid", "incomplete":
			return p.setStatusByCustomer(ctx, e, res, StatusPastDue, "grace", "")
		case StatusActive:
			return p.setStatusByCustomer(ctx, e, res, StatusActive, "renewed", "")
		default:
			res.Ignored = true
			return res, nil
		}
	case "invoice.payment_failed":
		return p.setStatusByCustomer(ctx, e, res, StatusPastDue, "grace", "")
	case "invoice.paid", "invoice.payment_succeeded":
		return p.setStatusByCustomer(ctx, e, res, StatusActive, "renewed", "")
	case "charge.refunded":
		if e.Data.Object.Invoice != "" {
			return p.planRefunded(ctx, e, res)
		}
		return p.packRefunded(ctx, e, res)
	case "charge.dispute.created":
		// The pack stays until the dispute closes; said so, for support.
		if e.Data.Object.PaymentIntent != "" {
			p.logger.WarnContext(ctx, "billing: a payment is disputed; any pack it bought stays until the dispute closes",
				slog.String("event", e.ID), slog.String("payment", e.Data.Object.PaymentIntent))
		}
		res.Ignored = true
		return res, nil
	case "charge.dispute.closed":
		if strings.EqualFold(e.Data.Object.Status, "lost") && e.Data.Object.Charge != "" && p.charges != nil {
			if ch, err := p.charges.Charge(ctx, e.Data.Object.Charge); err != nil {
				return res, fmt.Errorf("billing: read disputed charge: %w", err)
			} else if ch.Invoice != "" {
				return p.tierTakenBack(ctx, e, res, ch.Customer, "solo tier dispute lost")
			}
		}
		return p.packDisputeClosed(ctx, e, res)
	default:
		res.Ignored = true
		return res, nil
	}
}

// activate handles checkout.session.completed: the only event that
// carries the tenant_slug correlation. The plan comes from the
// session metadata copied off our own Payment Link (server-
// controlled — never the buyer's word); the tenant is resolved
// against our own store by the buyer-entered slug.
func (p *Processor) activate(ctx context.Context, e Event, res Result) (Result, error) {
	obj := e.Data.Object

	rawPlan := strings.TrimSpace(obj.Metadata["kiff_plan"])
	if rawPlan == "" {
		// No catalog plan on the session — cannot safely activate.
		p.logger.WarnContext(ctx, "billing: checkout completed without kiff_plan metadata; recorded for reconciliation",
			slog.String("event", e.ID), slog.String("customer", obj.Customer))
		res.Unmapped = true
		return res, nil
	}
	canonical := tenant.CanonicalPlan(tenant.Plan(rawPlan))

	slug := obj.CustomField("tenant_slug")
	if slug == "" {
		p.logger.WarnContext(ctx, "billing: checkout completed without tenant_slug; recorded for reconciliation",
			slog.String("event", e.ID), slog.String("customer", obj.Customer))
		res.Unmapped = true
		return res, nil
	}
	t, err := p.tenants.GetBySlug(ctx, slug)
	if err != nil {
		if err == tenant.ErrNotFound {
			p.logger.WarnContext(ctx, "billing: checkout tenant_slug matched no tenant; recorded for reconciliation",
				slog.String("event", e.ID), slog.String("slug", slug), slog.String("customer", obj.Customer))
			res.Unmapped = true
			return res, nil
		}
		return res, fmt.Errorf("billing: resolve tenant by slug: %w", err)
	}

	// Persist the correlation first so later lifecycle events (which
	// carry only the customer id) resolve to this tenant.
	if obj.Customer != "" {
		if err := p.store.LinkCustomer(ctx, obj.Customer, t.ID); err != nil {
			return res, fmt.Errorf("billing: link customer: %w", err)
		}
	}
	if err := p.setMeta(ctx, t.ID, metadataKeyPlan, string(canonical)); err != nil {
		return res, err
	}
	if obj.Customer != "" {
		if err := p.setMeta(ctx, t.ID, MetaStripeCustomerID, obj.Customer); err != nil {
			return res, err
		}
	}
	if obj.Subscription != "" {
		if err := p.setMeta(ctx, t.ID, MetaStripeSubscriptionID, obj.Subscription); err != nil {
			return res, err
		}
	}
	if err := p.setMeta(ctx, t.ID, MetaBillingStatus, StatusActive); err != nil {
		return res, err
	}

	res.TenantID = t.ID
	res.Action = "activated"
	p.logger.InfoContext(ctx, "billing: tenant activated",
		slog.String("event", e.ID), slog.String("tenant", t.ID),
		slog.String("plan", string(canonical)), slog.String("customer", obj.Customer))
	return res, nil
}

// setStatusByCustomer resolves the tenant from the persisted
// customer link and writes billing_status. When downgradePlan is
// non-empty (cancellation) it also flips the plan; otherwise the
// plan is left untouched (grace/renewal change only the status, never
// the runtime limit).
func (p *Processor) setStatusByCustomer(ctx context.Context, e Event, res Result, status, action string, downgradePlan tenant.Plan) (Result, error) {
	customer := e.Data.Object.Customer
	if customer == "" {
		res.Unmapped = true
		return res, nil
	}
	tenantID, err := p.store.TenantForCustomer(ctx, customer)
	if err != nil {
		return res, fmt.Errorf("billing: resolve tenant for customer: %w", err)
	}
	if tenantID == "" {
		p.logger.WarnContext(ctx, "billing: lifecycle event for unmapped customer; recorded for reconciliation",
			slog.String("event", e.ID), slog.String("type", e.Type), slog.String("customer", customer))
		res.Unmapped = true
		return res, nil
	}

	if downgradePlan != "" {
		if err := p.setMeta(ctx, tenantID, metadataKeyPlan, string(downgradePlan)); err != nil {
			return res, err
		}
	}
	if err := p.setMeta(ctx, tenantID, MetaBillingStatus, status); err != nil {
		return res, err
	}

	res.TenantID = tenantID
	res.Action = action
	p.logger.InfoContext(ctx, "billing: status updated",
		slog.String("event", e.ID), slog.String("type", e.Type),
		slog.String("tenant", tenantID), slog.String("billing_status", status),
		slog.String("action", action))
	return res, nil
}

func (p *Processor) setMeta(ctx context.Context, tenantID, key, value string) error {
	if err := p.tenants.SetMetadata(ctx, tenantID, key, value); err != nil {
		return fmt.Errorf("billing: set %s: %w", key, err)
	}
	return nil
}

// checkedOut is a checkout KIFF opened: it names its
// account, so the customer is linked to it, and the subscription it made
// sets the plan.
func (p *Processor) checkedOut(ctx context.Context, e Event, res Result, tenantID string) (Result, error) {
	obj := e.Data.Object
	if _, err := p.tenants.Get(ctx, tenantID); err != nil {
		if err == tenant.ErrNotFound {
			p.logger.WarnContext(ctx, "billing: checkout names no account; recorded for reconciliation",
				slog.String("event", e.ID), slog.String("tenant", tenantID))
			res.Unmapped = true
			return res, nil
		}
		return res, fmt.Errorf("billing: read account: %w", err)
	}
	if err := p.link(ctx, tenantID, obj.Customer); err != nil {
		return res, err
	}
	if obj.Subscription == "" {
		res.TenantID, res.Action = tenantID, "linked"
		return res, nil
	}
	return p.syncSubscription(ctx, e, res, obj.Subscription)
}

// link records that customer is tenantID's, for the events that carry
// only the customer.
func (p *Processor) link(ctx context.Context, tenantID, customer string) error {
	if customer == "" {
		return nil
	}
	if err := p.store.LinkCustomer(ctx, customer, tenantID); err != nil {
		return fmt.Errorf("billing: link customer: %w", err)
	}
	return p.setMeta(ctx, tenantID, MetaStripeCustomerID, customer)
}

// syncSubscription sets the account's plan from subscription id as Stripe
// has it now:
//
//   - trialing: the trial, ending when Stripe's trial ends;
//   - active, past due: Solo or Team, with Team's seats and the period;
//   - canceled, unpaid, ended: the trial, ended, so KIFF refuses the
//     account's calls until a plan is chosen;
//   - incomplete: nothing yet (the checkout isn't finished).
func (p *Processor) syncSubscription(ctx context.Context, e Event, res Result, id string) (Result, error) {
	if id == "" {
		res.Ignored = true
		return res, nil
	}
	sub, err := p.subs.Subscription(ctx, id)
	if err != nil {
		return res, fmt.Errorf("billing: read subscription: %w", err)
	}
	tenantID := sub.Metadata[MetaTenant]
	if tenantID == "" && sub.Customer != "" {
		if tenantID, err = p.store.TenantForCustomer(ctx, sub.Customer); err != nil {
			return res, fmt.Errorf("billing: resolve tenant for customer: %w", err)
		}
	}
	if tenantID == "" {
		p.logger.WarnContext(ctx, "billing: subscription for no account; recorded for reconciliation",
			slog.String("event", e.ID), slog.String("subscription", id))
		res.Unmapped = true
		return res, nil
	}
	if err := p.link(ctx, tenantID, sub.Customer); err != nil {
		return res, err
	}
	// One Solo tier at a time: while the subscription recorded for the
	// account bills it, another one that is or meets a Solo tier (two tier
	// checkouts opened before either was paid, say) isn't applied. A second
	// one that starts is cancelled and its first invoice refunded; one that
	// ends changes nothing.
	_, _, isTier := sub.TierItem()
	if prior, err := p.tenants.Get(ctx, tenantID); err != nil {
		return res, fmt.Errorf("billing: read account: %w", err)
	} else if recorded, _ := prior.Metadata[MetaStripeSubscriptionID].(string); recorded != "" && recorded != sub.ID && billsNow(prior) &&
		(isTier || (tenant.PlanFor(prior).Canonical == tenant.PlanSolo && tenant.SoloTierOf(prior) != tenant.TierSolo)) {
		res.TenantID = tenantID
		switch strings.ToLower(sub.Status) {
		case "trialing", StatusActive, StatusPastDue, "incomplete":
			p.logger.WarnContext(ctx, "billing: a second stripe subscription on an account another one bills; cancelled and refunded",
				slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("subscription", sub.ID), slog.String("recorded", recorded))
			if p.cancels != nil {
				if err := errors.Join(p.cancels.CancelSubscription(ctx, sub.ID), p.cancels.RefundInvoice(ctx, sub.LatestInvoice)); err != nil {
					return res, fmt.Errorf("billing: cancel a second subscription: %w", err)
				}
			}
			res.Unmapped = true
		default:
			res.Ignored = true
		}
		return res, nil
	}
	if err := p.setMeta(ctx, tenantID, MetaStripeSubscriptionID, sub.ID); err != nil {
		return res, err
	}
	plan, seats, _ := sub.Plan()
	status := strings.ToLower(sub.Status)
	t, err := p.tenants.Get(ctx, tenantID)
	if err != nil {
		return res, fmt.Errorf("billing: read account: %w", err)
	}
	starts := status == "trialing" || status == StatusActive || status == StatusPastDue
	// Team's first days on an account that moved from App Store Solo: the
	// Solo days it already paid for, credited as Team days.
	// Stripe calls them a trial; the account runs as Team.
	credited := status == "trialing" && sub.Metadata[MetaAppleCredit] == "1" && plan == string(tenant.PlanTeam)
	if tenant.BillingSourceOf(t) == tenant.BillingApple && credited {
		p.logger.InfoContext(ctx, "billing: team starts on the solo days apple was paid for",
			slog.String("event", e.ID), slog.String("tenant", tenantID))
	} else if src := tenant.BillingSourceOf(t); src == tenant.BillingApple || src == tenant.BillingGoogle {
		if !starts {
			// Apple or Google Play bills this account's plan now: a Stripe
			// subscription that ended (switching from kiff.dev to the app)
			// ends nothing.
			p.logger.InfoContext(ctx, "billing: stripe subscription ended on an account an app store bills; plan kept",
				slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("status", sub.Status))
			res.TenantID, res.Ignored = tenantID, true
			return res, nil
		}
		// One source per account: a plan bought on kiff.dev while Apple
		// bills one is a person paying twice. Stripe's is applied, and
		// the overlap logged for support to cancel one.
		p.logger.WarnContext(ctx, "billing: stripe subscription on an account an app store bills; the account is paying twice",
			slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("source", string(src)), slog.String("status", sub.Status))
	}
	if d, ok := p.subs.(TaskOverageDropper); ok && starts {
		// The retired task overage price goes on the subscription's next
		// update. Best effort: the next event tries again.
		if dropped, derr := d.DropTaskOverage(ctx, sub); derr != nil {
			p.logger.WarnContext(ctx, "billing: drop task overage failed", slog.String("subscription", sub.ID), slog.String("err", derr.Error()))
		} else if dropped {
			p.logger.InfoContext(ctx, "billing: task overage dropped", slog.String("tenant", tenantID), slog.String("subscription", sub.ID))
		}
	}
	set := func(key string, value any) error {
		if err := p.tenants.SetMetadata(ctx, tenantID, key, value); err != nil {
			return fmt.Errorf("billing: set %s: %w", key, err)
		}
		return nil
	}
	res.TenantID = tenantID
	switch {
	case credited:
		err = errors.Join(set(metadataKeyPlan, plan), set(MetaBillingStatus, "trialing"),
			set(tenant.MetadataKeyBillingSource, string(tenant.BillingStripe)),
			set(tenant.MetadataKeySeats, max(seats, tenant.TeamMinSeats)))
		if sub.TrialEnd > 0 {
			err = errors.Join(err, set(tenant.MetadataKeyPeriodStart, p.now().UTC().Format(time.RFC3339)),
				set(tenant.MetadataKeyPeriodEnd, time.Unix(sub.TrialEnd, 0).UTC().Format(time.RFC3339)))
		}
		res.Action = "team_credited"
	case status == "trialing":
		err = errors.Join(set(metadataKeyPlan, string(tenant.PlanTrial)),
			set(tenant.MetadataKeyTrialEndsAt, time.Unix(sub.TrialEnd, 0).UTC().Format(time.RFC3339)),
			set(MetaBillingStatus, "trialing"), set(tenant.MetadataKeyBillingSource, string(tenant.BillingStripe)))
		// The trial's start is kept once stamped: a checkout in the middle
		// of a trial goes on with it, and its counts.
		if t, gerr := p.tenants.Get(ctx, tenantID); gerr != nil {
			err = errors.Join(err, fmt.Errorf("billing: read account: %w", gerr))
		} else if _, ok := t.Metadata[tenant.MetadataKeyTrialStartedAt]; !ok && sub.TrialStart > 0 {
			err = errors.Join(err, set(tenant.MetadataKeyTrialStartedAt, time.Unix(sub.TrialStart, 0).UTC().Format(time.RFC3339)))
		}
		res.Action = "trialing"
	case status == StatusActive || status == StatusPastDue:
		if plan == "" {
			p.logger.WarnContext(ctx, "billing: subscription without a v1 plan; recorded for reconciliation",
				slog.String("event", e.ID), slog.String("subscription", id))
			res.Unmapped = true
			return res, nil
		}
		if plan == string(tenant.PlanSolo) {
			// A Solo tier bought on the web: its tier is the subscription's
			// price alone. Plus or Max is granted while the tiers are sold, or
			// to an account already billed at it (its renewal), as the stores'.
			tier := tenant.TierSolo
			if _, _, ok := sub.TierItem(); !ok {
				// Solo itself, pinned as the tiers are: a new Solo on the web is
				// granted only for the price KIFF resolved for its lookup key. An
				// account Stripe already bills at Solo renews as before.
				_, _, item := sub.Plan()
				pinned, known := p.tierPrices[item.Price.ID]
				renews := tenant.PlanFor(t).Canonical == tenant.PlanSolo && tenant.BillingSourceOf(t) == tenant.BillingStripe && tenant.SoloTierOf(t) == tenant.TierSolo
				if (!known || pinned != tenant.TierSolo || p.modeUnknown) && !renews {
					p.logger.WarnContext(ctx, "billing: solo on a price that isn't pinned, or with the stripe mode unknown; refused, recorded for reconciliation",
						slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("price", item.Price.ID))
					res.Unmapped = true
					return res, nil
				}
			}
			if item, named, ok := sub.TierItem(); ok {
				pinned, known := p.tierPrices[item.Price.ID]
				if !known || pinned != named || p.modeUnknown {
					// A tier's lookup key on a price KIFF didn't pin (moved, or
					// a new price before a restart), or a mode that can't be
					// told: nothing is granted.
					p.logger.WarnContext(ctx, "billing: a solo tier on a price that isn't pinned, or with the stripe mode unknown; refused, recorded for reconciliation",
						slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("price", item.Price.ID), slog.String("tier", string(named)))
					res.Unmapped = true
					return res, nil
				}
				tier = pinned
			}
			already := tenant.PlanFor(t).Canonical == tenant.PlanSolo && tenant.BillingSourceOf(t) == tenant.BillingStripe && tenant.SoloTierOf(t) == tier
			if tier != tenant.TierSolo && !already && (p.tiersOn == nil || !p.tiersOn(ctx)) {
				p.logger.WarnContext(ctx, "billing: a solo tier that isn't sold yet; refused, recorded for reconciliation",
					slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("tier", string(tier)))
				res.Unmapped = true
				return res, nil
			}
			// Read before anything is written: what the account was billed at.
			was, wasSolo := tenant.SoloTierOf(t), tenant.PlanFor(t).Canonical == tenant.PlanSolo
			var history []any
			if wasSolo && was != tier {
				// A change adds the tier before it to the history, for the
				// periods that ended by the time the new one started.
				since := p.now().UTC()
				if from, _, ok := sub.Period(); ok {
					since = from
				}
				history = tenant.WithSoloTierChange(t, was, since)
			}
			err = errors.Join(err, set(tenant.MetadataKeySoloTier, string(tier)))
			if history != nil {
				err = errors.Join(err, set(tenant.MetadataKeySoloTierHistory, history))
			}
		}
		err = errors.Join(err, set(metadataKeyPlan, plan), set(MetaBillingStatus, status),
			set(tenant.MetadataKeyBillingSource, string(tenant.BillingStripe)))
		if plan == string(tenant.PlanTeam) {
			err = errors.Join(err, set(tenant.MetadataKeySeats, max(seats, tenant.TeamMinSeats)))
		}
		if from, to, ok := sub.Period(); ok {
			err = errors.Join(err, set(tenant.MetadataKeyPeriodStart, from.Format(time.RFC3339)),
				set(tenant.MetadataKeyPeriodEnd, to.Format(time.RFC3339)))
		}
		res.Action = plan
	case status == "incomplete":
		res.Ignored = true
		return res, nil
	default:
		// Canceled, unpaid, incomplete_expired, paused: no plan follows.
		// No plan is billed now: the account may subscribe again, on
		// kiff.dev or in the app.
		err = errors.Join(set(metadataKeyPlan, string(tenant.PlanTrial)),
			set(tenant.MetadataKeyTrialEndsAt, p.now().UTC().Format(time.RFC3339)),
			set(MetaBillingStatus, StatusCanceled), set(tenant.MetadataKeyBillingSource, string(tenant.BillingNone)))
		res.Action = "ended"
	}
	if err != nil {
		return res, err
	}
	p.logger.InfoContext(ctx, "billing: subscription synced", slog.String("event", e.ID),
		slog.String("tenant", tenantID), slog.String("status", sub.Status), slog.String("plan", plan), slog.Int("seats", seats))
	return res, nil
}

// packPaid records a pack paid for through a checkout KIFF opened, once
// per payment: the payment's id is the pack's transaction, so a
// redelivered or async event records nothing more. A pack's tasks come
// from the pack table, never from the event.
func (p *Processor) packPaid(ctx context.Context, e Event, res Result) (Result, error) {
	obj := e.Data.Object
	if obj.PaymentStatus != "paid" {
		// Paid later: checkout.session.async_payment_succeeded records it.
		res.Ignored = true
		return res, nil
	}
	tenantID, packID := obj.Metadata[MetaTenant], obj.Metadata[MetaPack]
	pack, ok := p.catalog.Pack(packID)
	if p.packs == nil || tenantID == "" || !ok {
		p.logger.WarnContext(ctx, "billing: pack payment KIFF can't record; recorded for reconciliation",
			slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("pack", packID))
		res.Unmapped = true
		return res, nil
	}
	if pack.Credits > 0 && (p.credits == nil || pack.StripePrice == "") {
		// A pack of credits is granted on the web only with the credit ledger,
		// and only one kiff.dev sells (its Stripe price in the catalog): any
		// other one paid here is support's.
		p.logger.WarnContext(ctx, "billing: a pack of credits paid through Stripe that KIFF doesn't sell or can't record; recorded for reconciliation",
			slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("pack", packID))
		res.Unmapped = true
		return res, nil
	}
	if _, err := p.tenants.Get(ctx, tenantID); err != nil {
		if err == tenant.ErrNotFound {
			p.logger.WarnContext(ctx, "billing: pack payment names no account; recorded for reconciliation",
				slog.String("event", e.ID), slog.String("tenant", tenantID))
			res.Unmapped = true
			return res, nil
		}
		return res, fmt.Errorf("billing: read account: %w", err)
	}
	if err := p.link(ctx, tenantID, obj.Customer); err != nil {
		return res, err
	}
	txn := obj.PaymentIntent
	if txn == "" {
		txn = obj.ID
	}
	at := p.now().UTC()
	if obj.Created > 0 {
		at = time.Unix(obj.Created, 0).UTC()
	}
	if pack.Credits > 0 {
		// Only the pack's pinned price, at the table's amount and currency, VAT
		// included: a session on any other price (a moved lookup key, a price
		// made by hand, a discount) grants nothing and is support's.
		why, err := p.paidAsPinned(ctx, tenantID, obj, pack)
		if err != nil {
			return res, err
		}
		if why != "" {
			p.logger.WarnContext(ctx, "billing: a pack of credits not paid at its pinned price; recorded for reconciliation",
				slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("pack", pack.ID), slog.String("why", why))
			res.Unmapped = true
			return res, nil
		}
		// A pack's credits come from the pack table, never from the event, and
		// the payment is its transaction: recorded once.
		c, created, err := p.credits.RecordCredits(ctx, packs.CreditGrant{TenantID: tenantID, Pack: pack.ID, Credits: pack.Credits, Kind: packs.KindBought,
			Source: packs.SourceStripe, SourceTxn: txn, RequestID: obj.Metadata[MetaRequest], AnsweredBy: obj.Metadata[MetaAnsweredBy], At: at})
		if err != nil {
			return res, err
		}
		res.TenantID, res.Action, res.Duplicate = tenantID, "pack", !created
		if created {
			packs.TellApproved(ctx, p.requests, p.alerts, tenantID, obj.Metadata[MetaRequest], c.ID, p.now().UTC())
		}
		p.logger.InfoContext(ctx, "billing: pack of credits recorded", slog.String("event", e.ID), slog.String("tenant", tenantID),
			slog.String("pack", pack.ID), slog.String("entry", c.ID), slog.Int64("credits", pack.Credits), slog.Bool("created", created))
		return res, nil
	}
	entry, created, err := p.packs.Record(ctx, packs.Grant{TenantID: tenantID, Pack: pack.ID, Tasks: pack.Tasks, Kind: packs.KindBought,
		Source: packs.SourceStripe, SourceTxn: txn, RequestID: obj.Metadata[MetaRequest], AnsweredBy: obj.Metadata[MetaAnsweredBy], At: at})
	if err != nil {
		return res, err
	}
	res.TenantID, res.Action = tenantID, "pack"
	if !created {
		res.Duplicate = true
	} else {
		packs.TellApproved(ctx, p.requests, p.alerts, tenantID, obj.Metadata[MetaRequest], entry.ID, p.now().UTC())
	}
	p.logger.InfoContext(ctx, "billing: pack recorded", slog.String("event", e.ID), slog.String("tenant", tenantID),
		slog.String("pack", pack.ID), slog.String("entry", entry.ID), slog.Bool("created", created))
	return res, nil
}

// paidAsPinned says why a pack's session didn't sell exactly its pinned price
// at the table's amount and currency, or "" when it did. A session at the
// account's rate (MetaDiscount) sold it when: the rate is this account's,
// covers packs and was in force when the session was made; the session's
// one discount is the rate's own coupon, with no promotion code; its
// subtotal is the table's amount; and its total is that amount at the rate,
// as Stripe rounds it. A line or a rate that can't be read is an error: the
// event is tried again.
func (p *Processor) paidAsPinned(ctx context.Context, tenantID string, obj EventObject, pack packs.Pack) (string, error) {
	id, ok := p.packPrices.IDFor(pack.ID)
	if !ok || p.lines == nil {
		return "no pinned price", nil
	}
	if !strings.EqualFold(obj.Currency, pack.Currency) {
		return fmt.Sprintf("charged in %s, not %s", obj.Currency, pack.Currency), nil
	}
	if discID := obj.Metadata[MetaDiscount]; discID != "" || len(obj.Discounts) > 0 {
		why, err := p.soldAtRate(ctx, tenantID, discID, obj, pack)
		if why != "" || err != nil {
			return why, err
		}
	} else if obj.AmountTotal != int64(pack.Amount) {
		return fmt.Sprintf("charged %d %s, not %d %s", obj.AmountTotal, obj.Currency, pack.Amount, pack.Currency), nil
	}
	sold, err := p.lines.CheckoutLines(ctx, obj.ID)
	if err != nil {
		return "", fmt.Errorf("billing: read a pack's checkout lines: %w", err)
	}
	if len(sold) != 1 || sold[0] != id {
		return fmt.Sprintf("sold %v, not %s", sold, id), nil
	}
	return "", nil
}

// soldAtRate says why a discounted pack session isn't the account's rate
// as KIFF set it, or "" when it is (paidAsPinned).
func (p *Processor) soldAtRate(ctx context.Context, tenantID, discID string, obj EventObject, pack packs.Pack) (string, error) {
	if discID == "" || p.discounts == nil {
		return "a discount KIFF didn't put on its checkout", nil
	}
	d, err := p.discounts.Get(ctx, discID)
	if errors.Is(err, ErrDiscountNotFound) {
		return "a rate KIFF doesn't keep", nil
	}
	if err != nil {
		return "", fmt.Errorf("billing: read a pack's rate: %w", err)
	}
	made := time.Unix(obj.Created, 0)
	switch {
	case d.TenantID != tenantID:
		return "another account's rate", nil
	case !d.CoversPacks():
		return "a rate that doesn't cover packs", nil
	case obj.Created <= 0 || made.Before(d.StartsAt) || !made.Before(d.EndsAt) || (d.EndedAt != nil && !made.Before(*d.EndedAt)):
		return "a rate not in force when the checkout was made", nil
	case d.CouponID == "" || len(obj.Discounts) != 1 || string(obj.Discounts[0].Coupon) != d.CouponID:
		return "not the rate's own coupon", nil
	case obj.Discounts[0].PromotionCode != "":
		return "a promotion code", nil
	case obj.AmountSubtotal != int64(pack.Amount):
		return fmt.Sprintf("a subtotal of %d %s, not %d %s", obj.AmountSubtotal, obj.Currency, pack.Amount, pack.Currency), nil
	case !slices.Contains(Discounted(int64(pack.Amount), d.Rate), obj.AmountTotal):
		return fmt.Sprintf("charged %d %s, not %d %s at %d%%", obj.AmountTotal, obj.Currency, pack.Amount, pack.Currency, d.Rate), nil
	}
	return "", nil
}

// planRefunded is a refund of a plan's invoice. All of it refunded, on an
// account billed for a Solo tier on the web, takes the plan back, as the
// stores' REFUND does; a partial refund keeps it.
func (p *Processor) planRefunded(ctx context.Context, e Event, res Result) (Result, error) {
	if !e.Data.Object.Refunded {
		p.logger.InfoContext(ctx, "billing: partial refund of a plan's invoice; the plan is kept", slog.String("event", e.ID), slog.String("invoice", e.Data.Object.Invoice))
		res.Ignored = true
		return res, nil
	}
	return p.tierTakenBack(ctx, e, res, e.Data.Object.Customer, "solo tier refunded")
}

// tierTakenBack ends the plan of the account customer pays for, when Stripe
// bills it for Solo Plus or Max: the trial, ended, as the stores' REFUND
// and REVOKE do, and its subscription cancelled with Stripe in the same
// step, so it never charges again. Company, and Solo at its own price,
// aren't changed by a refund here.
func (p *Processor) tierTakenBack(ctx context.Context, e Event, res Result, customer, action string) (Result, error) {
	if customer == "" {
		res.Unmapped = true
		return res, nil
	}
	tenantID, err := p.store.TenantForCustomer(ctx, customer)
	if err != nil {
		return res, fmt.Errorf("billing: resolve tenant for customer: %w", err)
	}
	if tenantID == "" {
		res.Unmapped = true
		return res, nil
	}
	t, err := p.tenants.Get(ctx, tenantID)
	if err != nil {
		return res, fmt.Errorf("billing: read account: %w", err)
	}
	if tenant.BillingSourceOf(t) != tenant.BillingStripe || tenant.PlanFor(t).Canonical != tenant.PlanSolo || tenant.SoloTierOf(t) == tenant.TierSolo {
		res.TenantID, res.Ignored = tenantID, true
		return res, nil
	}
	if p.modeUnknown {
		p.logger.WarnContext(ctx, "billing: "+action+" with the stripe mode unknown; nothing taken back, recorded for reconciliation",
			slog.String("event", e.ID), slog.String("tenant", tenantID))
		res.TenantID, res.Unmapped = tenantID, true
		return res, nil
	}
	// The subscription ends with Stripe in the same step, so nothing charges
	// again for a plan the account no longer has.
	if subID, _ := t.Metadata[MetaStripeSubscriptionID].(string); subID != "" && p.cancels != nil {
		if err := p.cancels.CancelSubscription(ctx, subID); err != nil {
			return res, fmt.Errorf("billing: cancel the taken-back subscription: %w", err)
		}
	}
	set := func(key string, value any) error {
		if err := p.tenants.SetMetadata(ctx, tenantID, key, value); err != nil {
			return fmt.Errorf("billing: set %s: %w", key, err)
		}
		return nil
	}
	if err := errors.Join(set(metadataKeyPlan, string(tenant.PlanTrial)),
		set(tenant.MetadataKeyTrialEndsAt, p.now().UTC().Format(time.RFC3339)),
		set(MetaBillingStatus, StatusCanceled), set(tenant.MetadataKeyBillingSource, string(tenant.BillingNone))); err != nil {
		return res, err
	}
	res.TenantID, res.Action = tenantID, action
	p.logger.WarnContext(ctx, "billing: "+action+"; the plan is taken back and its subscription cancelled",
		slog.String("event", e.ID), slog.String("tenant", tenantID), slog.String("customer", customer))
	return res, nil
}

// packRefunded takes back the tasks or credits of a pack whose payment was refunded
// in full. A partial refund takes back its share of a pack of credits, also
// when it comes before the pack is recorded (the share is kept and taken at
// the grant); a pack of tasks is kept: support decides.
func (p *Processor) packRefunded(ctx context.Context, e Event, res Result) (Result, error) {
	obj := e.Data.Object
	if p.packs == nil || obj.PaymentIntent == "" {
		res.Ignored = true
		return res, nil
	}
	if !obj.Refunded {
		// Part refunded: a pack of credits gives back that share of its
		// credits, by what has been refunded of the charge in all (so a
		// redelivered or later partial refund takes no more than its share),
		// never more than it has left. A pack of tasks is kept: support decides.
		if p.credits != nil && obj.Amount > 0 && obj.AmountRefunded > 0 {
			c, found, err := p.credits.TakeBackShare(ctx, packs.SourceStripe, obj.PaymentIntent, obj.AmountRefunded, obj.Amount, p.now())
			if err != nil {
				return res, err
			}
			if found {
				res.TenantID, res.Action = c.TenantID, "pack partly refunded"
				p.logger.InfoContext(ctx, "billing: pack of credits partly refunded; its share taken back", slog.String("event", e.ID),
					slog.String("tenant", c.TenantID), slog.String("entry", c.ID), slog.Int64("refunded_cents", obj.AmountRefunded),
					slog.Int64("paid_cents", obj.Amount), slog.Int64("taken_back", c.TakenBack), slog.Int64("credits_left", c.CreditsLeft))
				return res, nil
			}
			// No pack of credits has the payment yet: the ledger keeps the
			// refund, and the pack is recorded with its share taken back. A
			// payment that is a pack of tasks', or a plan's, never arrives as
			// a pack of credits, so the kept share changes nothing for it.
			res.Action = "pack partly refunded before its payment; kept"
			p.logger.InfoContext(ctx, "billing: a partial refund of a payment no pack of credits has yet; its share is kept for a grant",
				slog.String("event", e.ID), slog.String("payment", obj.PaymentIntent),
				slog.Int64("refunded_cents", obj.AmountRefunded), slog.Int64("paid_cents", obj.Amount))
			return res, nil
		}
		p.logger.InfoContext(ctx, "billing: partial refund; any pack is kept", slog.String("event", e.ID), slog.String("payment", obj.PaymentIntent))
		res.Ignored = true
		return res, nil
	}
	return p.takeBack(ctx, e, res, "pack refunded")
}

// packDisputeClosed takes back the tasks of a pack whose payment's dispute
// was lost: the money went back to the buyer, as in a full refund. A
// dispute won, or still open, leaves the pack.
func (p *Processor) packDisputeClosed(ctx context.Context, e Event, res Result) (Result, error) {
	obj := e.Data.Object
	if p.packs == nil || obj.PaymentIntent == "" || !strings.EqualFold(obj.Status, "lost") {
		res.Ignored = true
		return res, nil
	}
	return p.takeBack(ctx, e, res, "pack dispute lost")
}

// takeBack takes back the pack bought with the event's payment. When the
// payment isn't recorded yet (the refund or dispute came first), the
// ledger keeps the take-back, and the pack is recorded taken back when the
// payment arrives. A payment that wasn't a pack's (a plan's invoice) never
// arrives as one, so its kept take-back changes nothing.
func (p *Processor) takeBack(ctx context.Context, e Event, res Result, action string) (Result, error) {
	payment := e.Data.Object.PaymentIntent
	// A refund or dispute names the payment, not its pack, so both ledgers are
	// asked: the one that has it takes it back, and each keeps the take-back
	// until its payment arrives. A payment is one pack's, so the other's kept
	// take-back never applies.
	if p.credits != nil {
		c, found, err := p.credits.RevokeCredits(ctx, packs.SourceStripe, payment, p.now())
		if err != nil {
			return res, err
		}
		if found {
			res.TenantID, res.Action = c.TenantID, action
			p.logger.InfoContext(ctx, "billing: "+action+" (credits)", slog.String("event", e.ID), slog.String("tenant", c.TenantID),
				slog.String("entry", c.ID), slog.Int64("credits", c.Credits), slog.Int64("taken_back", c.TakenBack))
			return res, nil
		}
	}
	entry, found, err := p.packs.Revoke(ctx, packs.SourceStripe, payment, p.now())
	if err != nil {
		return res, err
	}
	if !found {
		res.Action = action + " before its payment; kept"
		p.logger.InfoContext(ctx, "billing: take-back kept until its payment is recorded", slog.String("event", e.ID),
			slog.String("type", e.Type), slog.String("payment", payment))
		return res, nil
	}
	res.TenantID, res.Action = entry.TenantID, action
	p.logger.InfoContext(ctx, "billing: "+action, slog.String("event", e.ID), slog.String("tenant", entry.TenantID), slog.String("entry", entry.ID))
	return res, nil
}

// billsNow says Stripe bills t's plan now: its source is Stripe and its
// status active, past due or trialing.
func billsNow(t tenant.Tenant) bool {
	if tenant.BillingSourceOf(t) != tenant.BillingStripe {
		return false
	}
	switch status, _ := t.Metadata[MetaBillingStatus].(string); status {
	case StatusActive, StatusPastDue, "trialing":
		return true
	}
	return false
}
