package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// Money taken for a purchase that was over with nothing bought is said where the purchase is, and on the account, where it's its
// person's to read whatever device they open. It paused the Card's buying by itself, and only they end that, by signing.

// chargeShop is who took the money, as a line names them.
func chargeShop(name string, w words.LateCharge) string {
	if shop := words.Named(name, maxShopName); shop != "" {
		return shop
	}
	return w.Shop
}

// lateCharge is the sentence of money taken after a purchase was over, and the shop as it names it.
func lateCharge(lang string, c tooloutcome.Charge) (said, shop string) {
	w, in := words.LateChargeFor(words.Lang(lang))
	shop = chargeShop(c.Shop, w)
	return w.Said(w.Line, cardwords.MoneyAll(c.Amount, c.Currency, c.Scale, words.Of(in)), shop), shop
}

// withLateCharge has the line of a call that ended with nothing bought say what was taken all the same, in place of what it said.
func withLateCharge(row *proposals.CallRow, lang string) {
	if o := row.ToolOutcome; o != nil && o.Charged != nil {
		row.Detail, _ = lateCharge(lang, *o.Charged)
	}
}

// chargeWords are a charge's lines on the account.
type chargeWords struct {
	Title  string `json:"title"`
	Line   string `json:"line"`
	Paused string `json:"paused"`
	Ask    string `json:"ask"`
	Resume string `json:"resume"`
}

// chargeView is one charge as its person reads it: the facts, and KIFF's words for them.
type chargeView struct {
	purchase.CardException
	Scale int         `json:"scale"`
	Words chargeWords `json:"words"`
}

func chargeViewOf(x purchase.CardException, lang string) chargeView {
	w, in := words.LateChargeFor(words.Lang(lang))
	x.Currency, x.MerchantCurrency = strings.ToUpper(x.Currency), strings.ToUpper(x.MerchantCurrency)
	scale := max(purchase.Exponent(x.Currency), 0)
	amount := cardwords.MoneyAll(x.Amount, x.Currency, scale, words.Of(in))
	shop := chargeShop(x.Merchant, w)
	say := func(line string) string { return w.Said(line, amount, shop) }
	title, line, paused, resume := w.Title, w.Line, w.Paused, w.Resume
	if x.Code == purchase.CaptureNoCase {
		title, line, paused, resume = w.NoPurchase, w.NoPurchase, w.PausedAll, w.ResumeAll
	}
	return chargeView{CardException: x, Scale: scale, Words: chargeWords{Title: say(title), Line: say(line), Paused: paused, Ask: w.AskOf(words.Named(x.Merchant, maxShopName)), Resume: resume}}
}

// chargeResumes ends the pause that charges put on buying.
type chargeResumes interface {
	ResumeSeen(ctx context.Context, tenant, card string, seen []string) error
}

// WithMandatesChargeResumes lets a person end such a pause. Without it the route answers 404.
func WithMandatesChargeResumes(s chargeResumes) MandatesOption {
	return func(h *MandatesHandler) { h.chargeResumes = s }
}

// resumeBuying has a Card (or, with "*", every one of the account's) buy by itself again after a charge paused it: for who may
// change that Card, by the approval key's signature, and for the charges they were shown. One that came since keeps the pause.
func (h *MandatesHandler) resumeBuying(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	var b struct {
		Card       string   `json:"card"`
		Exceptions []string `json:"exceptions"`
	}
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&b) != nil || b.Card == "" || len(b.Exceptions) > 200 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body names the card, and the charges that were read"})
		return
	}
	switch {
	case h.chargeResumes == nil:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
		return
	case !isMandateManagement(id):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "what a Card buys by itself is its owner's to let go on"})
		return
	case b.Card == purchase.AllCards && id.MemberRole == membership.RoleEditor:
		// Editors change their own tafs' Cards, as mayChangeCard holds for one.
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "every Card's buying is for who manages the account to let go on"})
		return
	case b.Card != purchase.AllCards && !h.mayChangeCard(w, r, id, tenantID, b.Card):
		return
	case !criticallySigned(r):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "critical_key_required", "detail": "buying goes on again by the approval key's signature"})
		return
	}
	switch err := h.chargeResumes.ResumeSeen(r.Context(), tenantID, b.Card, b.Exceptions); {
	case errors.Is(err, purchase.ErrNotPaused):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no charge paused that Card's buying"})
	case errors.Is(err, purchase.ErrUnseen):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "charge_unseen", "detail": "another charge came since: read it first"})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "buying wasn't let go on: try again"})
	default:
		writeJSON(w, http.StatusOK, map[string]any{"card": b.Card, "resumed": true})
	}
}
