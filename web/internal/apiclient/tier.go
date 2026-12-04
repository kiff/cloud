package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// TierPreview is what changing a Solo tier in place on kiff.dev would do
// (GET /v1/me/billing/tier?plan=): "now" with what's invoiced today, or
// "period_end" with when it takes effect ("keep" and "none" ask nothing of
// Stripe). Nothing is written.
type TierPreview struct {
	Change string `json:"change"`
	Plan   string `json:"plan"`
	// Current is the plan the account is on, and PricedAt the time an
	// upgrade's charge is priced at: the sheet posts both back, and KIFF
	// invoices at that time or refuses a stale sheet (sheet_expired).
	Current  string      `json:"current"`
	PricedAt *time.Time  `json:"priced_at,omitempty"`
	From     *time.Time  `json:"from,omitempty"`
	Charge   *TierCharge `json:"charge,omitempty"`
	Credits  int64       `json:"credits"`
}

// TierCharge is an amount invoiced now: in the currency's minor unit, and
// Text as the reader's language writes it ("€15").
type TierCharge struct {
	Amount   int64  `json:"amount"`
	Currency string `json:"currency"`
	Text     string `json:"text"`
}

// TierChange is what KIFF asked of Stripe (POST /v1/me/billing/tier): "now"
// (Pending while the invoice waits, with InvoiceURL when the bank must
// confirm it), "period_end" (From, when it takes effect), "kept" or "none".
// The tier itself changes only when Stripe's signed event says so.
type TierChange struct {
	Change     string     `json:"change"`
	Pending    bool       `json:"pending,omitempty"`
	InvoiceURL string     `json:"invoice_url,omitempty"`
	From       *time.Time `json:"from,omitempty"`
}

// TierRefused is KIFF's refusal of a tier change: its HTTP status and code
// ("payment_declined", "change_pending", "billed_elsewhere", …).
type TierRefused struct {
	Status int
	Code   string
}

func (e *TierRefused) Error() string {
	return fmt.Sprintf("apiclient: tier change refused: %d %s", e.Status, e.Code)
}

// TierRefusedAs says err is KIFF's refusal with code.
func TierRefusedAs(err error, code string) bool {
	var r *TierRefused
	return errors.As(err, &r) && r.Code == code
}

// TierPreviewBearer asks what changing to plan would do, in lang's words:
// priced now, or at pricedAt (RFC 3339) for a sheet drawn again.
func (c *Client) TierPreviewBearer(ctx context.Context, bearer, plan, pricedAt, lang string) (*TierPreview, error) {
	var out TierPreview
	q := url.Values{"plan": {plan}}
	if pricedAt != "" {
		q.Set("priced_at", pricedAt)
	}
	if err := c.tier(ctx, bearer, http.MethodGet, "/v1/me/billing/tier?"+q.Encode(), nil, "", lang, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

// TierChangeBearer changes the account's Solo to plan, once per key: the
// same key asks Stripe nothing new, so a double tap or a retry invoices once.
// current and pricedAt are the sheet's (TierPreview): KIFF refuses a sheet
// that isn't the account's as it is now.
func (c *Client) TierChangeBearer(ctx context.Context, bearer, plan, current, pricedAt, key, lang string) (*TierChange, error) {
	if strings.TrimSpace(key) == "" {
		return nil, errors.New("apiclient: tier change with no idempotency key")
	}
	body, _ := json.Marshal(map[string]string{"plan": plan, "current": current, "priced_at": pricedAt})
	var out TierChange
	if err := c.tier(ctx, bearer, http.MethodPost, "/v1/me/billing/tier", body, key, lang, &out); err != nil {
		return nil, err
	}
	return &out, nil
}

func (c *Client) tier(ctx context.Context, bearer, method, path string, body []byte, key, lang string, out any) error {
	if c == nil {
		return errors.New("apiclient: nil client")
	}
	if strings.TrimSpace(bearer) == "" {
		return errors.New("apiclient: empty bearer")
	}
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, rd)
	if err != nil {
		return fmt.Errorf("apiclient: build tier request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	if key != "" {
		req.Header.Set("Idempotency-Key", key)
	}
	if strings.TrimSpace(lang) != "" {
		req.Header.Set("Accept-Language", lang)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("apiclient: tier: %w", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	switch {
	case resp.StatusCode == http.StatusOK:
		if err := json.Unmarshal(raw, out); err != nil {
			return fmt.Errorf("apiclient: decode tier answer: %w", err)
		}
		return nil
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrUnauthorized
	default:
		var e struct {
			Error string `json:"error"`
		}
		_ = json.Unmarshal(raw, &e)
		return &TierRefused{Status: resp.StatusCode, Code: strings.TrimSpace(e.Error)}
	}
}
