package handlers

import (
	"net/http"
	"slices"
	"strings"
	"testing"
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
	want := []string{"asks_first: refund: up to €150 each; more asks you first", "asks_first: €2,000 in total a day, then it asks you",
		"asks_first: A call that asks you is refused if you don't answer within 2 hours", "goes_ahead: update note · only to: ana@example.com",
		"cant: 3 calls a day, then calls are refused"}
	if got := limits(read); !slices.Equal(got, want) {
		t.Fatalf("the preview:\n%q\nwant\n%q", got, want)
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
		for _, c := range v["cards"].([]any) {
			for _, l := range c.(map[string]any)["lines"].([]any) {
				if l := l.(string); strings.ContainsAny(l, "0123456789@") && !strings.Contains(said, l) {
					t.Errorf("%s: %q is on the Card and not among the lines", lang, l)
				}
			}
		}
	}
}
