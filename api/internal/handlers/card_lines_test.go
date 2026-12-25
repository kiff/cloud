package handlers

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/words"
)

// A draft says each Card's lines in the owner's words, KIFF's own, so no app
// builds them: the tool's title, the cap in its unit, the
// totals; and its title by the name it was submitted with.
func TestAgentDraftSaysItsCardsLines(t *testing.T) {
	r := newDraftRig(t, WithMandatesToolTitles(fakeTitles{"refund": "Refund a payment"}))
	c := card("rae-refund", "rae")
	c["aggregates"] = append(c["aggregates"].([]map[string]any), map[string]any{"quantity": "count", "limit": 20, "window": "calendar_day"})
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Stripe refunds", "cards": []any{c}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	// A new Card holds for the owner past its limits: each line says it asks.
	want := []string{"Refund a payment: up to €150 each; more asks you first", "€2,000 in total a day, UTC, then it asks you", "20 calls a day, UTC, then it asks you", "A call that asks you is refused if you don't answer within 10 minutes"}
	check := func(where string, v map[string]any) {
		t.Helper()
		if v["card_title"] != "Stripe refunds' Card" {
			t.Errorf("%s: card_title = %v", where, v["card_title"])
		}
		shown := v["cards"].([]any)[0].(map[string]any)
		if shown["on_exceed"] != "owner" {
			t.Errorf("%s: on_exceed = %v", where, shown["on_exceed"])
		}
		var got []string
		for _, l := range shown["lines"].([]any) {
			got = append(got, l.(string))
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: lines = %q, want %q", where, got, want)
		}
	}
	check("submit", d)
	rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+d["id"].(string), nil)
	var got map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	check("read", got)
}

// KIFF's safety ceiling on a drafted Card is said in words, never as a count
// (no call counts shown, d-2026-12-09-owner-protect-job; a stop the person
// never set is still said, d-2026-12-05-send-words-shown), and its origin
// stays on the Card's terms the owner signs, so it's still enforced and
// still KIFF's.
func TestAgentDraftSaysKIFFsSafetyStopInWords(t *testing.T) {
	r := newDraftRig(t, WithMandatesToolTitles(classedTools{"refund": {Class: "read", Known: true, HandsOutRead: true}}))
	c := card("rae-refund", "rae")
	c["aggregates"] = []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Stripe refunds", "cards": []any{c}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	shown := d["cards"].([]any)[0].(map[string]any)
	var got []string
	for _, l := range shown["lines"].([]any) {
		got = append(got, l.(string))
	}
	want := []string{"refund: up to €150 each; more asks you first", words.Of(words.EN).KiffStopAsks, "A call that asks you is refused if you don't answer within 10 minutes"}
	if !slices.Equal(got, want) {
		t.Errorf("lines = %q, want %q", got, want)
	}
	aggs := shown["aggregates"].([]any)
	if g := aggs[len(aggs)-1].(map[string]any); g["origin"] != "guard" {
		t.Errorf("the guard's origin isn't on the Card: %v", g)
	}
	// A guard that isn't KIFF's figure is refused: a draft can't mark its own count as KIFF's.
	c = card("rae-refund", "rae")
	c["aggregates"] = []map[string]any{{"quantity": "count", "limit": 200, "window": "calendar_day", "origin": "guard"}}
	if code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Stripe refunds", "cards": []any{c}}); code != http.StatusBadRequest {
		t.Fatalf("a guard of 200: %d %v", code, d)
	}
}

// Two grants that read alike, on two Cards the owner confirms together, each
// add their action in words, and so do the terms a Card has now.
func TestCardLinesTellAlikeToolsApart(t *testing.T) {
	a := map[string]any{"grants": []any{map[string]any{"action": "refund", "title": "Write Stripe API data",
		"per_action_max": []any{map[string]any{"quantity": "sum(amount)", "max": float64(4000), "unit": "USD", "scale": 2}}}},
		"current": map[string]any{"grants": []any{map[string]any{"action": "refund", "title": "Write Stripe API data"}}}}
	b := map[string]any{"grants": []any{map[string]any{"action": "x9k2ab_capture", "title": "Write Stripe API data"}},
		"aggregates": []any{map[string]any{"quantity": "count", "limit": float64(1), "window": "calendar_day"}}}
	withLines([]map[string]any{a, b}, cardTools{}, false, wordsIn(langEN))
	if got := a["lines"].([]string); !slices.Equal(got, []string{"Write Stripe API data · refund: up to $40 each; more is refused"}) {
		t.Errorf("first: %q", got)
	}
	if got := b["lines"].([]string); !slices.Equal(got, []string{"Write Stripe API data · capture", "Write Stripe API data · capture: 1 call a day, UTC, then calls are refused"}) {
		t.Errorf("second: %q", got)
	}
	if got := a["current"].(map[string]any)["lines"].([]string); !slices.Equal(got, []string{"Write Stripe API data · refund"}) {
		t.Errorf("now: %q", got)
	}
	if cardTitle("", "", wordsIn(langEN)) != "The taf's Card" || cardTitle("Rae", "", wordsIn(langEN)) != "Rae's Card" {
		t.Errorf("titles: %q, %q", cardTitle("", "", wordsIn(langEN)), cardTitle("Rae", "", wordsIn(langEN)))
	}
}

// A grant's scope reaches its line from the Card as shown, a draft's body
// (values as []any) and mandateView's (values as []string) alike, so every
// app shows who a mail may go to before the owner signs.
func TestCardLinesShowAGrantsScope(t *testing.T) {
	body := map[string]any{"grants": []any{map[string]any{"action": "door_send_x1", "title": "Send an email",
		"resources": map[string]any{"parameter": "to", "values": []any{"sandbox-operator@desk.example"}}}},
		"current": map[string]any{"grants": []any{map[string]any{"action": "door_send_x1", "title": "Send an email",
			"resources": map[string]any{"parameter": "to", "values": []string{"a@x.example", "b@y.example"}}}}}}
	withLines([]map[string]any{body}, cardTools{}, false, wordsIn(langEN))
	if got := body["lines"].([]string); !slices.Equal(got, []string{"Send an email · only to: sandbox-operator@desk.example"}) {
		t.Errorf("draft: %q", got)
	}
	if got := body["current"].(map[string]any)["lines"].([]string); !slices.Equal(got, []string{"Send an email · only to: a@x.example, b@y.example"}) {
		t.Errorf("in force: %q", got)
	}
}

// A total in a window KIFF has no words for is refused at submit: the owner
// never signs a guessed line.
func TestAgentDraftRefusesAWindowWithoutWords(t *testing.T) {
	r := newDraftRig(t)
	c := card("rae-refund", "rae")
	c["aggregates"] = []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_week"}}
	if code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{c}}); code != http.StatusBadRequest {
		t.Fatalf("submit: %d %v, want 400", code, d)
	}
}

// A preview reads as the submitted draft would: the same
// card_title and lines, from the person's session, and nothing is stored,
// confirmed or given a claim secret.
func TestAgentDraftPreviewReadsAsTheDraftWould(t *testing.T) {
	r := newDraftRig(t, WithMandatesToolTitles(fakeTitles{"refund": "Refund a payment"}))
	body := map[string]any{"agent_id": "rae", "label": "Stripe refunds", "cards": []any{card("rae-refund", "rae")}}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", body)
	if rr.Code != http.StatusOK {
		t.Fatalf("preview: %d %s", rr.Code, rr.Body.String())
	}
	var got map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &got)
	if got["card_title"] != "Stripe refunds' Card" {
		t.Errorf("card_title = %v", got["card_title"])
	}
	for _, k := range []string{"id", "claim_secret", "status", "version"} {
		if _, ok := got[k]; ok {
			t.Errorf("a preview has no %s: %v", k, got[k])
		}
	}
	lines := got["cards"].([]any)[0].(map[string]any)["lines"].([]any)
	if len(lines) == 0 || lines[0] != "Refund a payment: up to €150 each; more asks you first" {
		t.Errorf("lines = %v", lines)
	}
	list := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts", nil)
	if strings.Contains(list.Body.String(), "drf_") {
		t.Errorf("a preview stored a draft: %s", list.Body.String())
	}
	// Checked as a submit is: a window without words is refused.
	bad := card("rae-refund", "rae")
	bad["aggregates"] = []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_week"}}
	if rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", map[string]any{"agent_id": "rae", "cards": []any{bad}}); rr.Code != http.StatusBadRequest {
		t.Errorf("bad window: %d, want 400", rr.Code)
	}
}

// Each draft Card says what happens past its limits, as it would be issued,
// and its lines say it: the draft's own policy; else, on a revision, the
// Card in force's, since leaving it out keeps it; else the owner's.
func TestAgentDraftSaysWhatHappensPastTheLimits(t *testing.T) {
	r := newDraftRig(t)
	c := card("rae-refund", "rae")
	c["on_exceed"] = "refuse"
	c["aggregates"] = []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{c}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	shown := d["cards"].([]any)[0].(map[string]any)
	if shown["on_exceed"] != "refuse" || !slices.Contains(shown["lines"].([]any), any("Each call is refused")) {
		t.Errorf("refuse: %v %v", shown["on_exceed"], shown["lines"])
	}

	c["on_exceed"] = "owner"
	_, d = r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{c}})
	shown = d["cards"].([]any)[0].(map[string]any)
	if shown["on_exceed"] != "owner" || !slices.Contains(shown["lines"].([]any), any("Each call asks you first")) {
		t.Errorf("owner: %v %v", shown["on_exceed"], shown["lines"])
	}
}

// A revision that leaves on_exceed out keeps the Card in force's, and reads so.
func TestAgentDraftRevisionKeepsTheCardsPolicy(t *testing.T) {
	r := newDraftRig(t)
	c := card("rae-refund", "rae")
	c["on_exceed"] = "refuse"
	if code, d := r.submit(admin(), map[string]any{"agent_id": "rae", "cards": []any{c}}); code != http.StatusCreated || d["status"] != "confirmed" {
		t.Fatalf("start rae: %d %v", code, d)
	}
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "cards": []any{cardMax("rae-refund", "rae", 30000)}})
	if code != http.StatusCreated || d["revision"] != true {
		t.Fatalf("revision: %d %v", code, d)
	}
	shown := d["cards"].([]any)[0].(map[string]any)
	if shown["on_exceed"] != "refuse" {
		t.Errorf("revision: on_exceed = %v, want the Card in force's", shown["on_exceed"])
	}
	for _, l := range shown["lines"].([]any) {
		if strings.Contains(l.(string), "asks you") {
			t.Errorf("a refusing Card says it asks: %q", l)
		}
	}
	if cur := shown["current"].(map[string]any); cur["on_exceed"] != "refuse" {
		t.Errorf("current: on_exceed = %v", cur["on_exceed"])
	}
}

// A Card KIFF can't word in one of its languages is refused at submit, naming
// what can't be worded and in which language, so no draft is stored to be shown
// with no lines and signed unread. A Card that words in all 8 passes.
func TestADraftKIFFCantWordIsRefused(t *testing.T) {
	good := `{"grants":[{"action":"door_send_x1","opens":[{"class":"irreversible"}],"resources":{"parameter":"to","values":["operator@desk.example"]}}],` +
		`"aggregates":[{"quantity":"count","limit":0,"window":"calendar_day"}],"on_exceed":"owner"}`
	if why := unworded(json.RawMessage(good)); why != "" {
		t.Fatalf("a door Card KIFF words: %q", why)
	}
	c := shownCard(map[string]any{"grants": []any{map[string]any{"action": "door_send_x1", "resources": map[string]any{"parameter": "to", "values": []any{"operator@desk.example"}}}}}, cardTools{})
	if lines, err := wordCard(c, cardwords.Alike(c.Grants), words.Of(words.EN)); err != nil || !strings.Contains(strings.Join(lines, "\n"), "operator@desk.example") {
		t.Fatalf("the scope is on the Card the lock words: %q %v", lines, err)
	}
	for card, want := range map[string]string{
		`{"grants":[{"action":"a_x1","opens":[{"class":"teleport"}]}]}`:                                     `an opening of class "teleport", which KIFF has no words for`,
		`{"grants":[{"action":"a_x1"}],"aggregates":[{"quantity":"count","limit":1,"window":"fortnight"}]}`: `window "fortnight"`,
		// The scope line (resources) is worded too: a scope with nothing on it has no line, so it's refused.
		`{"grants":[{"action":"door_send_x1","resources":{"parameter":"to","values":[]}}]}`: `a scope on "to" with no values`,
	} {
		why := unworded(json.RawMessage(card))
		if !strings.Contains(why, "KIFF can't word this Card in en") || !strings.Contains(why, want) {
			t.Errorf("%s: %q, want it to name %q", card, why, want)
		}
	}
}

// The lock through the one path every draft's Cards take: a Card KIFF's
// validation lets through but can't word is refused at submit, with the
// reason, and nothing is stored. Today no Card that validates fails to word,
// so the test makes one by failing the wording in one language.
func TestADraftKIFFCantWordIsRefusedAtSubmit(t *testing.T) {
	r := newDraftRig(t, WithMandatesToolTitles(fakeTitles{"refund": "Refund a payment"}))
	real := wordCard
	t.Cleanup(func() { wordCard = real })
	wordCard = func(c cardwords.Card, alike map[string]bool, w *words.Words) ([]string, error) {
		if w == words.Of(words.PL) {
			return nil, errors.New("a word KIFF has no Polish for")
		}
		return real(c, alike, w)
	}
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Stripe refunds", "cards": []any{card("rae-refund", "rae")}})
	if code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(d["error"]), "card 0: KIFF can't word this Card in pl") || !strings.Contains(fmt.Sprint(d["error"]), "a word KIFF has no Polish for") {
		t.Fatalf("submit: %d %v", code, d)
	}
	rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts", nil)
	if strings.Contains(rr.Body.String(), "Stripe refunds") {
		t.Fatalf("a refused draft was stored: %s", rr.Body.String())
	}
	if why := unworded(json.RawMessage(`[1, 2]`)); !strings.Contains(why, "can't read this Card") {
		t.Fatalf("a Card that isn't an object: %q", why)
	}
}

// A total that a draft leaves as it is reads the same on the Card in force and on the draft's, or its person sees a change
// where there's none.
func TestAnUnchangedTotalReadsTheSameBeforeAndAfter(t *testing.T) {
	terms := func() map[string]any {
		return map[string]any{"grants": []any{map[string]any{"action": "refund", "title": "Refund"}}, "aggregates": []any{map[string]any{"quantity": "count", "limit": float64(3), "window": "calendar_day"}}}
	}
	changed, beside := terms(), map[string]any{"grants": []any{map[string]any{"action": "add_note", "title": "Add a note"}}}
	changed["current"] = terms()
	withLines([]map[string]any{changed, beside}, cardTools{}, false, wordsIn(langEN))
	want := []string{"Refund", "Refund: 3 calls a day, UTC, then calls are refused"}
	if now, was := changed["lines"].([]string), changed["current"].(map[string]any)["lines"].([]string); !slices.Equal(now, want) || !slices.Equal(was, want) {
		t.Errorf("now %q, was %q", now, was)
	}
	// So where the tool beside it has the same name, and each says its action too.
	alike := map[string]any{"grants": []any{map[string]any{"action": "shop_b_refund", "title": "Refund"}}}
	withLines([]map[string]any{changed, alike}, cardTools{}, false, wordsIn(langEN))
	if now, was := changed["lines"].([]string), changed["current"].(map[string]any)["lines"].([]string); !slices.Equal(now, was) || now[0] == "Refund" {
		t.Errorf("beside one of its name, now %q, was %q", now, was)
	}
}
