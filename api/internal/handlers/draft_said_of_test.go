package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// Invariant: what an owner says of a tool goes on the Card by their own yes alone, of the tool they read, with KIFF's stop beside it
// Category: authority
// Attack: a drafter writes it for them; it's given with no kind, for a tool whose digest isn't there, by a tap in place of the approval
// key, or read of one tool and signed of another
// Refused: each is, and nothing is issued; the preview says what the yes will sign, and the confirm signs that
func TestTheOwnersWholeWordIsPickedInTheOneYes(t *testing.T) {
	of := "sha256:" + strings.Repeat("c3", 32)
	tools := classedTools{"refund": tooloutcome.ToolClass{Class: "irreversible", Unknown: true, Floor: "irreversible", SaidOf: of, HandsOutRead: true}}
	r := newDraftRig(t, WithMandatesToolTitles(tools))
	code, d := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{card("rae-refund", "rae")}})
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	id, version := d["id"].(string), d["version"].(string)
	theirs := card("rae-other", "rae")
	g := theirs["grants"].([]map[string]any)[0]
	g["kind"], g["kind_from"], g["said_of"] = "write", "person", of
	theirs["aggregates"] = append(theirs["aggregates"].([]map[string]any), map[string]any{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"})
	if code, out := r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{theirs}}); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "only its owner says") {
		t.Fatalf("a drafter says it for them: %d %v", code, out)
	}
	view := func(query string) (int, map[string]any) {
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+id+query, nil)
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	grant := func(v map[string]any) map[string]any {
		return jsonObjects(v["cards"].([]any)[0].(map[string]any)["grants"])[0]
	}
	asked := func(v map[string]any) string {
		q, _ := grant(v)["may_say_alone"].(map[string]any)
		return fmt.Sprint(q["ask"], "|", q["nobody"], "|", q["yes"], "|", q["unknown"])
	}
	if _, v := view(""); !strings.HasPrefix(asked(v), "Can anyone but you see what “") || !strings.HasSuffix(asked(v), "|Nobody else|Yes|I don't know") || grant(v)["said_of"] != nil {
		t.Fatalf("the tool isn't offered as theirs to say: %v", grant(v))
	}
	// A kind of write alone is below what KIFF lets them sign of a verb it doesn't know.
	if code, v := view("?kind=refund:write&alone=refund"); code != http.StatusOK || grant(v)["said_of"] != of || grant(v)["said_stands"] != true || grant(v)["gate"] != "none" {
		t.Fatalf("the preview with their word: %d %v", code, v)
	}
	_, v := view("?kind=refund:write&alone=refund")
	shown := v["cards"].([]any)[0].(map[string]any)
	said, _ := shown["kinds_said"].(string)
	if l := fmt.Sprint(shown["lines"]); !strings.Contains(l, "only changes something, and that nobody else sees what it does. It runs on its own, for this job. If one of its calls carries a sum of money, it asks you first.") || strings.Contains(l, "can be undone") {
		t.Errorf("the Card doesn't say what's kept of their word: %s", l)
	}
	stop := false
	for _, a := range jsonObjects(shown["aggregates"]) {
		stop = stop || a["origin"] == "guard"
	}
	if said == "" || !stop {
		t.Fatalf("the preview says kinds_said %q, and shows KIFF's stop: %v", said, stop)
	}
	confirm := func(as func(t *testing.T, h *http.ServeMux, id string, body map[string]any) int, body map[string]any) int {
		t.Helper()
		body["version"] = version
		return as(t, r.mux, id, body)
	}
	key := func(t *testing.T, h *http.ServeMux, id string, body map[string]any) int {
		return doApproved(t, h, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", body).Code
	}
	tap := func(t *testing.T, h *http.ServeMux, id string, body map[string]any) int {
		return do(t, h, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", body).Code
	}
	kinds, read := map[string]string{"refund": "write"}, map[string]string{"rae-refund": said}
	for name, c := range map[string]struct {
		as   func(t *testing.T, h *http.ServeMux, id string, body map[string]any) int
		body map[string]any
	}{
		"their kind with no word on who sees it": {key, map[string]any{"kinds": kinds, "kinds_said": read}},
		"the word with no kind":                  {key, map[string]any{"alone": []string{"refund"}}},
		"the word beside another kind":           {key, map[string]any{"kinds": map[string]string{"refund": "irreversible"}, "alone": []string{"refund"}, "kinds_said": read}},
		"a tool the draft doesn't have":          {key, map[string]any{"kinds": map[string]string{"other": "write"}, "alone": []string{"other"}, "kinds_said": read}},
		"with no digest of the lines read":       {key, map[string]any{"kinds": kinds, "alone": []string{"refund"}}},
		"by a tap":                               {tap, map[string]any{"kinds": kinds, "alone": []string{"refund"}, "kinds_said": read}},
	} {
		if code := confirm(c.as, c.body); code < 400 {
			t.Fatalf("%s: %d, want it refused", name, code)
		}
	}
	changed := tools["refund"]
	changed.SaidOf = "sha256:" + strings.Repeat("d4", 32)
	tools["refund"] = changed
	yes := map[string]any{"kinds": kinds, "alone": []string{"refund"}, "kinds_said": read}
	if code := confirm(key, yes); code != http.StatusConflict {
		t.Fatalf("read of one tool and signed of another: %d, want 409", code)
	}
	changed.SaidOf = of
	tools["refund"] = changed
	if code := confirm(key, yes); code != http.StatusOK {
		t.Fatalf("the yes: %d", code)
	}
	m := r.cardTerms("rae-refund")
	if g := m.Grants[0]; g.SaidOf != of || g.Kind != "write" || g.KindFrom != "person" || !m.StopsEveryTry() {
		t.Errorf("the issued Card: %+v, stops every try %v", g, m.StopsEveryTry())
	}
	// What they signed is carried by the next change of that agent's Card, and by no other draft.
	again := func(agent, id, of string) (int, map[string]any) {
		c := card(id, agent)
		g := c["grants"].([]map[string]any)[0]
		g["kind"], g["kind_from"], g["said_of"] = "write", "person", of
		c["aggregates"] = append(c["aggregates"].([]map[string]any), map[string]any{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"})
		return r.submit(agentKey("setup-agent", ""), map[string]any{"agent_id": agent, "label": "Rae", "cards": []any{c}})
	}
	if code, out := again("rae", "rae-refund", of); code != http.StatusCreated {
		t.Errorf("a change of the Card they said it on: %d %v", code, out)
	}
	if code, _ := again("rae", "rae-refund", "sha256:"+strings.Repeat("d4", 32)); code != http.StatusBadRequest {
		t.Errorf("a change that says it of another tool: %d", code)
	}
	if code, _ := again("kai", "kai-refund", of); code != http.StatusBadRequest {
		t.Errorf("another agent's draft says it: %d", code)
	}
	// The tool changed since: their word stands no more, the Card says that it asks, and no change of it carries the old word.
	changed.SaidOf = "sha256:" + strings.Repeat("d4", 32)
	tools["refund"] = changed
	rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil)
	var all map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &all)
	seen := false
	for _, c := range jsonObjects(all["mandates"]) {
		if c["id"] != "rae-refund" {
			continue
		}
		seen = true
		if g := jsonObjects(c["grants"]); len(g) != 1 || g[0]["said_stands"] != false || g[0]["gate"] == "none" || g[0]["gate"] == nil {
			t.Errorf("the Card once its tool changed: %v", c["grants"])
		}
		if l := fmt.Sprint(c["lines"]); !strings.Contains(l, "has changed since you said what it does, so it asks you each time.") || strings.Contains(l, "on its own") || strings.Contains(l, "carries a sum") {
			t.Errorf("its lines once its tool changed: %s", l)
		}
	}
	if !seen {
		t.Errorf("the Card isn't listed: %d %s", rr.Code, rr.Body)
	}
	if code, out := again("rae", "rae-refund", of); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "isn't the one its owner said that of") {
		t.Errorf("a change that carries a word on what the tool was: %d %v", code, out)
	}
	// A tool that something else speaks for has none to give.
	changed.SaidOf = ""
	tools["refund"] = changed
	if code, _ := view("?kind=refund:write&alone=refund"); code < 400 {
		t.Errorf("a word on a tool KIFF knows is shown: %d", code)
	}
}

// What's carried is what the person signed for this agent and this tool, to the letter, on a Card in force.
func TestOnlyTheirOwnSignedWordIsCarried(t *testing.T) {
	now := time.Date(2026, 12, 20, 9, 0, 0, 0, time.UTC)
	of, other := "sha256:"+strings.Repeat("c3", 32), "sha256:"+strings.Repeat("d4", 32)
	in := func(g mandate.Grant, ended bool) map[string]mandate.Mandate {
		m := mandate.Mandate{ID: "c1", Grants: []mandate.Grant{g}}
		if ended {
			m.RevokedAt = &now
		}
		return map[string]mandate.Mandate{"c1": m}
	}
	theirs := mandate.Grant{Action: "refund", Kind: "write", KindFrom: "person", SaidOf: of}
	with := func(change func(*mandate.Grant)) mandate.Grant { g := theirs; change(&g); return g }
	for name, c := range map[string]struct {
		held  mandate.Grant
		ended bool
		sent  mandate.Grant
		want  bool
	}{
		"the very same":                     {theirs, false, theirs, true},
		"by its name in other letters":      {theirs, false, with(func(g *mandate.Grant) { g.Action = "Refund" }), true},
		"a kind that isn't theirs, on both": {with(func(g *mandate.Grant) { g.KindFrom, g.SaidOf = "", "" }), false, with(func(g *mandate.Grant) { g.KindFrom, g.SaidOf = "", "" }), false},
		"of another tool":                   {theirs, false, with(func(g *mandate.Grant) { g.SaidOf = other }), false},
		"one they gave no word on":          {with(func(g *mandate.Grant) { g.SaidOf = "" }), false, theirs, false},
		"another kind":                      {theirs, false, with(func(g *mandate.Grant) { g.Kind = "irreversible" }), false},
		"another tool's name":               {theirs, false, with(func(g *mandate.Grant) { g.Action = "pay" }), false},
		"on a Card that ended":              {theirs, true, theirs, false},
	} {
		if got := kindSigned(in(c.held, c.ended), now)(c.sent); got != c.want {
			t.Errorf("%s: carried %v, want %v", name, got, c.want)
		}
	}
}

// Invariant: what KIFF shows of a word that may be given, and of one that stands, decides nothing: it's KIFF's to say, and nobody's to send
// Category: authority
// Attack: a Card is sent with "it still stands", or with "they may say it", so that a call goes that nobody said it of
// Refused: such a Card isn't taken, whoever sends it, whatever the field says, and nothing that a decision reads has a place for either
func TestWhatKIFFShowsOfTheirWordDecidesNothing(t *testing.T) {
	for _, decided := range []any{contract.CardGrant{}, mandate.Grant{}, mandate.Request{}} {
		typ := reflect.TypeOf(decided)
		for i := range typ.NumField() {
			name, _, _ := strings.Cut(typ.Field(i).Tag.Get("json"), ",")
			for _, shown := range []string{"may_say_alone", "said_stands"} {
				if plain := strings.ReplaceAll(shown, "_", ""); strings.EqualFold(name, shown) || strings.EqualFold(typ.Field(i).Name, plain) {
					t.Errorf("%s reads %s", typ, shown)
				}
			}
		}
	}
	r := newDraftRig(t)
	send := func(by auth.Identity, field string, v any) int {
		c := card("rae-refund", "rae")
		if field != "" {
			c["grants"].([]map[string]any)[0][field] = v
		}
		code, _ := r.submit(by, map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}})
		return code
	}
	for who, by := range map[string]auth.Identity{"Coach": agentKey("setup-agent", ""), "its owner": admin()} {
		for _, field := range []string{"may_say_alone", "said_stands"} {
			for _, v := range []any{true, false} {
				if code := send(by, field, v); code != http.StatusBadRequest {
					t.Errorf("%s sends %s %v: %d, want it refused", who, field, v, code)
				}
			}
		}
		if code := send(by, "", nil); code != http.StatusCreated {
			t.Errorf("%s sends the same Card without: %d", who, code)
		}
	}
}
