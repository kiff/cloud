// Package tafscloud reads and changes what tafs cloud keeps for a person,
// with that person's own KIFF bearer: tafs cloud asks KIFF who it is, as it
// does for the apps, and keeps no accounts of its own. Only the Coach
// settings and the buying profile (tafs' Coach grant, its Settings; tafs'
// docs/buying.md).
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

// CoachSettings is how a person's chats with Coach start: what the app's
// grant sheet starts from. It gives Coach nothing on its own.
type CoachSettings struct {
	Mode    string   `json:"mode"`
	Hands   []string `json:"hands"`
	Minutes int      `json:"minutes"`
}

// CoachMode is one mode, with its longest grant and whether this person may
// set it.
type CoachMode struct {
	ID         string `json:"id"`
	MaxMinutes int    `json:"max_minutes"`
	Allowed    bool   `json:"allowed"`
}

// CoachHand is one of Coach's hands, and whether Coach has tools for it yet.
type CoachHand struct {
	ID    string `json:"id"`
	Tools bool   `json:"tools"`
}

// CoachSettingsView is tafs cloud's answer: ids only, worded by the page.
type CoachSettingsView struct {
	Settings CoachSettings `json:"settings"`
	Changed  bool          `json:"changed"`
	Modes    []CoachMode   `json:"modes"`
	Hands    []CoachHand   `json:"hands"`
	Stamps   []string      `json:"stamps"`
}

// ErrRefused is a change tafs cloud refused as the settings' own rules
// refuse it (400) or as more than the person may set (403).
var ErrRefused = errors.New("tafscloud: refused")

// ErrSignedOut is tafs cloud not knowing the bearer (401).
var ErrSignedOut = errors.New("tafscloud: signed out")

// CoachSettings reads the person's settings.
func (c *Client) CoachSettings(ctx context.Context, bearer string) (CoachSettingsView, error) {
	var v CoachSettingsView
	err := c.do(ctx, http.MethodGet, "/v1/coach/settings", bearer, nil, &v)
	return v, err
}

// SetCoachSettings changes them, and answers them as they now stand.
func (c *Client) SetCoachSettings(ctx context.Context, bearer string, s CoachSettings) (CoachSettingsView, error) {
	var v CoachSettingsView
	err := c.do(ctx, http.MethodPut, "/v1/coach/settings", bearer, s, &v)
	return v, err
}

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
