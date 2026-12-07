package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/tenant"
)

// BalanceNow is the account's balance now and the start of its current period: what a change to what the account
// may spend records it was made in (tenant.BillingChange).
type BalanceNow func(ctx context.Context, t tenant.Tenant) (meter.Balance, time.Time, error)

// BalanceNow is t's balance now and the start of its current period.
func (h *CreditsHandler) BalanceNow(ctx context.Context, t tenant.Tenant) (meter.Balance, time.Time, error) {
	b, from, _, err := h.balanceOf(ctx, t, nil)
	return b, from, err
}

// viaMost is as many characters of a device's name as a billing change keeps.
const viaMost = 80

// changeVia is the device the change came from, by the name its person gave it at sign-in: the paired phone,
// computer or passkey device whose session made the request. "" from the web, which has none.
func changeVia(id auth.Identity) string {
	name := strings.TrimSpace(id.DeviceName)
	if utf8.RuneCountInString(name) > viaMost {
		name = string([]rune(name)[:viaMost])
	}
	return name
}

// billingChange is the record of a change to what t may spend, made now by id: the period it is made in and what
// that period had already spent past the included credits, read from balance (nil: the period's start, nothing).
func billingChange(ctx context.Context, balance BalanceNow, id auth.Identity, t tenant.Tenant, kind string, from, to int64, now time.Time) (tenant.BillingChange, error) {
	rec := tenant.BillingChange{At: now, By: id.Subject, Via: changeVia(id), Kind: kind, From: from, To: to}
	if balance == nil {
		rec.PeriodStart, _ = tenant.Period(t, now)
		return rec, nil
	}
	b, start, err := balance(ctx, t)
	if err != nil {
		return rec, err
	}
	rec.PeriodStart, rec.BeyondCents = start, b.BeyondCents
	return rec, nil
}

// billingChangeView is one change as the account's billing admins read it. A spend limit's is in cents; the voice
// setting's is on or off.
type billingChangeView struct {
	ID          string    `json:"id"`
	Kind        string    `json:"kind"`
	At          time.Time `json:"at"`
	By          string    `json:"by"`
	Via         string    `json:"via,omitempty"`
	FromCents   *int64    `json:"from_cents,omitempty"`
	ToCents     *int64    `json:"to_cents,omitempty"`
	FromOn      *bool     `json:"from_on,omitempty"`
	ToOn        *bool     `json:"to_on,omitempty"`
	PeriodStart time.Time `json:"period_start"`
	BeyondCents int64     `json:"beyond_cents"`
}

func viewOfBillingChange(c tenant.BillingChange) billingChangeView {
	v := billingChangeView{ID: c.ID, Kind: c.Kind, At: c.At.UTC(), By: c.By, Via: c.Via, PeriodStart: c.PeriodStart.UTC(), BeyondCents: c.BeyondCents}
	if c.Kind == tenant.BillingChangeVoiceIntoLimit {
		from, to := c.From == 1, c.To == 1
		v.FromOn, v.ToOn = &from, &to
	} else {
		from, to := c.From, c.To
		v.FromCents, v.ToCents = &from, &to
	}
	return v
}

// billingChanges lists the account's changes to what it may spend, newest first: who raised the spend limit or
// turned voice past the credits, on which device, from what to what. The account's billing admins only (CapBilling):
// by is a person's subject, which the app names from the members list.
func (h *CreditsHandler) billingChanges(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || strings.TrimSpace(id.Tenant) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "sign in to an account"})
		return
	}
	if !mayAddTasks(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "the account's billing changes are its billing admins'"})
		return
	}
	t, ok := h.account(w, r)
	if !ok {
		return
	}
	cs, err := h.tenants.BillingChanges(r.Context(), t.ID, tenant.BillingChangesListed)
	if err != nil {
		h.logger.ErrorContext(r.Context(), "credits: list billing changes failed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not read them"})
		return
	}
	out := make([]billingChangeView, 0, len(cs))
	for _, c := range cs {
		out = append(out, viewOfBillingChange(c))
	}
	writeJSON(w, http.StatusOK, map[string]any{"changes": out})
}
