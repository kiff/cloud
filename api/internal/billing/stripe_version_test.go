package billing_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/billing"
)

// Every call from billing to Stripe names billing.APIVersion: the REST client's, the portal's and the meter
// events'.
func TestEveryStripeCallNamesThePinnedVersion(t *testing.T) {
	var mu sync.Mutex
	seen := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		mu.Lock()
		seen[r.URL.Path] = r.Header.Get("Stripe-Version")
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		_, _ = io.WriteString(w, `{"id":"x","url":"https://billing.stripe.com/p/session/x"}`)
	}))
	t.Cleanup(srv.Close)
	ctx := context.Background()

	s := billing.NewStripe("sk_test_x", billing.WithAPIBase(srv.URL), billing.WithHTTPClient(srv.Client()))
	_ = s.DeleteDiscountCoupon(ctx, "cpn_1")
	p := billing.NewPortalClient("sk_test_x", billing.WithAPIBase(srv.URL), billing.WithHTTPClient(srv.Client()))
	if _, err := p.CreateSession(ctx, "cus_1", ""); err != nil {
		t.Fatal(err)
	}
	m := billing.NewMeterEventClient("sk_test_x", "kiff_runs", billing.WithMeterAPIBase(srv.URL), billing.WithMeterHTTPClient(srv.Client()))
	if err := m.Send(ctx, "cus_1", "run-1", 1, time.Unix(1_700_000_000, 0)); err != nil {
		t.Fatal(err)
	}

	for _, path := range []string{"/v1/coupons/cpn_1", "/v1/billing_portal/sessions", "/v1/billing/meter_events"} {
		if got := seen[path]; got != billing.APIVersion {
			t.Errorf("%s: Stripe-Version %q, want %q (seen %v)", path, got, billing.APIVersion, seen)
		}
	}
}
