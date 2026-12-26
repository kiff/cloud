package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"log/slog"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/contract"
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
	// UnsettledBefore is another pay for the same things at the same shop that's under way or has no known end, or nil.
	UnsettledBefore(ctx context.Context, c purchase.Case) (*purchase.Unsettled, error)
	AttachCard(ctx context.Context, tenant, caseID string, version int, card string) error
	Pay(ctx context.Context, tenant, caseID string, version int) (purchase.Row, json.RawMessage, error)
	Submitted(ctx context.Context, tenant, caseID string, version int, holder, grant, assignment string) error
	SubmissionsOf(ctx context.Context, tenant string, limit int) ([]purchase.Submission, error)
	PageOf(ctx context.Context, tenant, caseID string, version int) (purchase.PayPage, error)
	OwnerApproval(ctx context.Context, tenant, caseID string, version int) (string, error)
	CardDecided(ctx context.Context, tenant, caseID string, version int) (bool, error)
	// StillExecuting is whether the case still executes under holder, read once anything that ends it has.
	StillExecuting(ctx context.Context, tenant, caseID string, version int, holder string) (bool, error)
	KeepMinted(ctx context.Context, tenant, op, token string, expires time.Time) error
	Minted(ctx context.Context, tenant, op string) (string, error)
	Submission(ctx context.Context, tenant, caseID string, version int, holder, assignment string) (purchase.Submission, error)
	// PayRefused keeps why the connection server refused the case's pay with nothing sent.
	PayRefused(ctx context.Context, tenant, caseID string, version int, holder, digest, code string) error
}

// PurchaseSettler judges a pulled pay (purchase.Reconciler).
type PurchaseSettler interface {
	Settle(ctx context.Context, sub purchase.Submission, pulled purchase.Pulled) (purchase.Verdict, error)
}

// PurchasePermits mints a case's card and pay permits: permit.Issuer, whose
// store binds each operation once and marks its one permit atomically.
type PurchasePermits interface {
	Bind(ctx context.Context, tenantID, op string, b permit.Binding) (permit.Binding, bool, error)
	Mint(ctx context.Context, tenantID, sub, op, card, act, run, approval string, b permit.Binding) (string, bool, error)
}

// PurchaseExec serves the execution routes. The case's decision is the
// authority for its card and its pay: KIFF mints their permits from the case
// alone, once each, only for a case the owner approved, or one its Card
// decided and still would (ByCard), never on a second decide.
type PurchaseExec struct {
	Store   PurchaseExecStore
	Settle  PurchaseSettler
	Permits PurchasePermits
	Logger  *slog.Logger
	Now     func() time.Time
	// Tenants are the accounts purchases are on for (purchase.Scope); any other account's call finds no case route.
	Tenants purchase.Tenants
	// Paused says purchases are switched off (a kill switch, or the
	// switches unread): no case's card or pay permit is minted while it
	// says so. Nil: never paused.
	Paused func(context.Context) bool
	// ByCard is nil for a case its Card decided while that Card stands as it
	// was (purchase.CardStands). Nil itself: only what the owner approved is
	// executed.
	ByCard func(context.Context, purchase.Row) error
	// Verify is whether sig is the connection server's signature over block under label. Nil: its published key's.
	Verify func(label string, block json.RawMessage, sig string) bool
}

// authority is on whose word a case is paid: the hold its owner approved,
// or its Card (byCard). why otherwise. Asked again at each step.
func (h *PurchaseExec) authority(ctx context.Context, tenant string, row purchase.Row) (approval string, byCard bool, why string) {
	const none = "the owner didn't approve this case"
	approval, err := h.Store.OwnerApproval(ctx, tenant, row.Case.CaseID, row.Case.Version)
	if err != nil {
		return "", false, none
	}
	if approval != "" {
		return approval, false, ""
	}
	if h.ByCard == nil {
		return "", false, none
	}
	if by, err := h.Store.CardDecided(ctx, tenant, row.Case.CaseID, row.Case.Version); err != nil || !by {
		return "", false, none
	}
	if err := h.ByCard(ctx, row); err != nil {
		return "", false, err.Error()
	}
	return "", true, ""
}

// Register attaches the routes.
func (h *PurchaseExec) Register(authed *http.ServeMux) {
	authed.HandleFunc("POST /v1/purchases/{case_id}/lease", h.lease)
	authed.HandleFunc("POST /v1/purchases/{case_id}/card", h.card)
	authed.HandleFunc("POST /v1/purchases/{case_id}/card-permit", h.cardPermit)
	authed.HandleFunc("POST /v1/purchases/{case_id}/pay", h.pay)
	authed.HandleFunc("POST /v1/purchases/{case_id}/submitted", h.submitted)
	authed.HandleFunc("POST /v1/purchases/{case_id}/pulled", h.pulled)
	authed.HandleFunc("POST /v1/purchases/{case_id}/refused", h.refused)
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
	// Ended is the step a not_ordered pay ended at (contract.PayEndedStep).
	Ended string `json:"ended,omitempty"`
	// Refusal is the connection server's signed word on a pay it refused, {block, sig} (contract.PayRefused).
	Refusal json.RawMessage `json:"refusal,omitempty"`
}

// begin reads the caller (a runtime's key on the account) and the body, and
// checks the holder is the pay whose case this is.
func (h *PurchaseExec) begin(w http.ResponseWriter, r *http.Request) (string, string, execBody, bool) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || strings.TrimSpace(id.Tenant) == "" {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "a key is required"})
		return "", "", execBody{}, false
	}
	if !h.Tenants.Allows(id.Tenant) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "not found"})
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
	// Every route is the case's own agent's: no other agent of the account
	// leases, records, submits or settles it.
	row, _, err := h.Store.Pay(r.Context(), id.Tenant, caseID, b.Version)
	if err != nil || id.AgentID == "" || row.Case.Agent != id.AgentID {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only the case's own agent's key"})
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

// sameUnsettled is why a purchase isn't paid beside one of the same things that may have been made.
const sameUnsettled = "another purchase of the same things at this shop is under way or has no known end"

// lease takes the case's one execution for its pay, or answers that the pay
// already holds it (a retry); any other state is a 409.
func (h *PurchaseExec) lease(w http.ResponseWriter, r *http.Request) {
	tenant, caseID, b, ok := h.begin(w, r)
	if !ok {
		return
	}
	// Only a case the owner approved, or its Card decided and still would, is
	// executed here: any other is never leased, so it ends unused in its
	// time, never as "Did this happen?".
	decided, _, err := h.Store.Pay(r.Context(), tenant, caseID, b.Version)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the case couldn't be read"})
		return
	}
	if _, _, why := h.authority(r.Context(), tenant, decided); why != "" {
		h.refuse(r, caseID, why, http.StatusConflict)
		writeJSON(w, http.StatusConflict, map[string]string{"error": why + ": it isn't executed here"})
		return
	}
	row, taken, err := h.Store.Lease(r.Context(), tenant, caseID, b.Version, b.Holder)
	switch {
	case errors.Is(err, purchase.ErrNoCase):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such case version"})
	case errors.Is(err, purchase.ErrUnsettled):
		h.refuse(r, caseID, sameUnsettled, http.StatusConflict)
		writeJSON(w, http.StatusConflict, map[string]string{"error": sameUnsettled + ": it isn't executed here", "state": row.State})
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

// refuse logs why a mint was refused, and answers it.
func (h *PurchaseExec) refuse(r *http.Request, caseID, why string, status int) {
	if h.Logger != nil {
		h.Logger.WarnContext(r.Context(), "purchases: permit refused", slog.String("case", caseID), slog.String("why", why))
	}
}

// mintable is the case version, on whose word it's paid (authority), and why
// not: a case its holder's own agent executes, within its time. The request
// it answers mints under that word.
func (h *PurchaseExec) mintable(r *http.Request, tenant, caseID string, b execBody) (purchase.Row, json.RawMessage, string, *http.Request, string) {
	if h.Permits == nil {
		return purchase.Row{}, nil, "", r, "this KIFF mints no purchase permits"
	}
	if h.Paused != nil && h.Paused(r.Context()) {
		return purchase.Row{}, nil, "", r, "purchases are paused right now; nothing is minted"
	}
	row, checkout, err := h.Store.Pay(r.Context(), tenant, caseID, b.Version)
	switch {
	case err != nil:
		return purchase.Row{}, nil, "", r, "no such case version"
	case row.State != purchase.StateExecuting || row.LeaseHolder != b.Holder:
		return purchase.Row{}, nil, "", r, "the case isn't executing under this pay"
	case !h.now().Before(row.ValidUntil):
		return purchase.Row{}, nil, "", r, "the case's time is up"
	}
	if id, _ := auth.IdentityFrom(r.Context()); id.AgentID == "" || id.AgentID != row.Case.Agent {
		return purchase.Row{}, nil, "", r, "only the case's own agent's key"
	}
	approval, byCard, why := h.authority(r.Context(), tenant, row)
	if why != "" {
		return purchase.Row{}, nil, "", r, why + ": nothing is minted"
	}
	// The lease lets one through at a time; asked again before its card and before its pay, as whose word it's on is.
	if u, err := h.Store.UnsettledBefore(r.Context(), row.Case); err != nil {
		return purchase.Row{}, nil, "", r, "earlier purchases couldn't be read; nothing is minted"
	} else if u != nil {
		return purchase.Row{}, nil, "", r, sameUnsettled + ": nothing is minted"
	}
	if byCard {
		r = r.WithContext(permit.WithDecidedByCard(r.Context()))
	}
	return row, checkout, approval, r, ""
}

// mint binds op to b once and mints its one permit; "" with why otherwise.
func (h *PurchaseExec) mint(r *http.Request, tenant string, row purchase.Row, op, approval string, b permit.Binding) (string, string) {
	got, _, err := h.Permits.Bind(r.Context(), tenant, op, b)
	if err != nil {
		return "", "the permit couldn't be bound"
	}
	if !got.Same(b) {
		return "", "this operation is bound to another call"
	}
	tok, minted, err := h.Permits.Mint(permit.WithDoes(r.Context(), contract.DoesChange), tenant, row.Case.Agent, op, row.Case.Card.ID, "", "", approval, b)
	if err != nil {
		return "", "the permit couldn't be minted"
	}
	if minted {
		// Kept for its life, so the same holder asking again gets this one
		// back: whoever asks first, the case's one permit still reaches it.
		if err := h.Store.KeepMinted(r.Context(), tenant, op, tok, h.now().Add(permit.DefaultLifetime)); err != nil {
			return "", "the permit couldn't be kept"
		}
		return tok, ""
	}
	// Minted already: the same permit while it's good, never a second. The
	// first mint may still be keeping it, so look a few times.
	for i := 0; i < 10; i++ {
		if kept, err := h.Store.Minted(r.Context(), tenant, op); err == nil && kept != "" {
			return kept, ""
		}
		time.Sleep(50 * time.Millisecond)
	}
	return "", "this operation's one permit was already issued and has expired"
}

// cardPermit mints KIFF's issue_card permit for exactly the case's card
// arguments, to planque's card audience, once.
func (h *PurchaseExec) cardPermit(w http.ResponseWriter, r *http.Request) {
	tenant, caseID, b, ok := h.begin(w, r)
	if !ok {
		return
	}
	row, _, approval, r, why := h.mintable(r, tenant, caseID, b)
	var args json.RawMessage
	var audience string
	if why == "" {
		var err error
		if args, err = purchase.CardArgs(row, h.now()); err != nil {
			why = "no card for this case now"
		} else if page, err := h.Store.PageOf(r.Context(), tenant, caseID, b.Version); err != nil || purchase.CardsAudience(page.Audience) == "" {
			why = "the case's relay wasn't kept"
		} else {
			audience = purchase.CardsAudience(page.Audience)
		}
	}
	var tok string
	if why == "" {
		sum, err := permit.ArgsSHA256(args)
		if err != nil {
			why = "the card's arguments can't be signed"
		} else {
			tok, why = h.mint(r, tenant, row, purchase.CardOp(b.Holder), approval, permit.Binding{Tool: purchase.ToolIssueCard, ArgsSHA256: sum, Audience: audience})
		}
	}
	if why != "" {
		h.refuse(r, caseID, why, http.StatusConflict)
		writeJSON(w, http.StatusConflict, map[string]string{"error": why})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"arguments": args, "permit": tok})
}

// pay mints KIFF's permit for the case's executing pay, whole from the case:
// {url, ref, planque_op, purchase} with the card KIFF recorded, to the relay
// the case's checkout came through, once, and answers it with the arguments.
func (h *PurchaseExec) pay(w http.ResponseWriter, r *http.Request) {
	tenant, caseID, b, ok := h.begin(w, r)
	if !ok {
		return
	}
	row, checkout, approval, r, why := h.mintable(r, tenant, caseID, b)
	var args json.RawMessage
	var page purchase.PayPage
	if why == "" {
		var err error
		if page, err = h.Store.PageOf(r.Context(), tenant, caseID, b.Version); err != nil {
			why = "the case's page wasn't kept"
		} else if args, err = purchase.PayCall(row, checkout, page, h.now()); err != nil {
			why = "no pay for this case now: its card comes first"
		}
	}
	var tok string
	if why == "" {
		sum, err := permit.ArgsSHA256(args)
		if err != nil {
			why = "the pay's arguments can't be signed"
		} else {
			// The pay's permit signs the amount the owner approved, as the
			// case holds it, for planque to pay only that: the page's total
			// is checked against these pins, never against planque's own
			// latest read, and a permit without them pays nothing.
			pins, perr := permit.CanonicalPins(casePins(row))
			if perr != nil {
				why = "the pay's amount can't be signed"
			} else {
				r = r.WithContext(settledPaysInto(r.Context(), h.Store, h.Logger, tenant))
				tok, why = h.mint(r, tenant, row, purchase.PayOp(b.Holder), approval, permit.Binding{Tool: page.PayTool(), ArgsSHA256: sum, Audience: page.Audience, Pins: pins})
				// Marked, and not out yet: a case that ended meanwhile, as one whose pay never went (Store.EndUnsent), is never paid.
				if why == "" {
					if still, err := h.Store.StillExecuting(r.Context(), tenant, caseID, b.Version, b.Holder); err != nil || !still {
						tok, why = "", "the case ended before its pay"
					}
				}
			}
		}
	}
	if why != "" {
		h.refuse(r, caseID, why, http.StatusConflict)
		writeJSON(w, http.StatusConflict, map[string]string{"error": why})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"arguments": args, "permit": tok})
}

// casePins are the amount pins of r's pay: its case's total in minor units,
// as a decimal string, and its currency (planque's checkout_total_minor and
// checkout_currency).
func casePins(r purchase.Row) []permit.Pin {
	return []permit.Pin{
		{Path: pinCheckoutTotal, Value: strconv.FormatInt(r.Case.Price.Total, 10)},
		{Path: pinCheckoutCurrency, Value: r.Case.Currency},
	}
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

// refused keeps the connection server's word that it refused the case's pay with nothing sent. The word is its signature's:
// whoever brings it, a taf's own key included, can say nothing that the connection server didn't.
func (h *PurchaseExec) refused(w http.ResponseWriter, r *http.Request) {
	tenant, caseID, b, ok := h.begin(w, r)
	if !ok {
		return
	}
	verify := h.Verify
	if verify == nil {
		verify = verifyPlanqueCheckout
	}
	said, why := payRefusedOf(b.Refusal, verify)
	if why == "" {
		if _, nothing := said.NothingLeft(); !nothing {
			why = "it doesn't say that nothing left"
		} else if said.Tenant != tenant || said.Case != caseID || said.Version != b.Version || said.Holder != b.Holder {
			why = "it's another pay's"
		}
	}
	if why != "" {
		h.refuse(r, caseID, why, http.StatusBadRequest)
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": why})
		return
	}
	switch err := h.Store.PayRefused(r.Context(), tenant, caseID, b.Version, b.Holder, said.Digest, said.Code); {
	case errors.Is(err, purchase.ErrNotExecuting):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "a pay is refused by its holder's own case, while it executes and before it's handed over"})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the refusal couldn't be kept"})
	default:
		w.WriteHeader(http.StatusNoContent)
	}
}

// payRefusedOf reads a signed refusal, {block, sig}: the signature first, under its own label, then its fields, each once.
func payRefusedOf(raw json.RawMessage, verify func(string, json.RawMessage, string) bool) (contract.PayRefused, string) {
	var s signedBrowserBlock
	var said contract.PayRefused
	switch {
	case len(raw) == 0 || len(raw) > maxBrowserBlock || !plainKeys(raw) || strictDecode(raw, &s) != nil || len(s.Block) == 0 || s.Sig == "":
		return said, "a refusal travels as {block, sig}"
	case !verify(contract.PayRefusedLabel, s.Block, s.Sig):
		return said, "the refusal isn't signed by the connection server"
	case !plainKeys(s.Block) || strictDecode(s.Block, &said) != nil:
		return contract.PayRefused{}, "the refusal doesn't read"
	}
	return said, ""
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
	// A step off contract's list is dropped, never kept or refused: the pull
	// still settles, with the generic "not bought".
	ended := purchase.PulledEnded(b.Outcome, b.Ended)
	if b.Ended != "" && ended == "" && h.Logger != nil {
		h.Logger.WarnContext(r.Context(), "purchase: a pull's ended isn't a step on the list, dropped",
			slog.String("case", caseID), slog.String("outcome", b.Outcome), slog.String("ended", ":x"))
	}
	v, err := h.Settle.Settle(r.Context(), sub, purchase.Pulled{Outcome: b.Outcome, Last4: b.Last4, OrderRef: b.OrderRef, Ended: ended})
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
	if id.AgentID == "" {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "only an agent's key lists its own submitted pays"})
		return
	}
	subs, err := h.Store.SubmissionsOf(r.Context(), id.Tenant, limit)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the submitted pays couldn't be read"})
		return
	}
	out := make([]map[string]any, 0, len(subs))
	for _, s := range subs {
		// Only the caller's own agent's cases.
		if s.Agent != id.AgentID {
			continue
		}
		out = append(out, map[string]any{"case_id": s.CaseID, "version": s.Version, "holder": s.Holder, "grant": s.Grant,
			"assignment": s.Assignment, "submitted_at": s.SubmittedAt.UTC()})
	}
	writeJSON(w, http.StatusOK, map[string]any{"submitted": out})
}
