package billing_test

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kiff/cloud/api/internal/billing"
)

// fakeStripe answers by method and path, and records each write with its
// Idempotency-Key.
type fakeStripe struct {
	mu      sync.Mutex
	answers map[string]struct {
		status int
		body   string
	}
	writes []string
	// versions is each write's Stripe-Version header, "" for none.
	versions []string
}

func (f *fakeStripe) serve(t *testing.T) *billing.Stripe {
	t.Helper()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		defer f.mu.Unlock()
		if r.Method != http.MethodGet {
			b, _ := io.ReadAll(r.Body)
			f.writes = append(f.writes, r.Method+" "+r.URL.Path+" key="+r.Header.Get("Idempotency-Key")+" "+string(b))
			f.versions = append(f.versions, r.Header.Get("Stripe-Version"))
		}
		a, ok := f.answers[r.Method+" "+r.URL.Path]
		if !ok {
			w.WriteHeader(http.StatusNotFound)
			_, _ = io.WriteString(w, `{"error":{"code":"resource_missing","message":"No such object"}}`)
			return
		}
		w.WriteHeader(a.status)
		_, _ = io.WriteString(w, a.body)
	}))
	t.Cleanup(srv.Close)
	return billing.NewStripe("sk_test_x", billing.WithAPIBase(srv.URL), billing.WithHTTPClient(srv.Client()))
}

func (f *fakeStripe) on(method, path string, status int, body string) {
	if f.answers == nil {
		f.answers = map[string]struct {
			status int
			body   string
		}{}
	}
	f.answers[method+" "+path] = struct {
		status int
		body   string
	}{status, body}
}

// Refunds are idempotent: only a paid invoice is refunded, with an
// Idempotency-Key; an unpaid one, a missing one, or one already refunded is
// done, so a retried event writes its record instead of erroring forever.
func TestRefundInvoiceIsIdempotent(t *testing.T) {
	ctx := context.Background()
	f := &fakeStripe{}
	f.on("GET", "/v1/invoices/in_paid", 200, `{"status":"paid","amount_paid":4900,"payment_intent":"pi_1"}`)
	f.on("POST", "/v1/refunds", 200, `{"id":"re_1"}`)
	f.on("GET", "/v1/invoices/in_open", 200, `{"status":"open","amount_paid":0,"payment_intent":"pi_2"}`)
	s := f.serve(t)
	if err := s.RefundInvoice(ctx, "in_paid"); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 1 || !strings.Contains(f.writes[0], "POST /v1/refunds key=kiff-refund-in_paid") || !strings.Contains(f.writes[0], "payment_intent=pi_1") {
		t.Fatalf("paid: %+v", f.writes)
	}
	// Unpaid, and missing: nothing refunded, no error.
	for _, id := range []string{"in_open", "in_gone", ""} {
		if err := s.RefundInvoice(ctx, id); err != nil {
			t.Fatalf("%q: %v", id, err)
		}
	}
	if len(f.writes) != 1 {
		t.Fatalf("an unpaid or missing invoice was refunded: %+v", f.writes)
	}
	// Already refunded: done.
	f.on("POST", "/v1/refunds", 400, `{"error":{"code":"charge_already_refunded","message":"Charge has already been refunded."}}`)
	if err := s.RefundInvoice(ctx, "in_paid"); err != nil {
		t.Fatalf("already refunded: %v", err)
	}
	// Any other refusal is an error, so Stripe retries.
	f.on("POST", "/v1/refunds", 500, `{"error":{"code":"api_error","message":"down"}}`)
	if err := s.RefundInvoice(ctx, "in_paid"); err == nil {
		t.Fatal("a failed refund was taken as done")
	}
}

// Cancelling is idempotent: a subscription already ended, or one Stripe no
// longer has, is done; a live one is deleted once, with an Idempotency-Key.
func TestCancelSubscriptionIsIdempotent(t *testing.T) {
	ctx := context.Background()
	f := &fakeStripe{}
	f.on("GET", "/v1/subscriptions/sub_live", 200, `{"id":"sub_live","status":"active"}`)
	f.on("DELETE", "/v1/subscriptions/sub_live", 200, `{"id":"sub_live","status":"canceled"}`)
	f.on("GET", "/v1/subscriptions/sub_done", 200, `{"id":"sub_done","status":"canceled"}`)
	s := f.serve(t)
	if err := s.CancelSubscription(ctx, "sub_live"); err != nil {
		t.Fatal(err)
	}
	if len(f.writes) != 1 || !strings.HasPrefix(f.writes[0], "DELETE /v1/subscriptions/sub_live key=kiff-cancel-sub_live") {
		t.Fatalf("live: %+v", f.writes)
	}
	for _, id := range []string{"sub_done", "sub_gone", ""} {
		if err := s.CancelSubscription(ctx, id); err != nil {
			t.Fatalf("%q: %v", id, err)
		}
	}
	if len(f.writes) != 1 {
		t.Fatalf("an ended or missing subscription was deleted: %+v", f.writes)
	}
}
