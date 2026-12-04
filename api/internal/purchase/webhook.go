package purchase

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"
)

// SignatureTolerance is how old a signed webhook may be.
const SignatureTolerance = 5 * time.Minute

// AnswerWithin is how long KIFF takes, at most, to answer a live
// authorization: well inside the issuer's 2 seconds, after which the issuer
// decides by its own fallback instead. Anything KIFF can't finish within it
// (a slow or unreachable database, a case row another transaction holds)
// is answered as a decline.
const AnswerWithin = 1500 * time.Millisecond

// DefaultStripeVersion is the Stripe-Version KIFF's answers carry when the
// deployment names none. Stripe requires the header on an authorization's
// answer, and one without it is a webhook error, decided by the account's
// fallback, not by KIFF.
const DefaultStripeVersion = "2025-03-31.basil"

// Webhook answers the issuer's live authorization requests (Stripe
// Issuing's issuing_authorization.request, answered in the response body).
// It verifies the issuer's signature and timestamp, refuses a replayed
// event, and declines on anything it can't read or check. It logs the case
// and the answer, never a card number.
type Webhook struct {
	Store *Store
	// Secret signs the live authorization endpoint (set in the issuer's
	// Issuing settings): it reads issuing_authorization.request only.
	// EventsSecret signs the endpoint the issuer's other events go to: it
	// reads issuing_authorization.created and .updated and
	// issuing_transaction.created only. Each may list several,
	// comma-separated, for a rotation.
	Secret       string
	EventsSecret string
	Logger       *slog.Logger
	Now          func() time.Time
	// StripeVersion is the Stripe-Version every answer carries:
	// DefaultStripeVersion when empty.
	StripeVersion string
	// Within is the answer's deadline: AnswerWithin when zero.
	Within time.Duration
}

type stripeEvent struct {
	ID      string `json:"id"`
	Type    string `json:"type"`
	Account string `json:"account"`
	Data    struct {
		Object struct {
			ID   string `json:"id"`
			Card struct {
				ID string `json:"id"`
			} `json:"card"`
			PendingRequest *struct {
				Amount   int64  `json:"amount"`
				Currency string `json:"currency"`
			} `json:"pending_request"`
			MerchantData struct {
				Name         string `json:"name"`
				NetworkID    string `json:"network_id"`
				Country      string `json:"country"`
				Category     string `json:"category"`
				CategoryCode string `json:"category_code"`
				City         string `json:"city"`
				PostalCode   string `json:"postal_code"`
				URL          string `json:"url"`
			} `json:"merchant_data"`
			NetworkData *struct {
				AcquiringInstitutionID string `json:"acquiring_institution_id"`
			} `json:"network_data"`
			RequestHistory   []json.RawMessage `json:"request_history"`
			VerificationData struct {
				ThreeDSecure *struct {
					Result string `json:"result"`
				} `json:"three_d_secure"`
			} `json:"verification_data"`
		} `json:"object"`
	} `json:"data"`
}

// signedBy says which of the endpoints' secrets sign the request: the live
// authorization endpoint's, the events endpoint's, both (one secret set for
// both), or neither.
func (h *Webhook) signedBy(header string, body []byte) (live, events bool) {
	return anySigns(h.Secret, header, body, h.now()), anySigns(h.EventsSecret, header, body, h.now())
}

// anySigns says one of secrets (comma-separated) signs body under header.
func anySigns(secrets, header string, body []byte, now time.Time) bool {
	for _, secret := range strings.Split(secrets, ",") {
		if secret = strings.TrimSpace(secret); secret != "" && ValidSignature(secret, header, body, now) {
			return true
		}
	}
	return false
}

// eventTypes are the issuer's events the events endpoint's secret reads.
var eventTypes = map[string]bool{"issuing_authorization.created": true, "issuing_authorization.updated": true, "issuing_transaction.created": true, "account.updated": true}

func (h *Webhook) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// answer writes the issuer's answer: approved or not, as JSON, with the
// Stripe-Version the issuer requires, so a decline is read as KIFF's own and
// never falls to the account's fallback.
func (h *Webhook) answer(w http.ResponseWriter, approved bool) {
	v := h.StripeVersion
	if v == "" {
		v = DefaultStripeVersion
	}
	w.Header().Set("Stripe-Version", v)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(map[string]bool{"approved": approved})
}

func (h *Webhook) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	within := h.Within
	if within <= 0 {
		within = AnswerWithin
	}
	// Everything the answer needs, the event's record included, runs under
	// one deadline: past it, every store call fails, and that is a decline.
	ctx, cancel := context.WithTimeout(r.Context(), within)
	defer cancel()
	r = r.WithContext(ctx)
	decline := func(why string) {
		h.answer(w, false)
		if h.Logger != nil {
			h.Logger.InfoContext(r.Context(), "purchase: authorization declined", slog.String("why", why))
		}
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 256<<10))
	if err != nil {
		http.Error(w, "unreadable", http.StatusBadRequest)
		return
	}
	live, events := h.signedBy(r.Header.Get("Stripe-Signature"), body)
	if !live && !events {
		http.Error(w, "the signature doesn't hold", http.StatusBadRequest)
		return
	}
	// The event's kind first: a transaction's card is an id, an
	// authorization's an object.
	var kind struct {
		ID       string `json:"id"`
		Type     string `json:"type"`
		Livemode *bool  `json:"livemode"`
	}
	if err := json.Unmarshal(body, &kind); err != nil || kind.ID == "" {
		http.Error(w, "not an event", http.StatusBadRequest)
		return
	}
	// Each endpoint's secret reads its own events only: a live
	// authorization request signed with the events endpoint's secret, or an
	// event signed with the live endpoint's, is refused, never read.
	switch {
	case kind.Type == "issuing_authorization.request" && !live:
		decline("an authorization request not signed by the live authorization endpoint's secret")
		return
	case eventTypes[kind.Type] && !events:
		http.Error(w, "this event isn't signed by the events endpoint's secret", http.StatusBadRequest)
		return
	}
	// The issuer's mode must be the one purchases run in: in the test
	// phase, a live-mode event (a live endpoint wired by mistake) is never
	// read; one that doesn't say its mode isn't either. Logged as an error,
	// so the first such event shows.
	if kind.Type == "issuing_authorization.request" || eventTypes[kind.Type] {
		if kind.Livemode == nil || *kind.Livemode != h.Store.Live {
			if h.Logger != nil {
				h.Logger.ErrorContext(r.Context(), "purchase: an issuer event in another mode than purchases run in was refused",
					slog.String("event", kind.Type), slog.Bool("purchases_live", h.Store.Live))
			}
			if kind.Type == "issuing_authorization.request" {
				decline("the issuer's mode isn't the one purchases run in")
			} else {
				http.Error(w, "this event's mode isn't the one purchases run in", http.StatusBadRequest)
			}
			return
		}
	}
	if kind.Type == "account.updated" {
		h.accountUpdated(w, r, body)
		return
	}
	if kind.Type == "issuing_transaction.created" {
		h.transaction(w, r, body)
		return
	}
	if kind.Type == "issuing_authorization.created" || kind.Type == "issuing_authorization.updated" {
		h.authorizationFinal(w, r, body)
		return
	}
	var ev stripeEvent
	if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" {
		http.Error(w, "not an event", http.StatusBadRequest)
		return
	}
	if fresh, err := h.Store.FirstSeen(r.Context(), ev.ID); err != nil || !fresh {
		// A replayed event is never answered again, and any doubt declines.
		decline("replayed or unrecorded event")
		return
	}
	if ev.Type != "issuing_authorization.request" {
		w.WriteHeader(http.StatusOK)
		return
	}
	o := ev.Data.Object
	if o.PendingRequest == nil {
		decline("no pending request")
		return
	}
	verification := ""
	if o.VerificationData.ThreeDSecure != nil {
		verification = o.VerificationData.ThreeDSecure.Result
	}
	acquirer := ""
	if o.NetworkData != nil {
		acquirer = o.NetworkData.AcquiringInstitutionID
	}
	a := Auth{
		ID:                o.ID + "#" + strconv.Itoa(len(o.RequestHistory)),
		Card:              o.Card.ID,
		Account:           ev.Account,
		Amount:            o.PendingRequest.Amount,
		Currency:          strings.ToUpper(o.PendingRequest.Currency),
		MerchantName:      o.MerchantData.Name,
		MerchantNetworkID: o.MerchantData.NetworkID,
		MerchantCountry:   o.MerchantData.Country,
		Category:          o.MerchantData.Category,
		CategoryCode:      o.MerchantData.CategoryCode,
		MerchantCity:      o.MerchantData.City,
		MerchantPostal:    o.MerchantData.PostalCode,
		MerchantURL:       o.MerchantData.URL,
		Acquirer:          acquirer,
		Incremental:       len(o.RequestHistory) > 0,
		Verification:      issuerVerification(verification),
		Livemode:          kind.Livemode != nil && *kind.Livemode,
	}
	ans := h.Store.Authorize(r.Context(), a)
	if h.Logger != nil {
		h.Logger.InfoContext(r.Context(), "purchase: authorization answered", slog.String("authorization", o.ID),
			slog.Bool("approved", ans.Approved), slog.String("reason", ans.Reason))
	}
	h.answer(w, ans.Approved)
}

// issuerVerification maps the issuer's 3-D Secure result to the case's
// words: a challenge KIFF can't answer is required, and declines.
func issuerVerification(result string) string {
	switch result {
	case "authenticated", "attempt_acknowledged":
		return "authenticated"
	case "exempted":
		return "exempted"
	case "required", "failed":
		return "required"
	}
	return ""
}

// ValidSignature checks the issuer's signature header ("t=<unix>,v1=<hex>"):
// HMAC-SHA256 of "<t>.<body>" with the endpoint's secret, within
// SignatureTolerance of now.
func ValidSignature(secret, header string, body []byte, now time.Time) bool {
	if secret == "" || header == "" {
		return false
	}
	var ts string
	var sigs []string
	for _, part := range strings.Split(header, ",") {
		k, v, ok := strings.Cut(strings.TrimSpace(part), "=")
		if !ok {
			continue
		}
		switch k {
		case "t":
			ts = v
		case "v1":
			sigs = append(sigs, v)
		}
	}
	t, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || len(sigs) == 0 {
		return false
	}
	if d := now.Sub(time.Unix(t, 0)); d > SignatureTolerance || d < -SignatureTolerance {
		return false
	}
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(ts + "."))
	mac.Write(body)
	want := mac.Sum(nil)
	for _, s := range sigs {
		got, err := hex.DecodeString(s)
		if err == nil && hmac.Equal(got, want) {
			return true
		}
	}
	return false
}

// FirstSeen records an issuer event's id: false when it was seen before.
func (s *Store) FirstSeen(ctx context.Context, eventID string) (bool, error) {
	tag, err := s.Pool.Exec(ctx, `INSERT INTO purchase.events (event_id, at) VALUES ($1, $2) ON CONFLICT DO NOTHING`, eventID, s.now())
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() == 1, nil
}

// SetAccount records a tenant's connected account at the issuer.
func (s *Store) SetAccount(ctx context.Context, tenant, account string) error {
	if tenant == "" || account == "" {
		return errors.New("purchase: a tenant and its account")
	}
	// Another connected account for the tenant is another business, whose country isn't known yet.
	_, err := s.Pool.Exec(ctx, `INSERT INTO purchase.accounts (tenant_id, account) VALUES ($1, $2)
		ON CONFLICT (tenant_id) DO UPDATE SET account = EXCLUDED.account,
		country = CASE WHEN purchase.accounts.account = EXCLUDED.account THEN purchase.accounts.country ELSE '' END,
		country_at = CASE WHEN purchase.accounts.account = EXCLUDED.account THEN purchase.accounts.country_at ELSE 0 END`, tenant, account)
	return err
}

// accountMatches says an issuer event from account (its top-level
// "account", "" for the platform's own) is the tenant's, whose account is
// recorded as stored: the same connected account, or, in the test phase
// only, no account for a tenant recorded on the platform (PlatformAccount).
// Nothing matches a tenant with none recorded.
func (s *Store) accountMatches(stored, account string) bool {
	switch stored {
	case "":
		return false
	case PlatformAccount:
		return !s.Live && account == ""
	}
	return stored == account
}

// KeepAccounts removes every tenant's connected account but those of keep:
// the configuration is the only source of them, so an account dropped from
// it is never answered for again. It says how many it removed.
func (s *Store) KeepAccounts(ctx context.Context, keep []string) (int64, error) {
	if keep == nil {
		keep = []string{}
	}
	tag, err := s.Pool.Exec(ctx, `DELETE FROM purchase.accounts WHERE NOT (tenant_id = ANY($1))`, keep)
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// accountUpdated records a connected account's country, as the issuer
// verified it, from its account.updated (the Connect webhook): only the
// account's own event (its top-level account is the object's id), once, and
// never one created before the country kept (events can arrive out of order).
// An account no tenant has is acknowledged and ignored.
func (h *Webhook) accountUpdated(w http.ResponseWriter, r *http.Request, body []byte) {
	var ev struct {
		ID      string `json:"id"`
		Account string `json:"account"`
		Created int64  `json:"created"`
		Data    struct {
			Object struct {
				ID      string `json:"id"`
				Country string `json:"country"`
			} `json:"object"`
		} `json:"data"`
	}
	if err := json.Unmarshal(body, &ev); err != nil || ev.ID == "" || ev.Account == "" || ev.Data.Object.ID != ev.Account || ev.Created <= 0 {
		http.Error(w, "not a connected account's own update", http.StatusBadRequest)
		return
	}
	if fresh, err := h.Store.FirstSeen(r.Context(), ev.ID); err != nil {
		http.Error(w, "the event wasn't recorded", http.StatusInternalServerError)
		return
	} else if !fresh {
		w.WriteHeader(http.StatusOK)
		return
	}
	recorded, err := h.Store.SetAccountCountry(r.Context(), ev.Account, ev.Data.Object.Country, ev.Created)
	if err != nil {
		http.Error(w, "the country wasn't recorded", http.StatusInternalServerError)
		return
	}
	if h.Logger != nil {
		h.Logger.InfoContext(r.Context(), "purchase: a connected account's country was read", slog.Bool("recorded", recorded))
	}
	w.WriteHeader(http.StatusOK)
}

// stripeTransaction is an issuing_transaction.created event: a capture or a
// refund on a card, with the authorization it settles (none for a force
// capture). Its card is the card's id.
type stripeTransaction struct {
	ID      string `json:"id"`
	Account string `json:"account"`
	Data    struct {
		Object struct {
			ID            string  `json:"id"`
			Type          string  `json:"type"`
			Amount        int64   `json:"amount"`
			Card          string  `json:"card"`
			Authorization *string `json:"authorization"`
			// The card's currency, and what the shop charged in its own (its FX).
			Currency         string `json:"currency"`
			MerchantAmount   int64  `json:"merchant_amount"`
			MerchantCurrency string `json:"merchant_currency"`
			MerchantData     struct {
				Name string `json:"name"`
			} `json:"merchant_data"`
		} `json:"object"`
	} `json:"data"`
}

// transaction keeps a capture or a refund once, by its event id, and says
// a force capture, an over-capture or a card in no case at once. It answers
// 200 once kept (a repeat included) and 500 when it couldn't keep it, so the
// issuer sends it again.
func (h *Webhook) transaction(w http.ResponseWriter, r *http.Request, body []byte) {
	var ev stripeTransaction
	if err := json.Unmarshal(body, &ev); err != nil || ev.Data.Object.Card == "" {
		http.Error(w, "not a transaction", http.StatusBadRequest)
		return
	}
	o := ev.Data.Object
	kind := ""
	switch o.Type {
	case "capture":
		kind = EventCapture
	case "refund":
		kind = EventRefund
	default:
		w.WriteHeader(http.StatusOK)
		return
	}
	auth := ""
	if o.Authorization != nil {
		auth = *o.Authorization
	}
	settled, err := h.Store.RecordMoney(r.Context(), MoneyEvent{EventID: ev.ID, Account: ev.Account, Card: o.Card, Kind: kind, Authorization: auth, Amount: o.Amount,
		Currency: o.Currency, MerchantAmount: o.MerchantAmount, MerchantCurrency: o.MerchantCurrency, MerchantName: o.MerchantData.Name})
	switch {
	case errors.Is(err, ErrCardNoCase):
		// A capture on a known account is a card exception too: kept for the owner, and the account's buying by card
		// is paused (RecordMoney).
		if h.Logger != nil {
			h.Logger.WarnContext(r.Context(), "purchase: money moved on a card no case issued", slog.String("transaction", o.ID), slog.String("kind", kind))
		}
		w.WriteHeader(http.StatusOK)
		return
	case errors.Is(err, ErrOtherAccount):
		if h.Logger != nil {
			h.Logger.WarnContext(r.Context(), "purchase: a transaction from another account wasn't counted", slog.String("transaction", o.ID))
		}
		w.WriteHeader(http.StatusOK)
		return
	case err != nil:
		http.Error(w, "not kept", http.StatusInternalServerError)
		return
	}
	if settled.Exception && h.Logger != nil {
		h.Logger.WarnContext(r.Context(), "purchase: the Card's buying is paused", slog.String("transaction", o.ID), slog.String("money", settled.Money))
	}
	w.WriteHeader(http.StatusOK)
}

// stripeAuthorization is an issuing_authorization.created or .updated event:
// the authorization as the issuer finally decided it, request by request
// (request_history[i] is KIFF's request "<id>#<i>").
type stripeAuthorization struct {
	Account string `json:"account"`
	Data    struct {
		Object struct {
			ID   string `json:"id"`
			Card struct {
				ID string `json:"id"`
			} `json:"card"`
			RequestHistory []struct {
				Approved bool `json:"approved"`
			} `json:"request_history"`
		} `json:"object"`
	} `json:"data"`
}

// authorizationFinal keeps the issuer's final word on each request of an
// authorization: a request KIFF approved but the issuer declined (KIFF's
// answer came too late, or couldn't be read, and the account's fallback
// declined it) counts no money, so the reconciler settles its case as what
// happened. The word is kept whether or not KIFF's own row exists yet, and
// a late commit that comes after it finds it (Authorize). Only the requests
// the issuer declined are marked; an approved first request of an
// authorization with a declined increment still counts. It answers 200
// once kept, 500 when it couldn't keep it, so the issuer sends it again.
func (h *Webhook) authorizationFinal(w http.ResponseWriter, r *http.Request, body []byte) {
	var ev stripeAuthorization
	// The case's lock is taken by the event's card: an event that names
	// none is refused, never applied without the lock.
	if err := json.Unmarshal(body, &ev); err != nil || ev.Data.Object.ID == "" || ev.Data.Object.Card.ID == "" {
		http.Error(w, "not an authorization", http.StatusBadRequest)
		return
	}
	var declined []string
	for i, req := range ev.Data.Object.RequestHistory {
		if !req.Approved {
			declined = append(declined, ev.Data.Object.ID+"#"+strconv.Itoa(i))
		}
	}
	if len(declined) == 0 {
		w.WriteHeader(http.StatusOK)
		return
	}
	n, err := h.Store.IssuerDeclined(r.Context(), ev.Account, ev.Data.Object.Card.ID, declined)
	if err != nil {
		http.Error(w, "not kept", http.StatusInternalServerError)
		return
	}
	if n > 0 && h.Logger != nil {
		h.Logger.WarnContext(r.Context(), "purchase: the issuer declined an authorization KIFF approved", slog.String("authorization", ev.Data.Object.ID))
	}
	w.WriteHeader(http.StatusOK)
}

// IssuerDeclined keeps the issuer's decline of each of requests (KIFF's
// request ids, "<authorization>#<i>"), on the event's own account, and marks
// any of them KIFF had approved as declined, taking their amount off the
// case's authorized total: they count no money from then on. The case keeps
// its one approval, so no second authorization is let through to finish
// it. It takes the case's lock first, as Authorize does, so a decline and a
// late commit on the same card are one after the other: whichever is
// second sees the first. Reports how many of KIFF's approved requests it
// changed.
func (s *Store) IssuerDeclined(ctx context.Context, account, card string, requests []string) (int64, error) {
	if len(requests) == 0 {
		return 0, nil
	}
	// The platform's own event (no account) is read only in the test phase,
	// for the card's tenant recorded on the platform (PlatformAccount).
	if account == "" && (s.Live || card == "") {
		return 0, nil
	}
	var n int64
	err := pgx.BeginFunc(ctx, s.Pool, func(tx pgx.Tx) error {
		var tenant string
		var err error
		if account == "" {
			err = tx.QueryRow(ctx, `SELECT c.tenant_id FROM purchase.cases c JOIN purchase.accounts a ON a.tenant_id = c.tenant_id AND a.account = $2
				WHERE c.issued_card = $1 LIMIT 1`, card, PlatformAccount).Scan(&tenant)
		} else {
			err = tx.QueryRow(ctx, `SELECT tenant_id FROM purchase.accounts WHERE account = $1`, account).Scan(&tenant)
		}
		if errors.Is(err, pgx.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		if card == "" {
			return errors.New("purchase: an issuer decline names no card, so the case can't be locked")
		}
		if _, err := tx.Exec(ctx, `SELECT 1 FROM purchase.cases WHERE issued_card = $1 FOR UPDATE`, card); err != nil {
			return err
		}
		for _, id := range requests {
			if _, err := tx.Exec(ctx, `INSERT INTO purchase.issuer_declines (request_id, tenant_id, at) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, id, tenant, s.now()); err != nil {
				return err
			}
		}
		rows, err := tx.Query(ctx, `UPDATE purchase.authorizations SET approved = false, reason = 'issuer_declined'
			WHERE authorization_id = ANY($2) AND approved AND tenant_id = $1
			RETURNING case_id, version, amount`, tenant, requests)
		if err != nil {
			return err
		}
		type key struct {
			caseID  string
			version int
		}
		off := map[key]int64{}
		for rows.Next() {
			var k key
			var amount int64
			if err := rows.Scan(&k.caseID, &k.version, &amount); err != nil {
				rows.Close()
				return err
			}
			off[k] += amount
			n++
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for k, amount := range off {
			if _, err := tx.Exec(ctx, `UPDATE purchase.cases SET authorized = GREATEST(authorized - $4, 0), updated_at = $5
				WHERE tenant_id = $1 AND case_id = $2 AND version = $3`, tenant, k.caseID, k.version, amount, s.now()); err != nil {
				return err
			}
		}
		return nil
	})
	return n, err
}
