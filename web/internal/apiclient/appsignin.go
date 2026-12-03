package apiclient

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
)

// ErrAppSignInGone: the app's sign-in request is unknown, used or expired
// (410), so the person starts again from the app.
var ErrAppSignInGone = errors.New("apiclient: this app sign-in has expired")

// ErrAppSignInOff: signing in inside the tafs apps is off (404).
var ErrAppSignInOff = errors.New("apiclient: app sign-in is off")

// ErrAppSignInTenantRequired: the person belongs to more than one live
// account and the approve named none (409 tenant_required).
var ErrAppSignInTenantRequired = errors.New("apiclient: app sign-in needs an account named")

// AppSignInRefused is any other answer the API refused the app sign-in
// with: its status and error code, so the page shows the refusal as what it
// is, never as the API being unreachable.
type AppSignInRefused struct {
	Status int
	Code   string
}

func (e *AppSignInRefused) Error() string {
	return fmt.Sprintf("apiclient: app sign-in refused: %d %s", e.Status, e.Code)
}

// ApproveAppSignIn answers the tafs app's sign-in request as the signed-in
// person: POST /v1/auth/app/approve with {request}. It returns where the
// sheet goes next, the app's redirect with a code and its state. The API
// takes the request once.
//
// Errors: 401 → ErrUnauthorized; 403 reauth_required → ErrReauthRequired
// (the request is kept: sign in again and come back); 410 →
// ErrAppSignInGone; 404 → ErrAppSignInOff.
func (c *Client) ApproveAppSignIn(ctx context.Context, bearer, request string) (string, error) {
	return c.appSignIn(ctx, bearer, request, "/v1/auth/app/approve", "")
}

// ApproveAppSignInTo answers it for one of the person's accounts, named in
// the Kiff-Tenant header: the API still checks they're a member of it.
// Errors as ApproveAppSignIn.
func (c *Client) ApproveAppSignInTo(ctx context.Context, bearer, request, tenantID string) (string, error) {
	return c.appSignIn(ctx, bearer, request, "/v1/auth/app/approve", tenantID)
}

// DenyAppSignIn closes the request as the person's cancel: the sheet goes to
// the app's redirect with access_denied. Errors as ApproveAppSignIn.
func (c *Client) DenyAppSignIn(ctx context.Context, bearer, request string) (string, error) {
	return c.appSignIn(ctx, bearer, request, "/v1/auth/app/deny", "")
}

// FailAppSignIn closes the request after the page couldn't go on: the sheet
// goes to the app's redirect with server_error and the app's own state, so
// the app says signing in didn't work. It names no account. Errors as
// ApproveAppSignIn.
func (c *Client) FailAppSignIn(ctx context.Context, bearer, request string) (string, error) {
	return c.appSignIn(ctx, bearer, request, "/v1/auth/app/fail", "")
}

func (c *Client) appSignIn(ctx context.Context, bearer, request, path, tenantID string) (string, error) {
	if c == nil {
		return "", errors.New("apiclient: nil client")
	}
	if strings.TrimSpace(bearer) == "" {
		return "", errors.New("apiclient: empty bearer")
	}
	if strings.TrimSpace(request) == "" {
		return "", errors.New("apiclient: empty request")
	}
	payload, err := json.Marshal(map[string]string{"request": request})
	if err != nil {
		return "", fmt.Errorf("apiclient: marshal app sign-in body: %w", err)
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(payload))
	if err != nil {
		return "", fmt.Errorf("apiclient: build app sign-in request: %w", err)
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if tenantID != "" {
		req.Header.Set("Kiff-Tenant", tenantID)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("apiclient: app sign-in: %w", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	switch resp.StatusCode {
	case http.StatusOK:
		var out struct {
			RedirectTo string `json:"redirect_to"`
		}
		if err := json.Unmarshal(body, &out); err != nil || out.RedirectTo == "" {
			return "", fmt.Errorf("apiclient: app sign-in: no redirect_to in %q", strings.TrimSpace(string(body)))
		}
		return out.RedirectTo, nil
	case http.StatusUnauthorized:
		return "", ErrUnauthorized
	case http.StatusGone:
		return "", ErrAppSignInGone
	case http.StatusNotFound:
		return "", ErrAppSignInOff
	}
	var refusal struct {
		Error string `json:"error"`
	}
	_ = json.Unmarshal(body, &refusal)
	switch {
	case resp.StatusCode == http.StatusForbidden && refusal.Error == "reauth_required":
		return "", ErrReauthRequired
	case resp.StatusCode == http.StatusConflict && refusal.Error == "tenant_required":
		return "", ErrAppSignInTenantRequired
	case resp.StatusCode >= 400 && resp.StatusCode < 600:
		return "", &AppSignInRefused{Status: resp.StatusCode, Code: refusal.Error}
	}
	return "", fmt.Errorf("apiclient: app sign-in unexpected status %d: %s", resp.StatusCode, strings.TrimSpace(string(body)))
}
