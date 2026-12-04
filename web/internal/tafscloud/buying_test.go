package tafscloud

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Each answer of /v1/me/buying: the profile, a refusal's code (never its
// text), the profile as it stands on a 409, 403 as forbidden, 401 signed out.
func TestBuyingClient(t *testing.T) {
	t.Parallel()
	var status int
	var answer string
	var sent struct {
		Profile map[string]any `json:"profile"`
		Version *int           `json:"version"`
	}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Authorization") != "Bearer b-1" {
			t.Errorf("%s %s with %q", r.Method, r.URL.Path, r.Header.Get("Authorization"))
		}
		if r.URL.Path == "/v1/tafs" {
			_, _ = w.Write([]byte(`{"tafs":[{"id":"taf_books","name":"Books","job":"x"}],"removing":[]}`))
			return
		}
		if r.URL.Path != "/v1/me/buying" {
			t.Errorf("path %s", r.URL.Path)
		}
		if r.Method == http.MethodPut {
			_ = json.NewDecoder(r.Body).Decode(&sent)
		}
		w.WriteHeader(status)
		_, _ = w.Write([]byte(answer))
	}))
	defer srv.Close()
	c := New(srv.URL)
	ctx := context.Background()

	status, answer = http.StatusOK, `{"buying":{"version":0}}`
	if b, err := c.Buying(ctx, "b-1"); err != nil || b.Profile != nil || b.Version != 0 {
		t.Fatalf("none yet: %+v %v", b, err)
	}

	status, answer = http.StatusOK, `{"buying":{"profile":{"buyer":{"name":"Ana Lind","email":"orders@example.com"},"deliver_to":[{"line1":"1","postal_code":"2","city":"Paris","country":"FR"}],"documents_to":{"kind":"files"}},"version":4,"by":"sub","at":"2026-12-04T00:00:00Z"}}`
	b, err := c.Buying(ctx, "b-1")
	if err != nil || b.Version != 4 || b.Profile == nil || b.Profile.Buyer.Name != "Ana Lind" || b.Profile.DeliverTo[0].City != "Paris" {
		t.Fatalf("%+v %v", b, err)
	}

	p := BuyingProfile{Buyer: BuyingBuyer{Name: "Ana", Email: "a@example.com"}, DeliverTo: []BuyingAddress{{Line1: "1", PostalCode: "2", City: "P", Country: "FR"}}, DocumentsTo: BuyingDocuments{Kind: "files"}}
	if _, err := c.SetBuying(ctx, "b-1", p, 4); err != nil {
		t.Fatal(err)
	}
	if sent.Version == nil || *sent.Version != 4 {
		t.Errorf("version %v", sent.Version)
	}
	// Only what the profile holds: no empty phone, invoice or place fields.
	buyer := sent.Profile["buyer"].(map[string]any)
	docs := sent.Profile["documents_to"].(map[string]any)
	if _, ok := buyer["phone"]; ok {
		t.Error("an empty phone is sent")
	}
	if _, ok := sent.Profile["invoice"]; ok {
		t.Error("no invoice, and one is sent")
	}
	if len(docs) != 1 {
		t.Errorf("files sends %v", docs)
	}

	status, answer = http.StatusBadRequest, `{"error":"a person's words, never passed on","code":"vat_number"}`
	_, err = c.SetBuying(ctx, "b-1", p, 4)
	var refused *BuyingRefusal
	if !errors.As(err, &refused) || refused.Code != "vat_number" || !errors.Is(err, ErrRefused) {
		t.Errorf("400: %v", err)
	}

	status, answer = http.StatusConflict, `{"error":"x","code":"stale","buying":{"profile":{"buyer":{"name":"Bo Berg","email":"bo@example.com"},"deliver_to":[],"documents_to":{"kind":"files"}},"version":9}}`
	_, err = c.SetBuying(ctx, "b-1", p, 4)
	if !errors.As(err, &refused) || refused.Code != "stale" || refused.Current == nil || refused.Current.Version != 9 || refused.Current.Profile.Buyer.Name != "Bo Berg" {
		t.Errorf("409: %v %+v", err, refused)
	}

	status, answer = http.StatusForbidden, `{"error":"x"}`
	if _, err = c.Buying(ctx, "b-1"); !errors.As(err, &refused) || refused.Code != "forbidden" {
		t.Errorf("403: %v", err)
	}

	status, answer = http.StatusUnauthorized, `{"error":"x"}`
	if _, err = c.Buying(ctx, "b-1"); !errors.Is(err, ErrSignedOut) {
		t.Errorf("401: %v", err)
	}

	status, answer = http.StatusServiceUnavailable, `{"error":"x"}`
	if _, err = c.Buying(ctx, "b-1"); err == nil || errors.Is(err, ErrRefused) {
		t.Errorf("503: %v", err)
	}

	tafs, err := c.Tafs(ctx, "b-1")
	if err != nil || len(tafs) != 1 || tafs[0].ID != "taf_books" || tafs[0].Name != "Books" {
		t.Errorf("tafs %+v %v", tafs, err)
	}
}
