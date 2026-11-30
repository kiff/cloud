package apiclient_test

import (
	"context"
	"errors"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// A 404 is still ErrReceiptNotFound to every caller, and its text names the
// route and who answered (the body's first bytes, the Server header), never
// the query.
func TestANotFoundSaysTheRouteAndWhoAnswered(t *testing.T) {
	t.Parallel()
	srv := fakeAPI(t, map[string]http.HandlerFunc{
		"GET /v1/me/review-ratio": func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Server", "Caddy")
			http.NotFound(w, r)
		},
	})
	c := newSessionClient(t, srv)
	_, err := c.ReviewRatioBearer(context.Background(), "abc", "ctl_1", "agt_secret_id", time.Time{}, time.Time{})
	if !errors.Is(err, apiclient.ErrReceiptNotFound) {
		t.Fatalf("err = %v, want ErrReceiptNotFound", err)
	}
	msg := err.Error()
	for _, want := range []string{"GET /v1/me/review-ratio", "server=Caddy", `body="404 page not found"`} {
		if !strings.Contains(msg, want) {
			t.Errorf("%q doesn't say %q", msg, want)
		}
	}
	if strings.Contains(msg, "agt_secret_id") || strings.Contains(msg, "ctl_1") {
		t.Errorf("%q carries the query", msg)
	}
}
