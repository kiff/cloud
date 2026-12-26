package handlers

import (
	"context"
	"log/slog"
	"net/http"
	"regexp"
	"strings"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/proposals"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/words"
)

// PayReader reads one pay as its own taf's runtime may (purchase.PostgresPayOutcomes).
type PayReader interface {
	Pay(ctx context.Context, tenantID, proposalID string) (purchase.PayStatus, error)
}

// payTool is a browser's pay as the gateway names it: browse_pay, alone or with
// its grant's four-letter mark (profile.browserPayOp).
var payTool = regexp.MustCompile(`^browse_pay(_[a-z0-9]{4})?$`)

// payResponse is GET /v1/me/pays/{proposal}. It holds nothing the call
// carried: only how it ended, whether the owner was asked, for a done pay
// whether the money is captured or only authorized, with the sum and the shop,
// and for a pay not bought the step it ended at, when planque named one on the
// list.
type payResponse struct {
	Proposal string `json:"proposal"`
	Status   string `json:"status"`
	Asked    bool   `json:"asked"`
	Money    string `json:"money,omitempty"`
	// Paid stands beside a money, and only whole (purchase.PayStatus.Paid).
	Paid *payPaid `json:"paid,omitempty"`
	// Ended is, for a pay its case ended not bought, the step it ended at
	// (purchase.PayStatus.Ended): a step's name from a fixed list, or absent.
	Ended string `json:"ended,omitempty"`
	// Charged is what was taken all the same for a pay that ended with nothing bought, and ChargedWords says it whole, in the
	// reader's language. Where they stand, nothing says that nothing was paid.
	Charged      *payPaid `json:"charged,omitempty"`
	ChargedWords string   `json:"charged_words,omitempty"`
}

// maxShopName is as much of a shop's name as is said, in characters.
const maxShopName = 60

// payPaid is how much went, in the currency's smallest unit with how many
// decimals that has (250 and 2 for 2.50), by the card's own events, and at
// which shop, by the name its order was drawn with. That came from the shop's
// page, so it goes as a name and no more (words.Named): it's shown, and
// nothing is decided by it.
type payPaid struct {
	Amount   int64  `json:"amount"`
	Scale    int    `json:"scale"`
	Currency string `json:"currency"`
	Shop     string `json:"shop"`
}

// errNoPay is the one answer for a pay the key can't read: none by that id,
// another agent's, another account's, a call that isn't a pay, or one KIFF
// didn't allow. They read the same, so the answer says nothing of which.
const errNoPay = "no such pay"

// pay handles GET /v1/me/pays/{proposal}: a taf's runtime, with the taf's own
// key, reads how one of its pays ended, so tafs cloud can tell the taf and its
// owner once the outcome is in.
// It reads only: nothing is sent, retried or settled by asking.
func (h *ControlsHandler) pay(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || strings.TrimSpace(id.Tenant) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a key is required"})
		return
	}
	// The route policy lets only an agent's key here; the handler holds to it too.
	if id.AgentID == "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only an agent's key reads its own pays"})
		return
	}
	proposal := r.PathValue("proposal")
	if proposal == "" || len(proposal) > 200 || strings.TrimSpace(proposal) != proposal {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": errNoPay})
		return
	}
	calls, ok := h.reader.(proposals.CallsReader)
	pays, ok2 := h.outcomes.(PayReader)
	if !ok || !ok2 || h.reader == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "pays unavailable"})
		return
	}
	page, err := calls.ListCalls(r.Context(), id.Tenant, proposals.CallQuery{Actor: id.AgentID, Proposal: proposal, Show: proposals.CallsAll, Limit: 1})
	if err != nil {
		h.logger.ErrorContext(r.Context(), "pay: call unreadable", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the pay couldn't be read; try again"})
		return
	}
	if len(page.Calls) != 1 {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": errNoPay})
		return
	}
	row := page.Calls[0]
	if row.ProposalID != proposal || row.ActorID != id.AgentID || row.Outcome != "allowed" || !payTool.MatchString(row.ActionName) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": errNoPay})
		return
	}
	st, err := pays.Pay(r.Context(), id.Tenant, proposal)
	if err != nil {
		// Never "sending" and never settled: the caller reads again later.
		h.logger.ErrorContext(r.Context(), "pay: outcome unreadable", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the pay couldn't be read; try again"})
		return
	}
	out := payResponse{Proposal: proposal, Status: string(st.Status), Asked: st.Asked, Money: st.Money, Ended: st.Ended}
	if p := st.Paid; p != nil {
		if shop := words.Named(p.Shop, maxShopName); shop != "" {
			out.Paid = &payPaid{Amount: p.Total, Scale: purchase.Exponent(p.Currency), Currency: p.Currency, Shop: shop}
		}
	}
	if c := st.Charged; c != nil {
		said, shop := lateCharge(replyLanguage(r), *c)
		out.Charged, out.ChargedWords = &payPaid{Amount: c.Amount, Scale: c.Scale, Currency: c.Currency, Shop: shop}, said
	}
	writeJSON(w, http.StatusOK, out)
}
