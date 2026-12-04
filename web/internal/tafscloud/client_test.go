package tafscloud

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestCoachSettingsClient(t *testing.T) {
	t.Parallel()
	var status int
	var sent CoachSettings
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/coach/settings" || r.Header.Get("Authorization") != "Bearer b-1" {
			t.Errorf("%s %s with %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		if r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&sent)
		}
		if status != http.StatusOK {
			w.WriteHeader(status)
			_, _ = w.Write([]byte(`{"error":"a person's words, never passed on"}`))
			return
		}
		_, _ = w.Write([]byte(`{"settings":{"mode":"go","hands":["app"],"minutes":60},"changed":false,"modes":[{"id":"go","max_minutes":1440,"allowed":true}],"hands":[{"id":"app","tools":true}],"stamps":["deletes"]}`))
	}))
	defer srv.Close()
	c := New(srv.URL + "/")
	ctx := context.Background()

	status = http.StatusOK
	v, err := c.CoachSettings(ctx, "b-1")
	if err != nil || v.Settings.Mode != "go" || len(v.Modes) != 1 || v.Modes[0].MaxMinutes != 1440 || v.Stamps[0] != "deletes" {
		t.Fatalf("%+v %v", v, err)
	}
	if _, err := c.SetCoachSettings(ctx, "b-1", CoachSettings{Mode: "ask", Hands: []string{"web"}, Minutes: 15}); err != nil || sent.Mode != "ask" || sent.Minutes != 15 {
		t.Fatalf("sent %+v, %v", sent, err)
	}
	for code, want := range map[int]error{401: ErrSignedOut, 400: ErrRefused, 403: ErrRefused} {
		status = code
		if _, err := c.CoachSettings(ctx, "b-1"); !errors.Is(err, want) {
			t.Errorf("%d: %v, want %v", code, err, want)
		}
	}
	status = http.StatusBadGateway
	_, err = c.CoachSettings(ctx, "b-1")
	if err == nil || strings.Contains(err.Error(), "never passed on") || !strings.Contains(err.Error(), "502") {
		t.Errorf("502: %v", err)
	}
	if New("").BaseURL != DefaultBaseURL {
		t.Error("an empty base isn't tafs cloud's own")
	}
}
