package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/purchase"
)

// A decided case's execution (Thune, planque-pay), as the gateway drives it
// after the pay is approved: it leases the case under the pay's own call,
// records the card planque issued for it, reads the purchase argument KIFF
// built (purchase.PayArg) for the pay that carries it, records the
// assignment planque-pay answered, and reports what it pulled from planque
// on the grant's relay, which KIFF judges against Stripe's money. Every
// route is bound to the holder: the pay's call, whose id names its case
// (purchase.CaseIDFor), so no call executes another's case.

// PurchaseExecStore is the purchase store as an execution uses it.
type PurchaseExecStore interface {
	Lease(ctx context.Context, tenant, caseID string, version int, holder string) (purchase.Row, bool, error)
	AttachCard(ctx context.Context, tenant, caseID string, version int, card string) error
	Pay(ctx context.Context, tenant, caseID string, version int) (purchase.Row, json.RawMessage, error)
	Submitted(ctx context.Context, tenant, caseID string, version int, holder, grant, assignment string) error
	SubmissionsOf(ctx context.Context, tenant string, limit int) ([]purchase.Submission, error)
	Submission(ctx context.Context, tenant, caseID string, version int, holder, assignment string) (purchase.Submission, error)
}

// PurchaseSettler judges a pulled pay (purchase.Reconciler).
type PurchaseSettler interface {
	Settle(ctx context.Context, sub purchase.Submission, pulled purchase.Pulled) (purchase.Verdict, error)
}

// PurchaseExec serves the execution routes.
type PurchaseExec struct {
	Store  PurchaseExecStore
	Settle PurchaseSettler
	Now    func() time.Time
}

// Register attaches the routes.
func (h *PurchaseExec) Register(authed *http.ServeMux) {
	authed.HandleFunc("POST /v1/purchases/{case_id}/lease", h.lease)
	authed.HandleFunc("POST /v1/purchases/{case_id}/card", h.card)
	authed.HandleFunc("POST /v1/purchases/{case_id}/pay", h.pay)
	authed.HandleFunc("POST /v1/purchases/{case_id}/submitted", h.submitted)
	authed.HandleFunc("POST /v1/purchases/{case_id}/pulled", h.pulled)
	authed.HandleFunc("GET /v1/purchases/submitted", h.submissions)
}

func (h *PurchaseExec) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

type execBody struct {
	Version    int    `json:"version"`
	Holder     string `json:"holder"`
	CardID     string `json:"card_id,omitempty"`
	Grant      string `json:"grant,omitempty"`
	Assignment string `json:"assignment,omitempty"`
	Outcome    string `json:"outcome,omitempty"`
	Last4      string `json:"last4,omitempty"`
	OrderRef   string `json:"order_ref,omitempty"`
}

// begin reads the caller (a runtime's key on the account) and the body, and
// checks the holder is the pay whose case this is.
func (h *PurchaseExec) begin(w http.ResponseWriter, r *http.Request) (string, string, execBody, bool) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || strings.TrimSpace(id.Tenant) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a key is required"})
		return "", "", execBody{}, false
	}
	var b execBody
	if strictDecode(execBodyOf(w, r, 4<<10), &b) != nil || b.Version <= 0 || b.Holder == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body names the case version and its holder, the pay's call"})
		return "", "", execBody{}, false
	}
	caseID := r.PathValue("case_id")
	if purchase.CaseIDFor(id.Tenant, b.Holder) != caseID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "the holder is the pay that opened this case, and only it"})
		return "", "", execBody{}, false
	}
	return id.Tenant, caseID, b, true
}

func execBodyOf(w http.ResponseWriter, r *http.Request, max int64) []byte {
	var raw json.RawMessage
	if json.NewDecoder(http.MaxBytesReader(w, r.Body, max)).Decode(&raw) != nil {
		return nil
	}
	return raw
}

// lease takes the case's one execution for its pay, or answers that the pay
// already holds it (a retry); any other state is a 409.
func (h *PurchaseExec) lease(w http.ResponseWriter, r *http.Request) {
	tenant, caseID, b, ok := h.begin(w, r)
	if !ok {
		return
	}
	row, taken, err := h.Store.Lease(r.Context(), tenant, caseID, b.Version, b.Holder)
	switch {
	case errors.Is(err, purchase.ErrNoCase):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such case version"})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the case couldn't be leased"})
	case taken || (row.State == purchase.StateExecuting && row.LeaseHolder == b.Holder):
		// The card's arguments, exactly as KIFF signs issue_card for this
		// case (purchase.AllowsCard), so the gateway asks for nothing else.
		args, err := purchase.CardArgs(row, h.now())
		if err != nil {
			writeJSON(w, http.StatusConflict, map[string]string{"error": "the case's time is up", "state": row.State})
			return
		}
		writeJSON(w, http.StatusOK, map[string]any{"state": row.State, "valid_until": row.ValidUntil.UTC(), "card_args": args})
	default:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "the case isn't approved for this pay now", "state": row.State})
	}
}

// card records the card planque issued for the case, while its pay holds it.
func (h *PurchaseExec) card(w http.ResponseWriter, r *http.Request) {
	tenant, caseID, b, ok := h.begin(w, r)
	if !ok {
		return
	}
	row, _, err := h.Store.Pay(r.Context(), tenant, caseID, b.Version)
	if err != nil || row.State != purchase.StateExecuting || row.LeaseHolder != b.Holder || !strings.HasPrefix(b.CardID, "ic_") {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "a card is recorded for a case its pay is executing, once"})
		return
	}
	if err := h.Store.AttachCard(r.Context(), tenant, caseID, b.Version, b.CardID); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "a card is recorded for a case its pay is executing, once"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pay answers the purchase argument for the case's pay: KIFF's own, built
// from the case.
func (h *PurchaseExec) pay(w http.ResponseWriter, r *http.Request) {
	tenant, caseID, b, ok := h.begin(w, r)
	if !ok {
		return
	}
	row, checkout, err := h.Store.Pay(r.Context(), tenant, caseID, b.Version)
	if err != nil || row.LeaseHolder != b.Holder {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no pay for this case now"})
		return
	}
	p, err := purchase.PayArg(row, checkout, h.now())
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no pay for this case now"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"purchase": p})
}

// submitted records the assignment planque-pay answered for the case's pay.
func (h *PurchaseExec) submitted(w http.ResponseWriter, r *http.Request) {
	tenant, caseID, b, ok := h.begin(w, r)
	if !ok {
		return
	}
	if err := h.Store.Submitted(r.Context(), tenant, caseID, b.Version, b.Holder, b.Grant, b.Assignment); err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "a pay is submitted once, by its holder, while it executes"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// pulled takes what the gateway pulled from planque for a submission and
// settles it: the verdict, judged against Stripe's money.
func (h *PurchaseExec) pulled(w http.ResponseWriter, r *http.Request) {
	tenant, caseID, b, ok := h.begin(w, r)
	if !ok {
		return
	}
	switch b.Outcome {
	case "submitted", "not_started", "ordered", "not_ordered", "issuer_check", "unknown", "":
	default:
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the outcome is one planque answers"})
		return
	}
	sub, err := h.Store.Submission(r.Context(), tenant, caseID, b.Version, b.Holder, b.Assignment)
	if err != nil {
		writeJSON(w, http.StatusConflict, map[string]string{"error": "no submitted pay by this holder and assignment"})
		return
	}
	v, err := h.Settle.Settle(r.Context(), sub, purchase.Pulled{Outcome: b.Outcome, Last4: b.Last4, OrderRef: b.OrderRef})
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the pay couldn't be settled"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]string{"verdict": string(v)})
}

// submissions lists the account's submitted pays, for the gateway's pull.
func (h *PurchaseExec) submissions(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || strings.TrimSpace(id.Tenant) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a key is required"})
		return
	}
	limit := 50
	if n, err := strconv.Atoi(r.URL.Query().Get("limit")); err == nil && n > 0 && n <= 100 {
		limit = n
	}
	subs, err := h.Store.SubmissionsOf(r.Context(), id.Tenant, limit)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the submitted pays couldn't be read"})
		return
	}
	out := make([]map[string]any, 0, len(subs))
	for _, s := range subs {
		out = append(out, map[string]any{"case_id": s.CaseID, "version": s.Version, "holder": s.Holder, "grant": s.Grant,
			"assignment": s.Assignment, "submitted_at": s.SubmittedAt.UTC()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"submitted": out})
}
