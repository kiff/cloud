package handlers_test

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/handlers"
)

type fakeRestorer struct {
	calls  []string
	answer error
}

func (f *fakeRestorer) RestoreAccount(_ context.Context, token string) error {
	f.calls = append(f.calls, token)
	return f.answer
}

func restorePage(api handlers.AccountRestorer) http.Handler {
	mux := http.NewServeMux()
	h := handlers.AccountRestore(api, nil)
	mux.Handle("GET /account/restore/{token}", h)
	mux.Handle("POST /account/restore/{token}", h)
	return mux
}

// Opening the link restores nothing: a mail scanner that follows it leaves
// the account deleted. The page asks, and its button posts back to itself.
func TestRestorePageOpeningTheLinkRestoresNothing(t *testing.T) {
	api := &fakeRestorer{}
	rec := httptest.NewRecorder()
	restorePage(api).ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/account/restore/01jtenant.c2VjcmV0", nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("status %d", rec.Code)
	}
	if len(api.calls) != 0 {
		t.Fatalf("opening the link called the API: %v", api.calls)
	}
	body := rec.Body.String()
	if !strings.Contains(body, `method="post"`) || !strings.Contains(body, `action="/account/restore/01jtenant.c2VjcmV0"`) {
		t.Fatalf("no button posting back: %s", body)
	}
	// Before the button: what comes back, and that the keys don't.
	if !strings.Contains(body, "its keys don't come back") || !strings.Contains(body, "Each connection will need a new sign-in") {
		t.Errorf("the page should say, before its button, that each connection needs a new sign-in and the keys don't come back")
	}
	for k, v := range map[string]string{"Referrer-Policy": "no-referrer", "Cache-Control": "no-store", "X-Robots-Tag": "noindex"} {
		if got := rec.Header().Get(k); got != v {
			t.Errorf("%s = %q, want %q", k, got, v)
		}
	}
}

// The button restores; a link that restores nothing says so the same way
// whatever the reason; a failure to reach KIFF keeps the link usable.
func TestRestorePageButton(t *testing.T) {
	for _, c := range []struct {
		name   string
		answer error
		code   int
		says   string
	}{
		{"restored", nil, http.StatusOK, "Your account is restored"},
		{"not valid", apiclient.ErrRestoreLinkNotValid, http.StatusGone, "This link can't restore an account"},
		{"KIFF down", errors.New("connection refused"), http.StatusBadGateway, "the link still works"},
	} {
		t.Run(c.name, func(t *testing.T) {
			api := &fakeRestorer{answer: c.answer}
			rec := httptest.NewRecorder()
			restorePage(api).ServeHTTP(rec, httptest.NewRequest(http.MethodPost, "/account/restore/01jtenant.c2VjcmV0", nil))
			if rec.Code != c.code || !strings.Contains(rec.Body.String(), c.says) {
				t.Fatalf("%d %s", rec.Code, rec.Body.String())
			}
			if len(api.calls) != 1 || api.calls[0] != "01jtenant.c2VjcmV0" {
				t.Fatalf("calls %v", api.calls)
			}
			if strings.Contains(rec.Body.String(), "connection refused") {
				t.Fatal("the page shows KIFF's error")
			}
			if len(rec.Header().Values("Set-Cookie")) != 0 {
				t.Fatal("the page set a cookie: a restore signs nobody in")
			}
		})
	}
}
