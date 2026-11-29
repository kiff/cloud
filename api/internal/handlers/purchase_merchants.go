package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/purchase"
)

// PurchaseMerchantStore is what the owner's merchant asks are read from and
// answered in (purchase/known.go).
type PurchaseMerchantStore interface {
	MerchantAsks(ctx context.Context, tenant string) ([]purchase.MerchantAsk, error)
	MerchantAsk(ctx context.Context, tenant, id string) (purchase.MerchantAsk, error)
	AllowMerchant(ctx context.Context, tenant, id, by string) error
}

// PurchaseMerchants serves the owner's merchant asks: a purchase KIFF
// declined because the shop charged through a merchant account it hasn't
// seen there, and the owner's yes that lets that account charge for the
// shop's future purchases. The yes is signed with the approval key, behind
// the device's screen lock, over the ask's line (purchase.AllowLine), a
// newline, and the signing time (RFC 3339, within the last 10 minutes); a
// no is simply not allowing it.
type PurchaseMerchants struct {
	Store PurchaseMerchantStore
	// Tenants are the accounts purchases are on for (empty: every
	// account); any other account has no merchant asks.
	Tenants purchase.Tenants
}

// Register attaches the routes.
func (h *PurchaseMerchants) Register(authed *http.ServeMux) {
	authed.HandleFunc("GET /v1/me/purchase-merchants", h.list)
	authed.HandleFunc("POST /v1/me/purchase-merchants/{ask}/allow", h.allow)
}

// merchantAskView is one ask as the apps draw it: KIFF's words, and the
// line the approval key signs.
type merchantAskView struct {
	purchase.MerchantAsk
	Line  string            `json:"line"`
	Words map[string]string `json:"words"`
}

// merchantWords are an ask's words. English until the words batch gives
// every language.
func merchantWords(a purchase.MerchantAsk) map[string]string {
	descriptor := a.Descriptor
	if descriptor == "" {
		descriptor = "a merchant name the issuer didn't give"
	}
	return map[string]string{
		"title": a.Key.Site + " now charges through another merchant account",
		"body": "A purchase at " + a.Key.Site + " was charged as \"" + descriptor + "\", through a merchant account KIFF hasn't seen for this shop, " +
			"so it was declined and nothing was paid. Allow it for future purchases at " + a.Key.Site + "?",
		"statement": "Your statement would show \"" + descriptor + "\".",
		"allow":     "Allow for future purchases",
		"not_now":   "Not now",
		"prompt":    "Allow " + descriptor + " for " + a.Key.Site,
	}
}

func (h *PurchaseMerchants) person(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || strings.TrimSpace(id.Tenant) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a session is required"})
		return auth.Identity{}, false
	}
	if !id.IsPerson() || id.AgentID != "" || id.DomainID != "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "human session required"})
		return auth.Identity{}, false
	}
	if !h.Tenants.Allows(id.Tenant) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return auth.Identity{}, false
	}
	return id, true
}

// list answers the account's pending merchant asks, newest first.
func (h *PurchaseMerchants) list(w http.ResponseWriter, r *http.Request) {
	id, ok := h.person(w, r)
	if !ok {
		return
	}
	asks, err := h.Store.MerchantAsks(r.Context(), id.Tenant)
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "read the merchant asks failed"})
		return
	}
	out := make([]merchantAskView, 0, len(asks))
	for _, a := range asks {
		out = append(out, merchantAskView{MerchantAsk: a, Line: purchase.AllowLine(id.Tenant, a), Words: merchantWords(a)})
	}
	writeJSON(w, http.StatusOK, map[string]any{"asks": out})
}

type allowBody struct {
	Signature struct {
		SignedAt string `json:"signed_at"`
		Value    string `json:"value"`
	} `json:"signature"`
}

// allow adds an ask's merchant account to its shop's known set: for a
// person who manages the account's Cards, signed with this device's
// approval key over the ask's line, once.
func (h *PurchaseMerchants) allow(w http.ResponseWriter, r *http.Request) {
	id, ok := h.person(w, r)
	if !ok {
		return
	}
	if (id.MemberRole != "" && !can(id, membership.CapCardsManage)) || (id.MemberRole == "" && !id.HasRole("admin")) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "forbidden", "detail": "allowing a shop's merchant account takes cards.manage"})
		return
	}
	if len(id.ApprovalKey) == 0 || id.DeviceID == "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "approval_key_required",
			"detail": "a shop's merchant account is allowed with the phone's approval key, behind its screen lock"})
		return
	}
	var body allowBody
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10)).Decode(&body); err != nil || body.Signature.Value == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "a signature over the ask's line"})
		return
	}
	if at, err := time.Parse(time.RFC3339, body.Signature.SignedAt); err != nil || time.Since(at) > 10*time.Minute || time.Until(at) > time.Minute {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "signature_expired", "detail": "sign the ask again"})
		return
	}
	a, err := h.Store.MerchantAsk(r.Context(), id.Tenant, r.PathValue("ask"))
	switch {
	case errors.Is(err, purchase.ErrNoAsk):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such ask pending"})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "read the ask failed"})
		return
	}
	if !verifySignature(id.ApprovalKey, []byte(purchase.AllowLine(id.Tenant, a)+"\n"+body.Signature.SignedAt), body.Signature.Value) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "signature_invalid"})
		return
	}
	switch err := h.Store.AllowMerchant(r.Context(), id.Tenant, a.ID, id.Subject); {
	case errors.Is(err, purchase.ErrNoAsk):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such ask pending"})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "allowing it failed"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"allowed": a.ID})
}
