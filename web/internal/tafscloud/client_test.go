package tafscloud

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

// The plain calls (do: the buying places today) send the person's bearer,
// answer a refusal as ErrSignedOut or ErrRefused, and never pass tafs cloud's
// error text on.
func TestClientCallsCarryTheBearerAndKeepErrorTextOut(t *testing.T) {
	t.Parallel()
	var status int
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/me/buying/places" || r.Header.Get("Authorization") != "Bearer b-1" {
			t.Errorf("%s %s with %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"a person's words, never passed on"}`))
			return
		}
		_, _ = w.Write([]byte(`{"places":{"company":true,"tafs":[]}}`))
	}))
	defer srv.Close()
	c := New(srv.URL + "/")
	ctx := context.Background()

	status = http.StatusOK
	if p, err := c.BuyingPlaces(ctx, "b-1"); err != nil || p.Company == nil || !*p.Company {
		t.Fatalf("%+v %v", p, err)
	}
	for code, want := range map[int]error{401: ErrSignedOut, 400: ErrRefused, 403: ErrRefused} {
		status = code
		if _, err := c.BuyingPlaces(ctx, "b-1"); !errors.Is(err, want) {
			t.Errorf("%d: %v, want %v", code, err, want)
		}
	}
	status = http.StatusBadGateway
	_, err := c.BuyingPlaces(ctx, "b-1")
	if err == nil || strings.Contains(err.Error(), "never passed on") || !strings.Contains(err.Error(), "502") {
		t.Errorf("502: %v", err)
	}
	if New("").BaseURL != DefaultBaseURL {
		t.Error("an empty base isn't tafs cloud's own")
	}
}
