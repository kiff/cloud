package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// Each row of a Card's history carries KIFF's lines for the Card as it stood
// after that change, so the owner's history says each change in the words
// every screen uses, never in the reader's own (one wording source).
func TestEachRevisionCarriesKIFFsLinesForItsOwnTerms(t *testing.T) {
	mux, store := mandatesServer(t, owner())
	ctx := context.Background()
	card := func(limit int64) mandate.Mandate {
		return mandate.Mandate{
			ID: "mdt-1", TenantID: "t1", Subject: "agent://a",
			Grants:     []mandate.Grant{{Action: "REFUND_INVOICE"}},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: limit, Window: mandate.WindowCalendarDay}},
		}
	}
	if err := store.Issue(ctx, card(5), "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := store.Issue(ctx, card(20), "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	rec := do(t, mux, owner(), http.MethodGet, "/v1/me/mandates/mdt-1/statement", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Revisions []struct {
			Lines []string `json:"lines"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Revisions) != 2 {
		t.Fatalf("want two revisions, got %d", len(body.Revisions))
	}
	first, second := strings.Join(body.Revisions[0].Lines, " | "), strings.Join(body.Revisions[1].Lines, " | ")
	if first == "" || second == "" {
		t.Fatalf("every revision must carry KIFF's lines: %q, %q", first, second)
	}
	if !strings.Contains(first, "5") || strings.Contains(first, "20") {
		t.Errorf("the first revision's lines must say its own total of 5: %q", first)
	}
	if !strings.Contains(second, "20") {
		t.Errorf("the second revision's lines must say its own total of 20: %q", second)
	}
}

// Each row's lines say that revision's own on_exceed: a Card that refused
// work outside it, then held it for the owner, reads so row by row. The
// lines are the only place the history says it.
func TestEachRevisionsLinesSayItsOwnOnExceed(t *testing.T) {
	mux, store := mandatesServer(t, owner())
	ctx := context.Background()
	card := func(onExceed string) mandate.Mandate {
		return mandate.Mandate{
			ID: "mdt-1", TenantID: "t1", Subject: "agent://a", OnExceed: onExceed,
			Grants:     []mandate.Grant{{Action: "REFUND_INVOICE"}},
			Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 5, Window: mandate.WindowCalendarDay}},
		}
	}
	if err := store.Issue(ctx, card(mandate.OnExceedRefuse), "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	if err := store.Issue(ctx, card(mandate.OnExceedOwner), "owner@example.com"); err != nil {
		t.Fatal(err)
	}
	rec := do(t, mux, owner(), http.MethodGet, "/v1/me/mandates/mdt-1/statement", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var body struct {
		Revisions []struct {
			Lines []string `json:"lines"`
		} `json:"revisions"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Revisions) != 2 {
		t.Fatalf("want two revisions, got %d", len(body.Revisions))
	}
	// The wait line ("…is refused if you don't answer…") says how long an ask waits, not the Card's policy: read without it.
	policy := func(ls []string) string {
		return strings.Join(slices.DeleteFunc(slices.Clone(ls), func(l string) bool { return strings.Contains(l, "answer within") }), " | ")
	}
	first, second := policy(body.Revisions[0].Lines), policy(body.Revisions[1].Lines)
	if first == second {
		t.Fatalf("a refusing revision and an asking one read the same: %q", first)
	}
	if !strings.Contains(first, "refused") {
		t.Errorf("the first revision refused work outside it, and its lines must say so: %q", first)
	}
	if strings.Contains(second, "refused") {
		t.Errorf("the second revision holds work for the owner, not refuses it: %q", second)
	}
}
