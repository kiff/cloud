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
	"time"
)

// Passkey is one of the person's passkeys as the API lists it
// (GET /v1/me/passkeys, GET /v1/account/passkeys/held).
type Passkey struct {
	ID        string `json:"id"`
	Name      string `json:"name"`
	CreatedAt string `json:"created_at"`
	DeviceID  string `json:"device_id,omitempty"`
	// AddedBy is "passkey" or "email" for one added in a browser, "" for
	// one the tafs app added.
	AddedBy string `json:"added_by,omitempty"`
	// ApprovesFrom is when a passkey added by an email code starts to
	// approve (RFC 3339); "" for every other.
	ApprovesFrom string `json:"approves_from,omitempty"`
	// Subject is whose it is, on the held list.
	Subject string `json:"subject,omitempty"`
}

// Held reports whether the passkey approves nothing yet at now.
func (p Passkey) Held(now time.Time) bool {
	t, err := time.Parse(time.RFC3339, p.ApprovesFrom)
	return err == nil && now.Before(t)
}

// MyPasskeysBearer reads the person's passkeys.
func (c *Client) MyPasskeysBearer(ctx context.Context, bearer string) ([]Passkey, error) {
	return c.passkeyList(ctx, bearer, "/v1/me/passkeys")
}

// HeldPasskeysBearer reads the account's passkeys in their hold (owners
// and admins).
func (c *Client) HeldPasskeysBearer(ctx context.Context, bearer string) ([]Passkey, error) {
	return c.passkeyList(ctx, bearer, "/v1/account/passkeys/held")
}

func (c *Client) passkeyList(ctx context.Context, bearer, path string) ([]Passkey, error) {
	raw, err := c.do(ctx, bearer, http.MethodGet, path, nil)
	if err != nil {
		return nil, err
	}
	var out struct {
		Passkeys []Passkey `json:"passkeys"`
	}
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil, fmt.Errorf("apiclient: %s: %w", path, err)
	}
	return out.Passkeys, nil
}

// PasskeyAnswer is the API's answer to a browser's add, passed to the page
// as it came: its status and its JSON.
type PasskeyAnswer struct {
	Status int
	Body   []byte
}

// PasskeyBrowserStartBearer starts a browser's passkey add.
func (c *Client) PasskeyBrowserStartBearer(ctx context.Context, bearer string) (PasskeyAnswer, error) {
	return c.passkeyAnswer(ctx, bearer, "/v1/me/passkeys/browser/start", []byte("{}"), "")
}

// PasskeyBrowserAddBearer sends the add's body exactly as the browser made
// it (and, on the passkey path, signed it), with the approval in
// KIFF-Passkey-Assertion when there is one.
func (c *Client) PasskeyBrowserAddBearer(ctx context.Context, bearer string, body []byte, assertion string) (PasskeyAnswer, error) {
	return c.passkeyAnswer(ctx, bearer, "/v1/me/passkeys/browser", body, assertion)
}

func (c *Client) passkeyAnswer(ctx context.Context, bearer, path string, body []byte, assertion string) (PasskeyAnswer, error) {
	if c == nil || strings.TrimSpace(bearer) == "" {
		return PasskeyAnswer{}, errors.New("apiclient: no session")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+path, bytes.NewReader(body))
	if err != nil {
		return PasskeyAnswer{}, err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if assertion != "" {
		req.Header.Set("KIFF-Passkey-Assertion", assertion)
	}
	// KIFF words its refusals in the page's language (WithLanguage).
	if lang := LanguageFrom(ctx); lang != "" {
		req.Header.Set("Accept-Language", lang)
	}
	resp, err := c.http.Do(req)
	if err != nil {
		return PasskeyAnswer{}, fmt.Errorf("apiclient: POST %s: %w", path, err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if resp.StatusCode == http.StatusUnauthorized {
		return PasskeyAnswer{}, ErrUnauthorized
	}
	return PasskeyAnswer{Status: resp.StatusCode, Body: raw}, nil
}

// RemoveHeldPasskeyBearer removes a passkey in its hold (owners and admins).
func (c *Client) RemoveHeldPasskeyBearer(ctx context.Context, bearer, id string) error {
	_, err := c.do(ctx, bearer, http.MethodDelete, "/v1/account/passkeys/held/"+id, nil)
	return err
}

// ErrNothingToCancel is a cancel link that removes nothing: used, past its
// hold, or not one.
var ErrNothingToCancel = errors.New("apiclient: nothing to cancel")

// CancelPasskey uses a held passkey's cancel link (no sign-in): it removes
// that one passkey, in its hold, once. It answers the passkey's name.
func (c *Client) CancelPasskey(ctx context.Context, token string) (string, error) {
	if c == nil {
		return "", errors.New("apiclient: nil client")
	}
	body, _ := json.Marshal(map[string]string{"token": token})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/passkeys/cancel", bytes.NewReader(body))
	if err != nil {
		return "", err
	}
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return "", fmt.Errorf("apiclient: POST /v1/passkeys/cancel: %w", err)
	}
	defer resp.Body.Close()
	switch resp.StatusCode {
	case http.StatusOK:
		var out struct {
			Name string `json:"name"`
		}
		_ = json.NewDecoder(io.LimitReader(resp.Body, 4<<10)).Decode(&out)
		return out.Name, nil
	case http.StatusNotFound, http.StatusBadRequest:
		return "", ErrNothingToCancel
	default:
		return "", fmt.Errorf("apiclient: POST /v1/passkeys/cancel: status %d", resp.StatusCode)
	}
}
