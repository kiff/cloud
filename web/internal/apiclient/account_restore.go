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

// ErrRestoreLinkNotValid: the link restores no account. It was used, its
// time is over, or it names none; the API doesn't say which.
var ErrRestoreLinkNotValid = errors.New("apiclient: the restore link restores no account")

// RestoreAccount restores an account deleted from the dashboard with the
// token its restore link carries. It needs no session and makes none: the
// token is the call's only credential, and it's sent in the body, never in
// a URL.
func (c *Client) RestoreAccount(ctx context.Context, token string) error {
	if c == nil {
		return errors.New("apiclient: nil client")
	}
	body, _ := json.Marshal(map[string]string{"token": token})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, c.baseURL+"/v1/account-deletions/restore", bytes.NewReader(body))
	if err != nil {
		return fmt.Errorf("apiclient: build request: %w", err)
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	resp, err := c.http.Do(req)
	if err != nil {
		return fmt.Errorf("apiclient: restore: %w", err)
	}
	defer resp.Body.Close()
	answer, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<16))
	switch {
	case resp.StatusCode == http.StatusOK:
		return nil
	case resp.StatusCode == http.StatusGone:
		return ErrRestoreLinkNotValid
	default:
		return &StatusError{Status: resp.StatusCode, Method: http.MethodPost, Path: "/v1/account-deletions/restore",
			Body: strings.TrimSpace(string(answer))}
	}
}
