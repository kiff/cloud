package kiffapi

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A contract's write that apps/api couldn't make, or never answered, is told from one it refused: whoever asked tries the first
// again, and takes the second as its last word. A refused key is neither.
func TestAWriteThatCouldntBeMadeIsToldFromOneRefused(t *testing.T) {
	status := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"error":"controls_unread","message":"try again"}`))
	}))
	c := New(srv.URL, srv.Client())
	writes := map[string]func() error{
		"the contract": func() error { return c.ApplyDomain(context.Background(), "k", "gateway", "domain: gateway\n") },
		"the targets":  func() error { return c.SetPermitTargets(context.Background(), "k", nil) },
	}
	for name, write := range writes {
		for s, unavailable := range map[int]bool{500: true, 503: true, 504: true, 422: false, 409: false, 403: false, 401: false} {
			status = s
			if err := write(); err == nil || errors.Is(err, ErrUnavailable) != unavailable {
				t.Errorf("%s answered %d: %v, want unavailable %v", name, s, err, unavailable)
			}
		}
	}
	srv.Close()
	for name, write := range writes {
		if err := write(); !errors.Is(err, ErrUnavailable) {
			t.Errorf("%s never answered: %v", name, err)
		}
	}
}
