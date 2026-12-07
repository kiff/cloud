package apiclient

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"
)

// The restore call carries the token in its body, with no bearer, and
// reads a 410 as a link that restores nothing.
func TestRestoreAccount(t *testing.T) {
	var gotAuth, gotToken, gotPath string
	status := http.StatusOK
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth, gotPath = r.Header.Get("Authorization"), r.URL.String()
		var b struct {
			Token string `json:"token"`
		}
		_ = json.NewDecoder(r.Body).Decode(&b)
		gotToken = b.Token
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{}`))
	}))
	defer srv.Close()
	c, err := NewSessionAware(srv.URL, 5*time.Second)
	if err != nil {
		t.Fatal(err)
	}
	if err := c.RestoreAccount(context.Background(), "01jtenant.c2VjcmV0"); err != nil {
		t.Fatal(err)
	}
	if gotAuth != "" || gotToken != "01jtenant.c2VjcmV0" || gotPath != "/v1/account-deletions/restore" {
		t.Fatalf("auth %q token %q path %q", gotAuth, gotToken, gotPath)
	}
	status = http.StatusGone
	if err := c.RestoreAccount(context.Background(), "x"); !errors.Is(err, ErrRestoreLinkNotValid) {
		t.Fatalf("410: %v", err)
	}
	status = http.StatusInternalServerError
	if err := c.RestoreAccount(context.Background(), "x"); err == nil || errors.Is(err, ErrRestoreLinkNotValid) {
		t.Fatalf("500: %v", err)
	}
}
