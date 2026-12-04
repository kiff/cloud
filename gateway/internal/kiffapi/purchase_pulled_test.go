package kiffapi

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// A pull's report carries ended only when there's one, so a pull with none is
// the body KIFF took before it knew the field.
func TestPurchasePulledSendsEndedOnlyWhenThereIsOne(t *testing.T) {
	var bodies []map[string]any
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/purchases/pc_1/pulled" {
			t.Errorf("request %s", r.URL)
		}
		raw, _ := io.ReadAll(r.Body)
		var b map[string]any
		_ = json.Unmarshal(raw, &b)
		bodies = append(bodies, b)
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`{"verdict":"not_ordered"}`))
	}))
	defer srv.Close()
	c := New(srv.URL, srv.Client())
	sub := PurchaseSubmission{CaseID: "pc_1", Version: 1, Holder: "h", Assignment: "as_1"}
	for _, p := range []PurchasePulled{{Outcome: "not_ordered"}, {Outcome: "not_ordered", Ended: "checkout_changed"}} {
		if v, err := c.PurchasePulled(context.Background(), "key", sub, p); err != nil || v != "not_ordered" {
			t.Fatalf("verdict %q %v", v, err)
		}
	}
	if _, ok := bodies[0]["ended"]; ok {
		t.Errorf("no ended, no field: %v", bodies[0])
	}
	if bodies[1]["ended"] != "checkout_changed" {
		t.Errorf("ended carried: %v", bodies[1])
	}
}
