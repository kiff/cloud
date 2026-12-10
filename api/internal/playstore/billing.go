package playstore

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/appstore"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/packs"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Tenant metadata written with a Google-billed plan: the Play subscription's
// purchase token, and when its current period ends.
const (
	MetaPurchaseToken = "google_purchase_token"
	MetaExpiresAt     = "google_expires_at"
)

// ErrPending is a purchase Play hasn't been paid for yet: nothing applies
// until it is (its notification applies it then).
var ErrPending = errors.New("playstore: the purchase is pending payment")

// GooglePlay is Google Play as an appstore.Store, with catalog's product
// ids.
func GooglePlay(catalog packs.Catalog) appstore.Store {
	return appstore.Store{Name: "google", Billing: tenant.BillingGoogle, PackSource: packs.SourceGoogle,
		MetaSubscription: MetaPurchaseToken, MetaExpiresAt: MetaExpiresAt,
		SoloProduct: catalog.Solo.GoogleProduct, PackProduct: catalog.ByGoogleProduct, TierProduct: catalog.TierByGoogleProduct}
}

// API is the Play Developer API calls KIFF makes; *Client in production.
type API interface {
	PackageName() string
	Subscription(ctx context.Context, token string) (Subscription, error)
	Product(ctx context.Context, product, token string) (ProductPurchase, error)
	Acknowledge(ctx context.Context, product, token string) error
	AcknowledgeProduct(ctx context.Context, product, token string) error
	ConsumeProduct(ctx context.Context, product, token string) error
}

// Billing applies Google Play purchases: those the app sends, and those
// Play's notifications name. Each is read back from Play first.
type Billing struct {
	api       API
	processor *appstore.Processor
	accounts  appstore.Accounts
	tenants   tenant.Store
	purchases Purchases
	catalog   packs.Catalog
	logger    *slog.Logger
	now       func() time.Time
}

// NewBilling applies purchases read through api with processor's plan and
// pack rules, as Google Play (processor is set to that store), recording
// each in purchases. accounts resolves Play's obfuscatedExternalAccountId,
// the account's app_account_token.
func NewBilling(api API, processor *appstore.Processor, accounts appstore.Accounts, tenants tenant.Store, purchases Purchases, catalog packs.Catalog, logger *slog.Logger) *Billing {
	if logger == nil {
		logger = slog.Default()
	}
	return &Billing{api: api, processor: processor.WithStore(GooglePlay(catalog)), accounts: accounts, tenants: tenants,
		purchases: purchases, catalog: catalog, logger: logger, now: time.Now}
}

// WithClock sets the clock, for tests.
func (b *Billing) WithClock(now func() time.Time) *Billing {
	b.now = now
	b.processor.WithClock(now)
	return b
}

// Outcome is what applying a purchase did.
type Outcome struct {
	billing.Result
	// Acknowledged: KIFF acknowledged Solo's subscription with Play now.
	Acknowledged bool
	// ToItsAccount: the app sent a pack bought under another KIFF account
	// (ErrNotYours), and KIFF credited it to that account now, from Play's
	// own record, as Play's notice would. The caller gets nothing; the app
	// may finish (consume) it, since the account that paid has it.
	ToItsAccount bool
}

// Purchased verifies and applies a purchase the app sent: product is the
// Play product id, token its purchase token. Solo is read with
// subscriptionsv2 and acknowledged once applied; a pack with products.get,
// and consumed by the app. Errors are appstore's (ErrNotYours,
// ErrBilledElsewhere, ErrNotSolo, ErrSandbox, ErrUnknownProduct),
// ErrNoPurchase, ErrPending, or a failure to retry.
func (b *Billing) Purchased(ctx context.Context, product, token string, c appstore.Caller) (Outcome, error) {
	product, token = strings.TrimSpace(product), strings.TrimSpace(token)
	if product == "" || token == "" {
		return Outcome{}, ErrNoPurchase
	}
	_, tier := b.catalog.TierByGoogleProduct(product)
	switch {
	case product == b.catalog.Solo.GoogleProduct || tier:
		// Solo's subscription, at any tier: the processor says whether a tier is sold.
		sub, err := b.api.Subscription(ctx, token)
		if err != nil {
			return Outcome{}, err
		}
		// The app sends the product it bought. A deferred plan change (a downgrade) lists it as the product that
		// starts when the paid period ends, beside the one the person keeps until then: what applies is what Play
		// entitles now (Product), and the change applies at the renewal, as any renewal does.
		if !sub.Lists(product) {
			return Outcome{}, fmt.Errorf("%w: %s", appstore.ErrUnknownProduct, sub.Product())
		}
		if to := sub.DeferredTo(); to != "" {
			b.logger.InfoContext(ctx, "playstore: a deferred plan change; the current product holds until its period ends",
				slog.String("product", sub.Product()), slog.String("deferred_to", to), slog.Time("until", sub.Expires()))
		}
		kind, ok := subKind(sub.SubscriptionState)
		if !ok {
			return Outcome{}, ErrPending
		}
		replaced, err := b.relink(ctx, sub, token)
		if err != nil {
			return Outcome{}, err
		}
		res, err := b.processor.PurchasedAs(ctx, kind, b.subTxn(sub, token, kind, replaced), c)
		if err != nil {
			return Outcome{Result: res}, err
		}
		return b.recordSub(ctx, res, sub, token)
	default:
		if _, ok := b.catalog.ByGoogleProduct(product); !ok {
			return Outcome{}, fmt.Errorf("%w: %s", appstore.ErrUnknownProduct, product)
		}
		pp, err := b.api.Product(ctx, product, token)
		if err != nil {
			return Outcome{}, err
		}
		if pp.PurchaseState == ProductPending {
			return Outcome{}, ErrPending
		}
		kind := ""
		if pp.PurchaseState == ProductCanceled {
			kind = appstore.Refund
		}
		res, err := b.processor.PurchasedAs(ctx, kind, b.productTxn(pp, token, kind), c)
		if errors.Is(err, appstore.ErrNotYours) {
			return b.toItsAccount(ctx, pp, token)
		}
		if err != nil {
			return Outcome{Result: res}, err
		}
		return b.recordProduct(ctx, res, pp, token)
	}
}

// toItsAccount credits a pack the app sent from another KIFF account (a
// Restore signed in to the wrong account, the same Google account on two)
// to the account it was bought under, read from Play as notifyProduct
// reads it, and answers ErrNotYours all the same: the caller gets nothing.
// The app finishes a pack it sent, which consumes it, after which Play's
// own notice is the only way to that account; crediting it here first means
// a pack is never consumed unpaid-for. Packs are recorded once per token, so
// the notice that comes later changes nothing. ToItsAccount says it was
// credited; when it can't be (no such account, a test purchase, a store
// error), the answer is ErrNotYours alone, and the app keeps the purchase.
func (b *Billing) toItsAccount(ctx context.Context, pp ProductPurchase, token string) (Outcome, error) {
	kind := appstore.OneTimeCharge
	if pp.PurchaseState == ProductCanceled {
		kind = appstore.Refund
	}
	res := billing.Result{EventID: "app-restore:" + pp.OrderID, EventType: "app"}
	res, err := b.processor.ApplyEvent(ctx, res, kind, b.productTxn(pp, token, kind))
	if err != nil || res.TenantID == "" || res.Unmapped || res.Ignored {
		if err != nil {
			b.logger.WarnContext(ctx, "playstore: another account's pack not credited to it; the app keeps it", slog.String("err", err.Error()))
		}
		return Outcome{}, appstore.ErrNotYours
	}
	if _, err := b.recordProduct(ctx, res, pp, token); err != nil {
		return Outcome{}, err
	}
	// The app that sent it keeps it unconsumed, so nothing else acknowledges
	// it: KIFF does, or Play refunds it in three days and the account that
	// paid loses the money back while keeping the credits. A failed
	// acknowledgement is an error, so the app sends it again: the credit is
	// recorded once whatever happens.
	if err := b.acknowledgeProduct(ctx, pp, token); err != nil {
		return Outcome{}, err
	}
	// Credited and acknowledged: consumed too, since the phone that sent it
	// keeps it and would never consume it, so its Google account can buy that
	// pack again. Only here: a pack credited from Play's notice is still the
	// buying phone's to consume. A failed consume costs no money (the pack is
	// credited and acknowledged) and is tried again on the next send.
	if pp.PurchaseState == ProductPurchased {
		if err := b.api.ConsumeProduct(ctx, pp.ProductID, token); err != nil && !errors.Is(err, ErrNoPurchase) {
			b.logger.WarnContext(ctx, "playstore: another account's pack credited but not consumed; tried again on the next send", slog.String("err", err.Error()))
		}
	}
	b.logger.InfoContext(ctx, "playstore: a pack sent from another account; credited to its own", slog.String("tenant", res.TenantID),
		slog.String("action", res.Action))
	return Outcome{ToItsAccount: true}, appstore.ErrNotYours
}

// Notify applies one Real-time Developer Notification: the purchase it
// names is read back from Play and applied as it is now, so a redelivery,
// or notifications out of order, apply the same state. What can't be
// applied (no account, billed elsewhere, a test purchase) is logged and
// answered without error, so Pub/Sub stops retrying; a failure is an error,
// so it retries.
func (b *Billing) Notify(ctx context.Context, n DeveloperNotification) (Outcome, error) {
	res := billing.Result{EventID: n.MessageID, EventType: "google:" + n.Kind()}
	if n.PackageName != b.api.PackageName() {
		b.logger.WarnContext(ctx, "playstore: notification for another app; ignored", slog.String("package", n.PackageName))
		res.Ignored = true
		return Outcome{Result: res}, nil
	}
	switch {
	case n.SubscriptionNotification != nil:
		sn := n.SubscriptionNotification
		return b.notifySub(ctx, res, sn.PurchaseToken, sn.NotificationType == SubRevoked)
	case n.OneTimeProductNotification != nil:
		on := n.OneTimeProductNotification
		return b.notifyProduct(ctx, res, on.Sku, on.PurchaseToken, false)
	case n.VoidedPurchaseNotification != nil:
		vn := n.VoidedPurchaseNotification
		if vn.ProductType == VoidedSubscription {
			return b.notifySub(ctx, res, vn.PurchaseToken, true)
		}
		product, err := b.productOf(ctx, vn.PurchaseToken)
		if err != nil {
			return Outcome{Result: res}, err
		}
		if product == "" {
			res.Unmapped = true
			b.logger.WarnContext(ctx, "playstore: voided purchase KIFF can't find; recorded for reconciliation", slog.String("order", vn.OrderID))
			return Outcome{Result: res}, nil
		}
		return b.notifyProduct(ctx, res, product, vn.PurchaseToken, true)
	}
	// A test notification from the Play Console, or a kind KIFF doesn't act on.
	res.Ignored = true
	return Outcome{Result: res}, nil
}

// notifySub applies a subscription as Play has it now. revoked: Play said
// it was revoked or voided; it's taken back unless Play still entitles it.
func (b *Billing) notifySub(ctx context.Context, res billing.Result, token string, revoked bool) (Outcome, error) {
	sub, err := b.api.Subscription(ctx, token)
	if errors.Is(err, ErrNoPurchase) {
		res.Unmapped = true
		return Outcome{Result: res}, nil
	}
	if err != nil {
		return Outcome{Result: res}, err
	}
	kind, ok := subKind(sub.SubscriptionState)
	if !ok {
		res.Ignored = true
		return Outcome{Result: res}, nil
	}
	if revoked && kind != appstore.DidRenew && kind != appstore.DidFailToRenew {
		kind = appstore.Revoke
	}
	replaced, err := b.relink(ctx, sub, token)
	if err != nil {
		return Outcome{Result: res}, err
	}
	res, err = b.processor.ApplyEvent(ctx, res, kind, b.subTxn(sub, token, kind, replaced))
	if err != nil || res.TenantID == "" || res.Unmapped {
		return Outcome{Result: res}, err
	}
	return b.recordSub(ctx, res, sub, token)
}

// notifyProduct applies a pack as Play has it now; voided takes it back.
func (b *Billing) notifyProduct(ctx context.Context, res billing.Result, product, token string, voided bool) (Outcome, error) {
	pp, err := b.api.Product(ctx, product, token)
	if errors.Is(err, ErrNoPurchase) {
		res.Unmapped = true
		return Outcome{Result: res}, nil
	}
	if err != nil {
		return Outcome{Result: res}, err
	}
	if pp.PurchaseState == ProductPending {
		res.Ignored = true
		return Outcome{Result: res}, nil
	}
	kind := appstore.OneTimeCharge
	if voided || pp.PurchaseState == ProductCanceled {
		kind = appstore.Refund
	}
	res, err = b.processor.ApplyEvent(ctx, res, kind, b.productTxn(pp, token, kind))
	if err != nil || res.TenantID == "" || res.Unmapped {
		return Outcome{Result: res}, err
	}
	out, err := b.recordProduct(ctx, res, pp, token)
	if err != nil || voided || res.Ignored {
		return out, err
	}
	// Credited from Play's notice: acknowledged too, so a pack the app never
	// consumed (sent from another account, kept) isn't refunded unasked.
	return out, b.acknowledgeProduct(ctx, pp, token)
}

// acknowledgeProduct acknowledges a pack KIFF credited, when Play says it's
// bought and not acknowledged yet. One already acknowledged or consumed is
// left as it is, and so is a purchase Play no longer has.
func (b *Billing) acknowledgeProduct(ctx context.Context, pp ProductPurchase, token string) error {
	if pp.PurchaseState != ProductPurchased || pp.AcknowledgementState != 0 {
		return nil
	}
	if err := b.api.AcknowledgeProduct(ctx, pp.ProductID, token); err != nil && !errors.Is(err, ErrNoPurchase) {
		return fmt.Errorf("playstore: acknowledge a pack: %w", err)
	}
	return nil
}

// productOf is the pack product a voided one-time purchase was for: from
// KIFF's record of it, else by asking Play under each pack's product.
func (b *Billing) productOf(ctx context.Context, token string) (string, error) {
	if p, ok, err := b.purchases.Get(ctx, token); err != nil {
		return "", err
	} else if ok {
		return p.Product, nil
	}
	for _, p := range b.catalog.Packs {
		if p.GoogleProduct == "" {
			continue
		}
		_, err := b.api.Product(ctx, p.GoogleProduct, token)
		if err == nil {
			return p.GoogleProduct, nil
		}
		if !errors.Is(err, ErrNoPurchase) {
			return "", err
		}
	}
	return "", nil
}

// recordSub records Solo's purchase, then acknowledges it with Play if it
// isn't yet: Play refunds a subscription not acknowledged within three days.
// Only a subscription KIFF applied is acknowledged.
func (b *Billing) recordSub(ctx context.Context, res billing.Result, sub Subscription, token string) (Outcome, error) {
	out := Outcome{Result: res}
	p := Purchase{Token: token, TenantID: res.TenantID, Product: sub.Product(), Kind: KindSubscription,
		OrderID: sub.LatestOrderID, State: sub.SubscriptionState, Test: sub.TestPurchase != nil}
	created, err := b.purchases.Record(ctx, p)
	if err != nil {
		return out, err
	}
	out.Duplicate = !created
	switch sub.SubscriptionState {
	case StateActive, StateCanceled, StateInGrace:
	default:
		return out, nil
	}
	if sub.AcknowledgementState != AckPending {
		return out, nil
	}
	if err := b.acknowledge(ctx, sub, token); err != nil {
		return out, fmt.Errorf("playstore: acknowledge: %w", err)
	}
	out.Acknowledged = true
	if err := b.purchases.Acknowledged(ctx, token, b.now().UTC()); err != nil {
		return out, err
	}
	b.logger.InfoContext(ctx, "playstore: subscription acknowledged", slog.String("tenant", res.TenantID), slog.String("order", sub.LatestOrderID))
	return out, nil
}

// acknowledge acknowledges a subscription with Play under the product it entitles now. A subscription of one line
// item is acknowledged under it, as Play documents. A deferred plan change lists two (the product kept until the paid
// period ends, and the one after it), and Play documents neither as the one its acknowledgement takes: each is tried,
// the current one first, and it's done only once Play reads the purchase back acknowledged. Unacknowledged, Play
// refunds it after three days and the change the person made is undone, so a 200 alone isn't trusted there.
func (b *Billing) acknowledge(ctx context.Context, sub Subscription, token string) error {
	if len(sub.LineItems) <= 1 {
		return b.api.Acknowledge(ctx, sub.Product(), token)
	}
	tried := []string{}
	for _, product := range sub.products() {
		if err := b.api.Acknowledge(ctx, product, token); err != nil && !errors.Is(err, ErrNoPurchase) {
			return err
		}
		tried = append(tried, product)
		now, err := b.api.Subscription(ctx, token)
		if err != nil {
			return err
		}
		if now.AcknowledgementState == AckDone {
			return nil
		}
	}
	return fmt.Errorf("Play still reads it unacknowledged after acknowledging it under %s", strings.Join(tried, ", "))
}

func (b *Billing) recordProduct(ctx context.Context, res billing.Result, pp ProductPurchase, token string) (Outcome, error) {
	state := "purchased"
	if pp.PurchaseState == ProductCanceled {
		state = "canceled"
	}
	if res.Action == "pack refunded" {
		state = "refunded"
	}
	_, err := b.purchases.Record(ctx, Purchase{Token: token, TenantID: res.TenantID, Product: pp.ProductID, Kind: KindProduct,
		OrderID: pp.OrderID, State: state, Test: pp.Test()})
	return Outcome{Result: res}, err
}

// relink follows Play's linkedPurchaseToken: a resubscription or a plan
// change replaces the token that bills the account. When the account's
// recorded token is the one replaced, the new one takes its place, so it
// isn't refused as a second subscription.
func (b *Billing) relink(ctx context.Context, sub Subscription, token string) (bool, error) {
	linked := sub.LinkedPurchaseToken
	if linked == "" || linked == token {
		return false, nil
	}
	tenantID, err := b.accounts.TenantFor(ctx, sub.ExternalAccountIdentifiers.ObfuscatedExternalAccountID)
	if err != nil || tenantID == "" {
		return false, err
	}
	t, err := b.tenants.Get(ctx, tenantID)
	if errors.Is(err, tenant.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("playstore: read account: %w", err)
	}
	if stored, _ := t.Metadata[MetaPurchaseToken].(string); stored != linked || tenant.BillingSourceOf(t) != tenant.BillingGoogle {
		return false, nil
	}
	if err := b.tenants.SetMetadata(ctx, tenantID, MetaPurchaseToken, token); err != nil {
		return false, fmt.Errorf("playstore: relink: %w", err)
	}
	// The new subscription's period may end before the replaced one's.
	if err := b.tenants.SetMetadata(ctx, tenantID, MetaExpiresAt, ""); err != nil {
		return false, fmt.Errorf("playstore: relink: %w", err)
	}
	b.logger.InfoContext(ctx, "playstore: subscription replaced by its linked purchase", slog.String("tenant", tenantID))
	return true, nil
}

// subKind is the appstore event a subscription state applies as; false for
// one not paid yet.
func subKind(state string) (string, bool) {
	switch state {
	case StateActive, StateCanceled:
		// Canceled: renewal is off, and Solo holds until the period ends.
		return appstore.DidRenew, true
	case StateInGrace, StateOnHold:
		// Play is retrying the payment: the plan stays, past due, until
		// the subscription expires.
		return appstore.DidFailToRenew, true
	case StatePaused, StateExpired:
		return appstore.Expired, true
	}
	return "", false
}

// subTxn is Solo's subscription as an appstore.Transaction. The purchase
// token is both its id and the subscription's (renewals keep it). Play
// gives no period start: Solo is monthly, so the period is the month before
// its expiry, not before the subscription started.
func (b *Billing) subTxn(sub Subscription, token, kind string, replaced bool) appstore.Transaction {
	product, expires := sub.Product(), sub.Expires()
	var renewsAs string
	if i := sub.deferring(b.now()); i >= 0 {
		// A deferred plan change, pending: the period running is the replaced item's, to that item's own expiry,
		// whatever the item after it shows. The processor keeps the start it recorded for that period.
		li := sub.LineItems[i]
		product, expires, renewsAs = li.ProductID, li.ExpiryTime.UTC(), li.DeferredItemReplacement.ProductID
	}
	start := sub.StartTime.UTC()
	// A token that has just replaced its linked purchase is in its first period, which starts at its startTime: an
	// upgrade's (CHARGE_FULL_PRICE) can be longer than a month, as Play adds the old plan's unused value to it as time.
	if !replaced && !sub.FreeTrial() && !expires.IsZero() {
		if s := expires.AddDate(0, -1, 0); s.After(start) {
			start = s
		}
	}
	txn := appstore.Transaction{TransactionID: token, OriginalTransactionID: token, ProductID: product,
		Type: appstore.TypeSubscription, PurchaseDate: start.UnixMilli(), ExpiresDate: expires.UnixMilli(),
		AppAccountToken: sub.ExternalAccountIdentifiers.ObfuscatedExternalAccountID, Environment: "Production", Quantity: 1,
		RenewalKnown: true, RenewsAs: renewsAs}
	if start.IsZero() {
		txn.PurchaseDate = 0
	}
	if expires.IsZero() {
		txn.ExpiresDate = 0
	}
	if sub.FreeTrial() {
		txn.OfferType, txn.OfferDiscountType = 1, "FREE_TRIAL"
	}
	if sub.TestPurchase != nil {
		txn.Environment = appstore.EnvSandbox
	}
	if kind == appstore.Revoke {
		txn.RevocationDate = b.now().UnixMilli()
	}
	return txn
}

// productTxn is a pack's purchase as an appstore.Transaction, by its
// purchase token: a pack is recorded once per token.
func (b *Billing) productTxn(pp ProductPurchase, token, kind string) appstore.Transaction {
	txn := appstore.Transaction{TransactionID: token, OriginalTransactionID: token, ProductID: pp.ProductID,
		Type: appstore.TypeConsumable, PurchaseDate: pp.Purchased().UnixMilli(),
		AppAccountToken: pp.ObfuscatedExternalAccountID, Environment: "Production", Quantity: max(pp.Quantity, 1)}
	if pp.Purchased().IsZero() {
		txn.PurchaseDate = 0
	}
	if pp.Test() {
		txn.Environment = appstore.EnvSandbox
	}
	if kind == appstore.Refund {
		txn.RevocationDate = b.now().UnixMilli()
	}
	return txn
}
