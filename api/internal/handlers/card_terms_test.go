package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/cardwords"
)

// Invariant: every figure, address and scope a Card holds is a line among those the apps draw in place of the Card's own
// Category: authority
// Attack: a Card moves up to €150 a time and €2,000 a day, sends only to one address, or delivers to one, and its person reads "Money: goes ahead" and signs
// Refused: each term the Card's own lines say is there, word for word, in the preview, in the draft and in the person's language, in the group where its calls go
func TestEachTermOfACardIsReadBeforeItsSigned(t *testing.T) {
	t.Parallel()
	tools := classedTools{"refund": {Class: "money", Known: true, HandsOutRead: true, Amount: "amount_cents", AmountUnit: "EUR"},
		"update_note": {Class: "write", Known: true, HandsOutRead: true}}
	r := newDraftRigOn(t, stubDomainSource{yaml: strings.Replace(linesYAML, "  - name: update_note\n", "  - name: update_note\n    parameters:\n      - name: to\n        type: string\n", 1)}, WithMandatesToolTitles(tools))
	pay := card("rae-refund", "rae")
	pay["on_exceed"], pay["hold_expiry"] = "owner", "2h"
	pay["grants"].([]map[string]any)[0]["opens"] = []map[string]any{{"class": "money"}}
	note := map[string]any{"id": "rae-note", "subject": "rae", "domain": "gateway", "on_exceed": "refuse",
		"grants":     []map[string]any{{"action": "update_note", "resources": map[string]any{"parameter": "to", "values": []string{"ana@example.com"}}}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 3, "window": "calendar_day"}}}
	body := map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{pay, note}}
	limits := func(v map[string]any) []string {
		var out []string
		for _, l := range v["category_lines"].([]any) {
			if l := l.(map[string]any); l["category"] == "limit" {
				out = append(out, l["group"].(string)+": "+l["words"].(string))
			}
		}
		return out
	}
	agent := agentKey("setup-agent", "")
	read := doIn(t, r.mux, agent, "en", http.MethodPost, "/v1/me/agent-drafts/preview", body)
	want := []string{"asks_first: refund: up to €150 each; more asks you first", "asks_first: refund: €2,000 in total a day, UTC, then it asks you",
		"asks_first: A call that asks you is refused if you don't answer within 2 hours", "goes_ahead: update note · only to: ana@example.com",
		"cant: update note: 3 calls a day, UTC, then calls are refused"}
	if got := limits(read); !slices.Equal(got, want) {
		t.Fatalf("the preview:\n%q\nwant\n%q", got, want)
	}
	const byCard = `{"rae-note":["update note · only to: ana@example.com","update note: 3 calls a day, UTC, then calls are refused"],` +
		`"rae-refund":["refund: up to €150 each; more asks you first","refund: €2,000 in total a day, UTC, then it asks you","A call that asks you is refused if you don't answer within 2 hours"]}`
	if by, _ := json.Marshal(read["terms"]); string(by) != byCard {
		t.Fatalf("the preview's terms by Card: %s", by)
	}
	code, d := r.submit(agent, body)
	if code != http.StatusCreated {
		t.Fatalf("%d %v", code, d)
	}
	path := "/v1/me/agent-drafts/" + d["id"].(string)
	for _, lang := range []string{"en", "de", "ja"} {
		v := doIn(t, r.mux, admin(), lang, http.MethodGet, path, nil)
		all := v["category_lines"].([]any)
		if last := all[len(all)-1].(map[string]any); last["category"] != "closed" {
			t.Errorf("%s: what KIFF says of everything else isn't last: %v", lang, last)
		}
		said := strings.Join(limits(v), "\n")
		if lang == "en" && !slices.Equal(limits(v), want) {
			t.Errorf("the draft: %q", said)
		}
		if lang == "en" {
			if by, _ := json.Marshal(v["terms"]); string(by) != byCard {
				t.Errorf("the draft's terms by Card: %s", by)
			}
		}
		for _, c := range v["cards"].([]any) {
			for _, l := range c.(map[string]any)["lines"].([]any) {
				if l := l.(string); strings.ContainsAny(l, "0123456789@") && !strings.Contains(said, l) {
					t.Errorf("%s: %q is on the Card and not among the lines", lang, l)
				}
			}
		}
	}
}

// Invariant: a draft says each Card's terms by its Card, in the words drawn, and says none for a Card KIFF drew no lines for
// Category: authority
// Attack: whoever takes the person's yes reads "all there" of a Card whose lines couldn't be written, or loses one of two Cards that say the same thing
// Refused: that Card isn't named, a Card with no term of its own has an empty list, two alike each keep theirs, and with nothing drawn there is no list at all
func TestTheTermsOfADraftAreSaidByCard(t *testing.T) {
	cards := []map[string]any{{"id": "a", "lines": []string{"Read", "3 calls a day"}}, {"id": "b", "lines": []string{"Add", "3 calls a day"}},
		{"id": "bare", "lines": []string{"Look"}}, {"id": "unworded"}}
	terms := []cardTerm{{Said: cardwords.Said{Words: "3 calls a day"}, card: "a", asks: true}, {Said: cardwords.Said{Words: "3 calls a day"}, card: "b", asks: true}}
	v := map[string]any{"category_lines": []map[string]any{{"category": "read"}}}
	withTermsByCard(v, cards, terms)
	if by, _ := json.Marshal(v["terms"]); string(by) != `{"a":["3 calls a day"],"b":["3 calls a day"],"bare":[]}` {
		t.Errorf("by Card: %s", by)
	}
	none := map[string]any{}
	if withTermsByCard(none, cards, terms); none["terms"] != nil {
		t.Errorf("nothing drawn: %v", none["terms"])
	}
}
