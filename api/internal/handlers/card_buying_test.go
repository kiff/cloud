package handlers

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/purchase"
)

// fakeStops keeps pauses as the store does: the first reason stands, and its owner's own alone is ended here.
type fakeStops map[string]string

func (f fakeStops) PausedCard(_ context.Context, tenant, card string) (purchase.Paused, error) {
	return purchase.Paused{Reason: f[tenant+"/"+card]}, nil
}
func (f fakeStops) StopAlone(_ context.Context, tenant, card string) error {
	if f[tenant+"/"+card] == "" {
		f[tenant+"/"+card] = purchase.StoppedByOwner
	}
	return nil
}
func (f fakeStops) StartAlone(_ context.Context, tenant, card string) error {
	if f[tenant+"/"+card] == purchase.StoppedByOwner {
		delete(f, tenant+"/"+card)
	}
	return nil
}

// Invariant: an owner stops a Card from buying by itself with no signature, and only their signature on that Card starts it again
// Category: money, authority
// Attack: the agent stops or starts it with its own key; a Card written again with no fingerprint starts it; a new signature
// ends a pause that KIFF made for a charge nobody allowed
// Refused: each; the stop takes one press, and a Card that asks each time has nothing to stop
func TestAnOwnerStopsACardFromBuyingByItself(t *testing.T) {
	stops := fakeStops{}
	france := WithMandatesPurchaseCountry(func(context.Context, string) (purchase.Availability, error) {
		return purchase.Availability{Available: true, Country: "FR"}, nil
	})
	r := newDraftRigOn(t, stubDomainSource{yaml: browserPayYAML}, france, WithMandatesCardPays(func(_, _ string) bool { return true }), WithMandatesAloneStops(stops))
	card := func(id, mode string, alone int) map[string]any {
		rule := map[string]any{"mode": mode, "currency": "EUR", "per_month": 20000, "categories": []string{"stationery_stores_office_and_school_supply_stores"}}
		if alone > 0 {
			rule["alone_up_to"] = alone
		}
		return map[string]any{"id": id, "subject": id, "domain": "gateway", "grants": []map[string]any{{"action": "browse_pay_vqdf", "opens": []map[string]any{{"class": "money"}}, "purchase": rule}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}}
	}
	sign := func(c map[string]any) {
		t.Helper()
		if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", c); rr.Code != http.StatusCreated && rr.Code != http.StatusOK {
			t.Fatalf("sign: %d %s", rr.Code, rr.Body)
		}
	}
	sign(card("alone", "asks_above", 3000))
	sign(card("asking", "ask_each_time", 0))
	says := func(want string) {
		t.Helper()
		if rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates/alone/buying", nil); rr.Code != http.StatusOK || !strings.Contains(rr.Body.String(), want) {
			t.Errorf("it says %d %s, want %s", rr.Code, rr.Body, want)
		}
	}
	says(`"stopped":false`)
	if rr := do(t, r.mux, agentKey("alone", ""), http.MethodPost, "/v1/me/mandates/alone/buying/stop", nil); rr.Code != http.StatusForbidden || len(stops) != 0 {
		t.Errorf("its agent: %d %v", rr.Code, stops)
	}
	for _, id := range []string{"asking", "nobodys"} {
		if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates/"+id+"/buying/stop", nil); rr.Code != http.StatusNotFound || len(stops) != 0 {
			t.Errorf("%s: %d %v", id, rr.Code, stops)
		}
	}
	// No signature: one press.
	if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates/alone/buying/stop", nil); rr.Code != http.StatusOK {
		t.Fatalf("stop: %d %s", rr.Code, rr.Body)
	}
	says(`"by_owner":true`)
	// Written again with no fingerprint, and no wider: it stays stopped.
	if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/mandates", card("alone", "asks_above", 2000)); rr.Code != http.StatusCreated && rr.Code != http.StatusOK {
		t.Fatalf("narrowed with no signature: %d %s", rr.Code, rr.Body)
	}
	says(`"stopped":true`)
	sign(card("alone", "asks_above", 3000))
	says(`"stopped":false`)
	stops["t1/alone"] = "force_capture"
	sign(card("alone", "asks_above", 2500))
	says(`"stopped":true`)
}
