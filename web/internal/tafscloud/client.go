// Package tafscloud reads and changes what tafs cloud keeps for a person,
// with that person's own KIFF bearer: tafs cloud asks KIFF who it is, as it
// does for the apps, and keeps no accounts of its own. Only the buying
// profile (tafs' Buying page).
package tafscloud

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

// DefaultBaseURL is tafs cloud's public address.
const DefaultBaseURL = "https://cloud.tafs.kiff.dev"

// Client talks to tafs cloud.
type Client struct {
	BaseURL string
	HTTP    *http.Client
}

// New returns a client for base, or tafs cloud's own address when base is
// empty.
func New(base string) *Client {
	base = strings.TrimRight(strings.TrimSpace(base), "/")
	if base == "" {
		base = DefaultBaseURL
	}
	return &Client{BaseURL: base, HTTP: &http.Client{Timeout: 10 * time.Second}}
}

// ErrRefused is a change tafs cloud refused as the profile's own rules
// refuse it (400) or as more than the person may set (403).
var ErrRefused = errors.New("tafscloud: refused")

// ErrSignedOut is tafs cloud not knowing the bearer (401).
var ErrSignedOut = errors.New("tafscloud: signed out")

func (c *Client) do(ctx context.Context, method, path, bearer string, body, out any) error {
	var rd io.Reader
	if body != nil {
		b, err := json.Marshal(body)
		if err != nil {
			return err
		}
		rd = bytes.NewReader(b)
	}
	req, err := http.NewRequestWithContext(ctx, method, c.BaseURL+path, rd)
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Accept", "application/json")
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := c.HTTP.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	switch {
	case resp.StatusCode == http.StatusUnauthorized:
		return ErrSignedOut
	case resp.StatusCode == http.StatusBadRequest || resp.StatusCode == http.StatusForbidden:
		return ErrRefused
	case resp.StatusCode/100 != 2:
		// The status only: tafs cloud's error text is for people, never logged.
		return fmt.Errorf("tafscloud: %s %s: %d", method, path, resp.StatusCode)
	}
	return json.Unmarshal(raw, out)
}
