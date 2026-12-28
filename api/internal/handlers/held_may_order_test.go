package handlers

import (
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: whoever is asked about a press that may place an order reads that it may, and the page's total, in their language
// Category: what a yes is given to
// Attack: the card says "may_place_an_order: 15.00 EUR", or that KIFF can't tell what the step does, and its person says yes to an order they never read
// Refused: the sentence stands where every app says why the call waits; the raw word is gone where it's said, and stays where KIFF can't say it
func TestAPressThatMayPlaceAnOrderSaysSoOnItsCard(t *testing.T) {
	const act = "browse_act_k3x9"
	call := func(said string) string {
		return `{"url":"https://shop.example/address","steps":[{"fill":"f1","label":"Street","submits":false,"value":"12 rue Haute"},{"click":"c1","label":"Continue","submits":true` + said + `}]}`
	}
	view := func(lang, action, args string, req mandate.Request) (reason, whole string) {
		req.Action = action
		w := wordsIn(lang)
		v := withHeldWords(map[string]any{"arguments": json.RawMessage(args), "breaches": []map[string]any{askBreach(words.OwnerAskUnknownMoney)}},
			mandate.Exception{ID: "e", Action: action, Request: req, Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}}, "https://app.example", w)
		b, err := json.Marshal(map[string]any{"arguments": v["arguments"], "details": v["details"], "reason_text": v["reason_text"]})
		if err != nil {
			t.Fatal(err)
		}
		return v["reason_text"].(string), string(b)
	}
	const eur, none = `,"may_place_an_order":"15.00 EUR"`, `,"may_place_an_order":"no total on the page"`
	for name, c := range map[string]struct{ lang, said, want string }{
		"English":             {"en", eur, "This step may place an order for €15.00, the total the page shows."},
		"German":              {"de", eur, "Dieser Schritt kann eine Bestellung über 15,00\u00a0€ aufgeben, den Gesamtbetrag, den die Seite zeigt."},
		"a currency of whole": {"en", `,"may_place_an_order":"1500 JPY"`, "This step may place an order for ¥1,500, the total the page shows."},
		"no total":            {"en", none, wordsIn("en").MayOrder("")},
		"no total, in Dutch":  {"nl", none, wordsIn("nl").MayOrder("")},
	} {
		reason, whole := view(c.lang, act, call(c.said), mandate.Request{})
		if reason != c.want {
			t.Errorf("%s: %q, want %q", name, reason, c.want)
		}
		if strings.Contains(whole, "may_place_an_order") || strings.Contains(whole, "no total on the page") || !strings.Contains(whole, "Continue") || !strings.Contains(whole, "12 rue Haute") {
			t.Errorf("%s: %s", name, whole)
		}
	}
	// A step that sends its form to another site says where too.
	if reason, _ := view("en", act, call(eur), mandate.Request{FormTo: "https://pay.example", FormFrom: "https://shop.example"}); !strings.HasPrefix(reason, wordsIn("en").MayOrder("€15.00")+" ") || !strings.Contains(reason, "pay.example") {
		t.Errorf("to another site: %q", reason)
	}
	// What KIFF can't read as a page's total stays whole, and is said by nobody's word.
	for name, c := range map[string]struct{ action, said string }{
		"another word":          {act, `,"may_place_an_order":"nothing at all"`},
		"a sum and a word":      {act, `,"may_place_an_order":"15.00 EUR only"`},
		"no currency":           {act, `,"may_place_an_order":"15.00"`},
		"an unknown currency":   {act, `,"may_place_an_order":"15.00 ZZZ"`},
		"below nothing":         {act, `,"may_place_an_order":"-15.00 EUR"`},
		"more places than it's": {act, `,"may_place_an_order":"15.001 EUR"`},
		"not a text":            {act, `,"may_place_an_order":true`},
		"another tool":          {"run_steps", eur},
	} {
		reason, whole := view("en", c.action, call(c.said), mandate.Request{})
		if strings.Contains(reason, "place an order") || !strings.Contains(whole, "may_place_an_order") {
			t.Errorf("%s: %q in %s", name, reason, whole)
		}
	}
	two := `{"steps":[{"click":"c1","may_place_an_order":"15.00 EUR"},{"click":"c2","may_place_an_order":"3.00 EUR"}]}`
	if reason, whole := view("en", act, two, mandate.Request{}); strings.Contains(reason, "place an order") || strings.Count(whole, "15.00 EUR") == 0 || strings.Count(whole, "3.00 EUR") == 0 {
		t.Errorf("two in one call: %q in %s", reason, whole)
	}
}

// The apps' list and one held call say it, and what's kept and decided on is the step as it was sent.
func TestTheAppsSayThatAPressMayPlaceAnOrder(t *testing.T) {
	const whole = `{"url":"https://shop.example/address","steps":[{"click":"c1","label":"Continue","submits":true,"may_place_an_order":"15.00 EUR"}]}`
	store := mandate.NewMemoryStore()
	e := mandate.Exception{ID: "exc-order", TenantID: "t1", ProposalID: "tc-order", Action: "browse_act_k3x9", Subject: "shop", CreatedAt: time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC),
		Request: mandate.Request{Domain: "gateway"}, Status: mandate.ExceptionHeld}
	if err := store.SaveException(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	rec := &outcomeAndArgs{args: map[string]json.RawMessage{"tc-order": json.RawMessage(whole)}}
	mux := http.NewServeMux()
	NewMandatesHandler(store, nil, WithMandatesToolOutcomes(rec)).Register(mux)
	for _, path := range []string{"/v1/me/card-exceptions", "/v1/me/card-exceptions/exc-order"} {
		body := do(t, mux, owner(), http.MethodGet, path, nil).Body.String()
		if !strings.Contains(body, "This step may place an order for €15.00, the total the page shows.") || strings.Contains(body, "may_place_an_order") {
			t.Errorf("%s: %s", path, body)
		}
	}
	if string(rec.args["tc-order"]) != whole {
		t.Errorf("the record changed: %s", rec.args["tc-order"])
	}
}
