package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/pages"
	"github.com/kiff/cloud/web/internal/session"
)

// preservedCard is a Card the form cannot edit (one action granted twice,
// in different states), with the lines KIFF serves for it in force.
func preservedCard() apiclient.Mandate {
	return apiclient.Mandate{ID: "card", Subject: "agent", Domain: "refund-control",
		Grants: []apiclient.MandateGrant{
			{Action: "AUTO_REFUND", EntityStates: []string{"PAID"}, PerActionMax: capOn("sum(amount)", 10000)},
			{Action: "AUTO_REFUND", EntityStates: []string{"DISPUTED"}, PerActionMax: capOn("sum(amount)", 50000)},
		},
		Aggregates: []apiclient.MandateAggregate{{Quantity: "sum(amount)", Limit: 500000, Window: "calendar_day"}},
		Lines:      []string{"KIFF line one: refunds a paid order up to €100", "KIFF line two: refunds a disputed order up to €500"},
	}
}

func renderForm(t *testing.T, v pages.CardNewView) string {
	t.Helper()
	v.Actions = []apiclient.DomainAction{{Name: "AUTO_REFUND"}}
	var b bytes.Buffer
	if err := pages.CardNew(v).Render(context.Background(), &b); err != nil {
		t.Fatal(err)
	}
	return b.String()
}

// The form shows a preserved Card in KIFF's words, the lines the API serves
// on the Card in force, and never words its grants itself (one wording
// source): no action code, "only when" or "at most … of" of its own.
func TestAPreservedCardIsShownInKIFFsLines(t *testing.T) {
	view := prefilled(t, preservedCard())
	if view.Form.PreservedGrants == "" {
		t.Fatalf("this Card's grants must be preserved: %+v", view.Form)
	}
	html := renderForm(t, view)
	for _, l := range preservedCard().Lines {
		if !strings.Contains(html, l) {
			t.Errorf("KIFF's line %q is not shown", l)
		}
	}
	// KIFF's lines word the whole Card in force (its ceiling, window and
	// expiry too), so they are labelled as the Card in force, not as the
	// kept actions, beside a ceiling the form may be changing.
	if i, j := strings.Index(html, "The Card in force reads:"), strings.Index(html, preservedCard().Lines[0]); i < 0 || j < i {
		t.Error("KIFF's lines must come under \"The Card in force reads:\"")
	}
	for _, own := range []string{"AUTO_REFUND · only when", "at most 10000 of sum(amount)"} {
		if strings.Contains(html, own) {
			t.Errorf("the form words the grants itself: %q", own)
		}
	}
}

// Unread lines are said to be unread; the form never falls back to its own
// wording of the grants.
func TestAPreservedCardWithNoLinesSaysSo(t *testing.T) {
	card := preservedCard()
	card.Lines = nil
	view := prefilled(t, card)
	html := renderForm(t, view)
	if !strings.Contains(html, "can’t be shown just now") {
		t.Error("a preserved Card with no lines must say its terms could not be read")
	}
	if strings.Contains(html, "AUTO_REFUND · only when") || strings.Contains(html, "at most 10000 of") {
		t.Error("the form fell back to wording the grants itself")
	}
}

// A refused change comes back from the POST with the grants it posted but no
// lines: the form reads them again from the Card in force.
func TestARefusedChangeShowsTheCardInKIFFsLinesAgain(t *testing.T) {
	card := preservedCard()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/v1/me/mandates":
			_ = json.NewEncoder(w).Encode(map[string]any{"mandates": []apiclient.Mandate{card}})
		case "/v1/me/domains":
			_ = json.NewEncoder(w).Encode(map[string]any{"domains": []map[string]string{{"name": "refund-control"}}})
		case "/v1/me/domains/refund-control":
			_ = json.NewEncoder(w).Encode(map[string]any{"name": "refund-control", "actions": []map[string]string{{"name": "AUTO_REFUND"}}})
		default:
			http.NotFound(w, r)
		}
	}))
	t.Cleanup(srv.Close)
	api, err := apiclient.NewSessionAwareWithTransport(srv.URL, 0, srv.Client().Transport)
	if err != nil {
		t.Fatal(err)
	}
	h := NewDashboardHandler(api, nil, StaticBearerSource(), nil)
	grants, _ := json.Marshal(card.Grants)
	view := pages.CardNewView{Form: pages.MandateFormValues{ID: "card", PreservedGrants: string(grants)}, SelectedDomain: "refund-control", Rejected: "refused"}
	rec := httptest.NewRecorder()
	h.renderCardForm(rec, httptest.NewRequest("POST", "/cards", nil), session.Session{Bearer: "b"}, view)
	for _, l := range card.Lines {
		if !strings.Contains(rec.Body.String(), l) {
			t.Errorf("after a refusal, KIFF's line %q is not shown again", l)
		}
	}
}
