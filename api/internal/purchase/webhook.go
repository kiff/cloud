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
	Store  *Store
	Secret string
	Logger *slog.Logger
	Now    func() time.Time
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
				Name      string `json:"name"`
				NetworkID string `json:"network_id"`
				Country   string `json:"country"`
				Category  string `json:"category"`
			} `json:"merchant_data"`
			RequestHistory   []json.RawMessage `json:"request_history"`
			VerificationData struct {
				ThreeDSecure *struct {
					Result string `json:"result"`
				} `json:"three_d_secure"`
			} `json:"verification_data"`
		} `json:"object"`
	} `json:"data"`
}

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
	if !ValidSignature(h.Secret, r.Header.Get("Stripe-Signature"), body, h.now()) {
		http.Error(w, "the signature doesn't hold", http.StatusBadRequest)
		return
	}
	// The event's kind first: a transaction's card is an id, an
	// authorization's an object.
	var kind struct {
		ID   string `json:"id"`
		Type string `json:"type"`
	}
	if err := json.Unmarshal(body, &kind); err != nil || kind.ID == "" {
		http.Error(w, "not an event", http.StatusBadRequest)
		return
	}
	if kind.Type == "issuing_transaction.created" {
		h.transaction(w, r, body)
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
		Incremental:       len(o.RequestHistory) > 0,
		Verification:      issuerVerification(verification),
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
	_, err := s.Pool.Exec(ctx, `INSERT INTO purchase.accounts (tenant_id, account) VALUES ($1, $2)
		ON CONFLICT (tenant_id) DO UPDATE SET account = EXCLUDED.account`, tenant, account)
	return err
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
	settled, err := h.Store.RecordMoney(r.Context(), MoneyEvent{EventID: ev.ID, Account: ev.Account, Card: o.Card, Kind: kind, Authorization: auth, Amount: o.Amount})
	switch {
	case errors.Is(err, ErrCardNoCase):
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
