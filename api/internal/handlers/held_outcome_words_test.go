package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: each breach of a held call is served with what it is in the reader's language, so no app labels it with its own copy
// Category: truth
// Attack: an app labels a breach from its own strings, which drift from KIFF's (a total read as a per-call limit, or English in a French app)
// Refused: every breach carries outcome_text, KIFF's words for its outcome in the Accept-Language KIFF has, on the list and on the single read
func TestEachBreachSaysWhatItIs(t *testing.T) {
	for _, c := range []struct {
		outcome mandate.Outcome
		en, de  string
	}{
		{mandate.OutcomePerActionExceeded, words.Of(words.EN).OverActionLimit, words.Of(words.DE).OverActionLimit},
		{mandate.OutcomeLimitReached, words.Of(words.EN).OverCardTotal, words.Of(words.DE).OverCardTotal},
		{mandate.OutcomeResourceOutside, words.Of(words.EN).NotCardResource, words.Of(words.DE).NotCardResource},
		{mandate.Outcome("outside"), words.Of(words.EN).OutsideCard, words.Of(words.DE).OutsideCard},
	} {
		for lang, want := range map[string]string{langEN: c.en, string(words.DE): c.de} {
			v := withHeldWords(map[string]any{"breaches": []map[string]any{{"outcome": string(c.outcome)}}}, mandate.Exception{ID: "e", Action: "refund"}, "https://app.kiff.dev", wordsIn(lang))
			if got := v["breaches"].([]map[string]any)[0]["outcome_text"]; got != want {
				t.Errorf("%s in %s: outcome_text %q, want %q", c.outcome, lang, got, want)
			}
		}
	}

	// Served: on the list and the single read, in the reader's language.
	at := time.Date(2026, 10, 29, 8, 0, 0, 0, time.UTC)
	sum := mandate.Quantity{Kind: mandate.KindSum, Parameter: "amount_cents"}
	store := mandate.NewMemoryStore()
	store.SetClock(func() time.Time { return at })
	if err := store.Issue(context.Background(), mandate.Mandate{ID: "mdt-r", TenantID: "t1", Subject: "claude",
		Grants:     []mandate.Grant{{Action: "refund", PerAction: []mandate.PerActionLimit{{Quantity: sum, Max: 4000}}}},
		Aggregates: []mandate.Aggregate{{Quantity: sum, Limit: 30000, Window: mandate.WindowCalendarDay}}}, "tester"); err != nil {
		t.Fatal(err)
	}
	expires := at.Add(10 * time.Minute)
	if err := store.SaveException(context.Background(), mandate.Exception{
		ID: "exc-total", TenantID: "t1", Subject: "claude", ProposalID: "p", Action: "refund", EntityID: "R-1", CreatedAt: at, ExpiresAt: &expires,
		Request: mandate.Request{Domain: "shop-us", Parameters: map[string]int64{"amount_cents": 3500}}, Status: mandate.ExceptionHeld,
		Breaches: []mandate.Breach{{MandateID: "mdt-r", Outcome: mandate.OutcomeLimitReached, Quantity: sum, Limit: 30000, Used: 28000, Draw: 3500}},
	}); err != nil {
		t.Fatal(err)
	}
	h := NewMandatesHandler(store, unitDomains{yaml: map[string]string{"shop-us": unitDomainYAML("shop-us", "USD", 2)}}, WithMandatesClock(func() time.Time { return at }))
	mux := http.NewServeMux()
	h.Register(mux)
	type breach struct {
		OutcomeText string `json:"outcome_text"`
	}
	type held struct {
		Breaches []breach `json:"breaches"`
	}
	read := func(path string, out any) {
		t.Helper()
		req := httptest.NewRequest(http.MethodGet, path, nil).WithContext(auth.WithIdentity(context.Background(), owner()))
		req.Header.Set("Accept-Language", "de")
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		if rec.Code != http.StatusOK {
			t.Fatalf("%s = %d: %s", path, rec.Code, rec.Body)
		}
		if err := json.Unmarshal(rec.Body.Bytes(), out); err != nil {
			t.Fatalf("%s: %v", path, err)
		}
	}
	want := words.Of(words.DE).OverCardTotal
	var one held
	read("/v1/me/card-exceptions/exc-total", &one)
	if len(one.Breaches) != 1 || one.Breaches[0].OutcomeText != want {
		t.Errorf("single read: %+v, want %q", one, want)
	}
	var list struct {
		Exceptions []held `json:"exceptions"`
	}
	read("/v1/me/card-exceptions", &list)
	if len(list.Exceptions) != 1 || len(list.Exceptions[0].Breaches) != 1 || list.Exceptions[0].Breaches[0].OutcomeText != want {
		t.Errorf("list: %+v, want %q", list, want)
	}
}
