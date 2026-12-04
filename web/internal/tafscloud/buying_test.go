package tafscloud

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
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
		if r.URL.Path == "/v1/me/buying/places" {
			_, _ = w.Write(placesAnswer)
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

	places, err := c.BuyingPlaces(ctx, "b-1")
	if err != nil || len(places.Tafs) != 2 || places.Tafs[0] != (Taf{ID: "invoices", Name: "Invoices"}) || len(places.Connections) != 2 ||
		places.Connections[0] != (BuyingConnection{Grant: "g_drive1", Name: "Example Drive", Taf: "invoices"}) || places.Company == nil || !*places.Company {
		t.Errorf("places %+v %v", places, err)
	}
}

// placesAnswer is tafs cloud's own answer to GET /v1/me/buying/places, as its
// tests write it (contracts/buying-places.json in tafs, copied here).
var placesAnswer = func() []byte {
	b, err := os.ReadFile("testdata/buying-places.json")
	if err != nil {
		panic(err)
	}
	var c struct {
		Answer json.RawMessage `json:"answer"`
	}
	if err := json.Unmarshal(b, &c); err != nil {
		panic(err)
	}
	return c.Answer
}()

// An app list tafs cloud couldn't read is left out of its answer; one with
// no app is empty. The page says something different for each.
func TestBuyingPlacesTellsUnreadFromNone(t *testing.T) {
	for answer, read := range map[string]bool{
		`{"places":{"company":false,"tafs":[]}}`:                  false,
		`{"places":{"company":false,"tafs":[],"connections":[]}}`: true,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			_, _ = w.Write([]byte(answer))
		}))
		p, err := New(srv.URL).BuyingPlaces(context.Background(), "b-1")
		srv.Close()
		if err != nil || (p.Connections != nil) != read || p.Tafs == nil || len(p.Tafs) != 0 {
			t.Errorf("%s: %+v %v", answer, p, err)
		}
	}
}
