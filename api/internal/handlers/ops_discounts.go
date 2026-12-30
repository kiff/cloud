package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/operatoraudit"
	"github.com/kiff/cloud/api/internal/tenant"
)

// Money writes in /ops: bonus credits and an account's rate. Each is for the
// money operators only (KIFF_OPS_MONEY_SUBJECTS, a shorter list than the
// console's: empty is no one), and each needs a fresh approval with the
// operator's own account passkey over exactly that request (auth.VerifyOpsPasskey),
// spent once. A money write is never let through for want of a check.

// opsMoney is the money gate's configuration (WithOpsMoney).
type opsMoney struct {
	subjects map[string]bool
	passkeys auth.PasskeyStore
	used     auth.SignedRequests
	rp       auth.RelyingParty
}

// WithOpsMoney names the operators who may make money writes in /ops, and
// where their passkeys and the approvals already spent are kept. Without
// it, or with no subject named, every money write is refused.
func WithOpsMoney(subjects []string, passkeys auth.PasskeyStore, used auth.SignedRequests, rp auth.RelyingParty) OpsOption {
	return func(h *OpsHandler) {
		m := &opsMoney{subjects: map[string]bool{}, passkeys: passkeys, used: used, rp: rp}
		for _, s := range subjects {
			if s = strings.TrimSpace(s); s != "" {
				m.subjects[s] = true
			}
		}
		h.money = m
	}
}

// maxMoneyBody bounds a money write's body: a few fields.
const maxMoneyBody = 8 << 10

// moneyWrite checks a money write before anything is read from it: the
// operator is a money operator (otherwise 404, as /ops is to anyone else),
// and their passkey approved this very request (otherwise 403
// passkey_required, with nothing changed). It answers the body, read once,
// whose hash the approval covered.
func (h *OpsHandler) moneyWrite(w http.ResponseWriter, r *http.Request) ([]byte, bool) {
	ctx := r.Context()
	id, err := auth.IdentityFrom(ctx)
	if err != nil || h.money == nil || !h.money.subjects[id.Subject] {
		http.NotFound(w, r)
		return nil, false
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, maxMoneyBody+1))
	if err != nil || len(body) > maxMoneyBody {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body can't be read"})
		return nil, false
	}
	refuse := func(why string) ([]byte, bool) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "passkey_required", "message": why})
		return nil, false
	}
	if h.money.passkeys == nil || h.money.used == nil {
		return refuse("money writes need a passkey check, and this deployment has none")
	}
	sum := sha256.Sum256(body)
	now := h.now().UTC()
	replay, until, err := auth.VerifyOpsPasskey(ctx, h.money.passkeys, h.money.rp, id, r.Method, r.URL.RequestURI(), hex.EncodeToString(sum[:]),
		r.Header.Get(auth.PasskeyAssertionHeader), now)
	if err != nil {
		if !errors.Is(err, auth.ErrOpsPasskey) {
			h.logger.ErrorContext(ctx, "ops: a money write's passkey couldn't be checked", slog.String("err", err.Error()))
		}
		return refuse("approve this with your passkey, then try again")
	}
	fresh, err := h.money.used.Use(ctx, replay, now, until)
	if err != nil {
		h.logger.ErrorContext(ctx, "ops: a money write's approval couldn't be recorded", slog.String("err", err.Error()))
		return refuse("the approval couldn't be recorded; nothing was changed")
	}
	if !fresh {
		return refuse("that approval was already used; approve again")
	}
	return body, true
}

// OpsDiscountStripe is what setting and ending a rate asks of Stripe;
// *billing.Stripe is one.
type OpsDiscountStripe interface {
	CoveredPrices(ctx context.Context, ids, lookupKeys []string) ([]billing.CoveredPrice, error)
	CreateDiscountCoupon(ctx context.Context, c billing.DiscountCoupon) (string, error)
	DeleteDiscountCoupon(ctx context.Context, couponID string) error
	ApplyDiscount(ctx context.Context, subscriptionID string, d billing.Discount) error
	RemoveDiscount(ctx context.Context, subscriptionID string, d billing.Discount) error
}

// opsDiscounts is the rates' configuration (WithOpsDiscounts).
type opsDiscounts struct {
	store  billing.DiscountStore
	stripe OpsDiscountStripe
	solo   billing.TierPrices
	packs  billing.PackPrices
	on     func(ctx context.Context) bool
}

// WithOpsDiscounts lets a money operator set and end an account's rate:
// rates are kept in store and charged through stripe, on the prices pinned
// at boot (solo, packs) and Company's seat. on is the ops_discounts switch:
// off (or nil), the routes answer 404.
func WithOpsDiscounts(store billing.DiscountStore, stripe OpsDiscountStripe, solo billing.TierPrices, packs billing.PackPrices, on func(ctx context.Context) bool) OpsOption {
	return func(h *OpsHandler) {
		if store != nil && stripe != nil {
			h.discounts = &opsDiscounts{store: store, stripe: stripe, solo: solo, packs: packs, on: on}
		}
	}
}

// discountsOn says the rates' routes answer: wired, and the switch on.
func (h *OpsHandler) discountsOn(ctx context.Context) bool {
	return h.discounts != nil && h.discounts.on != nil && h.discounts.on(ctx)
}

// discountView is a rate as /ops shows it.
type discountView struct {
	ID       string     `json:"id"`
	Rate     int        `json:"rate"`
	Covers   string     `json:"covers"`
	StartsAt time.Time  `json:"starts_at"`
	EndsAt   time.Time  `json:"ends_at"`
	EndedAt  *time.Time `json:"ended_at,omitempty"`
	Why      string     `json:"why"`
	SetBy    string     `json:"set_by"`
	Coupon   string     `json:"coupon,omitempty"`
}

func viewOfDiscount(d billing.Discount) discountView {
	return discountView{ID: d.ID, Rate: d.Rate, Covers: d.Covers, StartsAt: d.StartsAt, EndsAt: d.EndsAt, EndedAt: d.EndedAt, Why: d.Why, SetBy: d.SetBy, Coupon: d.CouponID}
}

// readDiscount serves GET /v1/ops/tenants/{id}/discount: the account's open
// rate, or none.
func (h *OpsHandler) readDiscount(w http.ResponseWriter, r *http.Request) {
	if !h.discountsOn(r.Context()) {
		http.NotFound(w, r)
		return
	}
	d, ok, err := h.discounts.store.Open(r.Context(), r.PathValue("id"))
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the rate can't be read"})
		return
	}
	if !ok {
		writeJSON(w, http.StatusOK, map[string]any{"discount": nil})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"discount": viewOfDiscount(d)})
}

// opsDiscountRequest is the body of POST /v1/ops/tenants/{id}/discount. The
// rate ends at the start of the day after EndsOn (UTC): "until 30 Jun 2027"
// includes the 30th.
type opsDiscountRequest struct {
	Rate   int    `json:"rate"`
	Covers string `json:"covers"`
	EndsOn string `json:"ends_on"`
	Why    string `json:"why"`
	Reason string `json:"reason"`
}

// DiscountName is what the invoice and the receipt print for a rate.
// English until its words are reviewed in the account's languages.
func DiscountName(d billing.Discount) string {
	return fmt.Sprintf("%d%% off, until %s", d.Rate, d.EndsAt.AddDate(0, 0, -1).Format("2 Jan 2006"))
}

// setDiscount serves POST /v1/ops/tenants/{id}/discount: a money write. It
// refuses a rate the account can't have (billed by a store, internal, or
// one already open) and any the rules refuse (billing.CheckDiscount),
// against what each price it covers costs in Stripe now. Then, in order:
// the row (one open per account, by the database), the audit entry (or the
// row goes), and Stripe's coupon, put on the subscription when the rate
// covers the plan. If Stripe refuses, what was made with Stripe is undone,
// the row goes, and the undoing is audited.
func (h *OpsHandler) setDiscount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !h.discountsOn(ctx) {
		http.NotFound(w, r)
		return
	}
	raw, ok := h.moneyWrite(w, r)
	if !ok {
		return
	}
	op := auth.MustIdentity(ctx).Subject
	var body opsDiscountRequest
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&body); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body is rate, covers, ends_on, why and reason"})
		return
	}
	body.Reason = strings.TrimSpace(body.Reason)
	ends, err := time.Parse(time.DateOnly, body.EndsOn)
	switch {
	case err != nil:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "ends_on is a date: 2027-06-30"})
		return
	case body.Reason == "":
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "a reason is required: it goes in the audit log"})
		return
	}
	t, err := h.tenants.Get(ctx, r.PathValue("id"))
	if errors.Is(err, tenant.ErrNotFound) {
		http.NotFound(w, r)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the account can't be read"})
		return
	}
	switch src := tenant.BillingSourceOf(t); {
	case src == tenant.BillingApple || src == tenant.BillingGoogle:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "billed_by_a_store", "message": "the App Store and Google Play bill this account: use their offer codes"})
		return
	case src == tenant.BillingContract || tenant.PlanFor(t).Canonical == tenant.PlanInternal:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "not_billed_by_kiff_dev", "message": "this account isn't billed on kiff.dev"})
		return
	}
	now := h.now().UTC()
	d := billing.Discount{ID: billing.NewDiscountID(), TenantID: t.ID, Rate: body.Rate, Covers: body.Covers,
		StartsAt: now, EndsAt: ends.UTC().AddDate(0, 0, 1), Why: body.Why, SetBy: op}
	// The prices it covers, as Stripe charges them now.
	var ids, keys []string
	if d.CoversPlan() {
		for id := range h.discounts.solo {
			ids = append(ids, id)
		}
		keys = append(keys, billing.PriceTeamMonthly)
	}
	if d.CoversPacks() {
		for id := range h.discounts.packs {
			ids = append(ids, id)
		}
	}
	slices.Sort(ids)
	if err := billing.CheckDiscount(d, now, nil); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	prices, err := h.discounts.stripe.CoveredPrices(ctx, ids, keys)
	if err != nil {
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Stripe's prices can't be read; nothing was set"})
		return
	}
	amounts, products, seen := make([]int64, 0, len(prices)), []string{}, map[string]bool{}
	for _, p := range prices {
		amounts = append(amounts, p.UnitAmount)
		if !seen[p.Product] {
			seen[p.Product] = true
			products = append(products, p.Product)
		}
	}
	if err := billing.CheckDiscount(d, now, amounts); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": err.Error()})
		return
	}
	if err := h.discounts.store.Create(ctx, d); errors.Is(err, billing.ErrDiscountOpen) {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "rate_open", "message": "the account already has a rate; end it first"})
		return
	} else if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the rate can't be recorded"})
		return
	}
	meta := map[string]any{"discount": d.ID, "rate": d.Rate, "covers": d.Covers, "ends_at": d.EndsAt.Format(time.RFC3339), "why": d.Why}
	if err := h.audit.Record(ctx, operatoraudit.Entry{OperatorSubject: op, Action: operatoraudit.ActionDiscountSet, TargetTenantID: t.ID, Reason: body.Reason, Metadata: meta}); err != nil {
		if derr := h.discounts.store.Delete(ctx, d.ID); derr != nil {
			h.logger.ErrorContext(ctx, "ops: a rate kept without its audit entry", slog.String("tenant", t.ID), slog.String("discount", d.ID), slog.String("err", derr.Error()))
		}
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the audit entry failed; nothing was set"})
		return
	}
	sub, _ := t.Metadata[billing.MetaStripeSubscriptionID].(string)
	coupon, err := h.discounts.stripe.CreateDiscountCoupon(ctx, billing.DiscountCoupon{Discount: d, Products: products, Name: DiscountName(d)})
	if err == nil {
		d.CouponID = coupon
		err = h.discounts.store.SetCoupon(ctx, d.ID, coupon)
	}
	if err == nil && d.CoversPlan() && sub != "" {
		err = h.discounts.stripe.ApplyDiscount(ctx, sub, d)
	}
	if err != nil {
		h.undoDiscount(ctx, op, t.ID, d, err)
		if errors.Is(err, billing.ErrScheduleNotKIFFs) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "the subscription follows a Stripe schedule made outside KIFF; the rate was undone, and nothing was set"})
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Stripe refused the rate; it was undone, and nothing was set"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"discount": viewOfDiscount(d)})
}

// undoDiscount takes back a rate Stripe refused part of: the coupon, so no
// checkout can carry it (on a subscription it's taken off first), then the
// row, then an audit entry saying so. What can't be undone is logged.
func (h *OpsHandler) undoDiscount(ctx context.Context, op, tenantID string, d billing.Discount, cause error) {
	log := func(what string, err error) {
		h.logger.ErrorContext(ctx, "ops: undoing a rate: "+what, slog.String("tenant", tenantID), slog.String("discount", d.ID), slog.String("err", err.Error()))
	}
	if d.CouponID != "" {
		if err := h.discounts.stripe.DeleteDiscountCoupon(ctx, d.CouponID); err != nil {
			log("its coupon is still in Stripe", err)
		}
	}
	if err := h.discounts.store.Delete(ctx, d.ID); err != nil {
		log("its row is still kept", err)
	}
	if err := h.audit.Record(ctx, operatoraudit.Entry{OperatorSubject: op, Action: operatoraudit.ActionDiscountUndone, TargetTenantID: tenantID,
		Reason: "Stripe refused it: " + cause.Error(), Metadata: map[string]any{"discount": d.ID}}); err != nil {
		log("its audit entry", err)
	}
}

// opsDiscountEndRequest is the body of POST /v1/ops/tenants/{id}/discount/end.
type opsDiscountEndRequest struct {
	Discount string `json:"discount"`
	Reason   string `json:"reason"`
}

// endDiscount serves POST /v1/ops/tenants/{id}/discount/end: a money write
// that ends the account's open rate now, named by its id. The audit entry
// first; then Stripe: off the subscription, and its coupon deleted so no
// checkout can carry it; then the row. If Stripe refuses, the rate stays
// open and it can be tried again.
func (h *OpsHandler) endDiscount(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if !h.discountsOn(ctx) {
		http.NotFound(w, r)
		return
	}
	raw, ok := h.moneyWrite(w, r)
	if !ok {
		return
	}
	op := auth.MustIdentity(ctx).Subject
	var body opsDiscountEndRequest
	if err := json.Unmarshal(raw, &body); err != nil || body.Discount == "" || strings.TrimSpace(body.Reason) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "name the rate (discount) and a reason"})
		return
	}
	id := r.PathValue("id")
	d, open, err := h.discounts.store.Open(ctx, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the rate can't be read"})
		return
	}
	if !open || d.ID != body.Discount {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such open rate on this account"})
		return
	}
	t, err := h.tenants.Get(ctx, id)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the account can't be read"})
		return
	}
	if err := h.audit.Record(ctx, operatoraudit.Entry{OperatorSubject: op, Action: operatoraudit.ActionDiscountEnd, TargetTenantID: id,
		Reason: strings.TrimSpace(body.Reason), Metadata: map[string]any{"discount": d.ID}}); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the audit entry failed; the rate is still on"})
		return
	}
	if err := EndDiscountWithStripe(ctx, h.discounts.stripe, t, d); err != nil {
		h.logger.ErrorContext(ctx, "ops: ending a rate with Stripe", slog.String("tenant", id), slog.String("discount", d.ID), slog.String("err", err.Error()))
		if errors.Is(err, billing.ErrScheduleNotKIFFs) {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "the subscription follows a Stripe schedule made outside KIFF; the rate is still on"})
			return
		}
		writeJSON(w, http.StatusBadGateway, map[string]string{"error": "Stripe refused; the rate is still on, try again"})
		return
	}
	now := h.now().UTC()
	if err := h.discounts.store.End(ctx, d.ID, now); err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "Stripe no longer charges it, but the rate's end can't be recorded; try again"})
		return
	}
	d.EndedAt = &now
	writeJSON(w, http.StatusOK, map[string]any{"discount": viewOfDiscount(d)})
}

// EndDiscountWithStripe stops Stripe charging a rate: off the account's
// subscription when it covers the plan, and its coupon deleted. Each step is
// done once already done, so ending again is safe.
func EndDiscountWithStripe(ctx context.Context, s OpsDiscountStripe, t tenant.Tenant, d billing.Discount) error {
	if sub, _ := t.Metadata[billing.MetaStripeSubscriptionID].(string); sub != "" && d.CoversPlan() && d.CouponID != "" {
		if err := s.RemoveDiscount(ctx, sub, d); err != nil {
			return err
		}
	}
	return s.DeleteDiscountCoupon(ctx, d.CouponID)
}
