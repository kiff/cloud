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

// PasskeyAssertionHeader carries an operator's passkey approval of one money
// write in /ops, as the API reads it.
const PasskeyAssertionHeader = "KIFF-Passkey-Assertion"

// ErrPasskeyRequired is a money write the API refused for its approval:
// not one of the operator's own account passkeys, not this request, or not
// fresh. Nothing changed.
var ErrPasskeyRequired = errors.New("apiclient: the write needs a fresh approval with the operator's passkey")

// OpsDiscount is an account's open rate, as /ops reads it.
type OpsDiscount struct {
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

// OpsMoneyPath is the API path of a money write on an account: "bonus",
// "discount", "discount/end", "plan" or "store-billing/reset". The console signs this path and sends to
// it, so the two are made in one place.
func OpsMoneyPath(tenantID, action string) string {
	return "/v1/ops/tenants/" + url.PathEscape(tenantID) + "/" + action
}

// OpsDiscountBearer reads the account's open rate: nil when it has none.
// ErrReceiptNotFound means rates are off (ops_discounts).
func (c *Client) OpsDiscountBearer(ctx context.Context, bearer, tenantID string) (*OpsDiscount, error) {
	raw, err := c.do(ctx, bearer, http.MethodGet, OpsMoneyPath(tenantID, "discount"), nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Discount *OpsDiscount `json:"discount"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("apiclient: decode ops discount: %w", err)
	}
	return out.Discount, nil
}

// OpsMoneyWriteBearer sends one money write the operator approved in their
// browser: body exactly as they signed it, and their approval in
// PasskeyAssertionHeader. The body isn't decoded or re-encoded here: the
// approval covers its bytes. A refused approval is ErrPasskeyRequired.
func (c *Client) OpsMoneyWriteBearer(ctx context.Context, bearer, tenantID, action string, body []byte, assertion string) error {
	_, err := c.opsMoneyWrite(ctx, bearer, tenantID, action, body, assertion)
	return err
}

// OpsStoreResetMoneyBearer is Reset store billing as a money write (its
// approved body names the account's id typed back and the reason): it
// answers the account as the API reads it back after the reset.
func (c *Client) OpsStoreResetMoneyBearer(ctx context.Context, bearer, tenantID string, body []byte, assertion string) (*OpsStoreReset, error) {
	raw, err := c.opsMoneyWrite(ctx, bearer, tenantID, "store-billing/reset", body, assertion)
	if err != nil {
		return nil, err
	}
	var out OpsStoreReset
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("apiclient: decode store billing reset: %w", err)
	}
	return &out, nil
}

// opsMoneyWrite is OpsMoneyWriteBearer, answering the API's body.
func (c *Client) opsMoneyWrite(ctx context.Context, bearer, tenantID, action string, body []byte, assertion string) ([]byte, error) {
	if c == nil {
		return nil, errors.New("apiclient: nil client")
	}
	if strings.TrimSpace(bearer) == "" {
		return nil, errors.New("apiclient: empty bearer")
	}
	if assertion == "" || strings.ContainsAny(assertion, "\r\n") {
		return nil, ErrPasskeyRequired
	}
	path := OpsMoneyPath(tenantID, action)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return nil, fmt.Errorf("apiclient: build request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set(PasskeyAssertionHeader, assertion)
	resp, err := c.http.Do(req)
	if err != nil {
		return nil, fmt.Errorf("apiclient: POST %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode >= 200 && resp.StatusCode < 300:
		return raw, nil
	case resp.StatusCode == http.StatusUnauthorized:
		return nil, ErrUnauthorized
	case resp.StatusCode == http.StatusForbidden && bytes.Contains(raw, []byte(`"passkey_required"`)):
		return nil, ErrPasskeyRequired
	case resp.StatusCode == http.StatusConflict:
		return nil, fmt.Errorf("%w: POST %s: %s", ErrConflict, path, strings.TrimSpace(string(raw)))
	case resp.StatusCode == http.StatusForbidden:
		return nil, fmt.Errorf("%w: POST %s: %s", ErrForbidden, path, strings.TrimSpace(string(raw)))
	default:
		return nil, fmt.Errorf("apiclient: POST %s unexpected status %d: %s", path, resp.StatusCode, strings.TrimSpace(string(raw)))
	}
}
