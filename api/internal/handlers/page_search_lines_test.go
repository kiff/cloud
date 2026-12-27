package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// siteTools are tools with the profiles their connections were signed under, as the gateway keeps them.
type siteTools struct {
	classedTools
	profiles map[string][]byte
	err      error
}

func (s siteTools) ToolProfiles(context.Context, string) (map[string][]byte, error) {
	return s.profiles, s.err
}

// Invariant: a search goes by itself on a page only as its person read it: on each site their yes to the connection names, with the
// words that anything else there asks; and nothing says so where it doesn't
// Category: authority
// Attack: "without asking me each time" opens a search nobody read of; a Card that asks at each call stands beside a line that says
// it goes; a taf from before takes a change, and its new search is no line of what it gives
func TestASearchThatGoesByItselfIsRead(t *testing.T) {
	yaml := strings.ReplaceAll(rulesYAML, "refund_charge", "browse_act_k3x9")
	class := func(sites ...string) siteTools {
		s := siteTools{classedTools: classedTools{"browse_act_k3x9": tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true}}}
		if len(sites) > 0 {
			s.profiles = map[string][]byte{"browse_act_k3x9": []byte(`{"vendor": "` + strings.Join(sites, ", ") + `"}`)}
		}
		return s
	}
	body := func(each string) map[string]any {
		return map[string]any{"agent_id": "rae", "label": "Rae", "rules": []any{map[string]any{"tool": "browse_act_k3x9", "each_call": each}},
			"actions": []any{map[string]any{"tool": "browse_act_k3x9", "action": "browse_act_k3x9"}}}
	}
	read := func(t *testing.T, r *draftRig, b map[string]any, lang string) (map[string]any, []string) {
		t.Helper()
		out := doIn(t, r.mux, admin(), lang, http.MethodPost, "/v1/me/agent-drafts/preview", b)
		if out["openings_digest"] == nil {
			t.Fatalf("preview: %v", out)
		}
		var said []string
		for _, l := range jsonObjects(out["category_lines"]) {
			said = append(said, jsonStr(l["group"])+": "+jsonStr(l["words"]))
		}
		return out, said
	}
	const goes = "goes_ahead: Searches %s by itself, in the site's own search box, with your words · Anything else it would type, tick or press there asks you first"
	says := func(said []string, site string) bool {
		return slices.Contains(said, strings.Replace(goes, "%s", site, 1))
	}

	two := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(class("shop.example", "other.example")))
	_, said := read(t, two, body("runs"), "en")
	if !says(said, "shop.example") || !says(said, "other.example") || !slices.ContainsFunc(said, func(s string) bool { return strings.HasPrefix(s, "asks_first: ") }) {
		t.Errorf("a line for each site, and one for what asks: %q", said)
	}
	if _, said = read(t, two, body("runs"), "fr"); !slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "shop.example") && !strings.Contains(s, "Searches") }) {
		t.Errorf("in French: %q", said)
	}
	for name, c := range map[string]struct {
		sites []string
		each  string
	}{"it asks each time": {[]string{"shop.example"}, "asks"}, "its sites aren't known": {nil, "runs"}} {
		r := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(class(c.sites...)))
		if _, said := read(t, r, body(c.each), "en"); slices.ContainsFunc(said, func(s string) bool { return strings.Contains(s, "by itself") }) {
			t.Errorf("%s: %q", name, said)
		}
	}

	// Beside a Card that asks at each call, no search goes by itself, and no line says so.
	one := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(class("shop.example")))
	cardOf := func(id string, count int, opens ...map[string]any) map[string]any {
		return map[string]any{"id": id, "subject": "rae", "domain": "gateway", "on_exceed": "owner", "grants": []map[string]any{{"action": "browse_act_k3x9", "opens": append(opens, map[string]any{"class": "irreversible"})}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": count, "window": "calendar_day"}}}
	}
	search := map[string]any{"class": "irreversible", "argument": contract.ClassArgStep, "value": contract.StepSearch}
	cards := func(cs ...any) map[string]any { return map[string]any{"agent_id": "rae", "label": "Rae", "cards": cs} }
	if _, said = read(t, one, cards(cardOf("searches", 9, search)), "en"); !says(said, "shop.example") {
		t.Errorf("a Card that opens a search: %q", said)
	}
	if _, said = read(t, one, cards(cardOf("searches", 9, search), cardOf("asks", 0)), "en"); says(said, "shop.example") {
		t.Errorf("beside a Card that asks at each call: %q", said)
	}

	// A connection that the same yes makes has its sites from that yes, and only for its own page tool.
	fresh := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(class()))
	req := withConnects(httptest.NewRequest(http.MethodPost, "/", nil), []agentdrafts.Connect{{App: "shop.example, other.example", Tools: []string{"browse_act_k3x9"}}})
	if classes, ok := fresh.h.toolClassesRead(req, "t1"); !ok || !slices.Equal(classes["browse_act_k3x9"].Sites, []string{"shop.example", "other.example"}) {
		t.Errorf("the sites of a connection in the same yes: %v %q", ok, classes["browse_act_k3x9"].Sites)
	}
	req = withConnects(httptest.NewRequest(http.MethodPost, "/", nil), []agentdrafts.Connect{{App: "Websites", Tools: []string{"browse_act_k3x9"}}})
	if classes, _ := fresh.h.toolClassesRead(req, "t1"); len(classes["browse_act_k3x9"].Sites) != 0 {
		t.Errorf("a connection that names none: %q", classes["browse_act_k3x9"].Sites)
	}

	// Profiles that can't be read name no site, and every other line stands.
	unread := class("shop.example")
	unread.err = errors.New("no database")
	if _, said = read(t, newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(unread)), body("runs"), "en"); len(said) == 0 || says(said, "shop.example") {
		t.Errorf("with no profile read: %q", said)
	}

	// A taf whose steps asked each time, and the change that lets it search: what it gives is said, and takes the strong yes.
	r := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(class("shop.example", "other.example")))
	b := body("asks")
	shown, _ := read(t, r, b, "en")
	b["openings_digest"], b["suggested"] = shown["openings_digest"], []any{}
	if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b); rr.Code != http.StatusCreated {
		t.Fatalf("before: %d %s", rr.Code, rr.Body)
	}
	b = body("runs")
	shown, _ = read(t, r, b, "en")
	b["openings_digest"], b["suggested"] = shown["openings_digest"], []any{}
	rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b)
	var d map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &d)
	var gives []string
	for _, w := range jsonObjects(d["widens"]) {
		gives = append(gives, jsonStr(w["words"]))
	}
	if rr.Code != http.StatusCreated || d["confirm_key"] != "critical" ||
		!slices.ContainsFunc(gives, func(s string) bool { return strings.HasPrefix(s, "Searches shop.example by itself") }) ||
		!slices.ContainsFunc(gives, func(s string) bool { return strings.HasPrefix(s, "Searches other.example by itself") }) {
		t.Errorf("what the change gives: %d %v %q", rr.Code, d["confirm_key"], gives)
	}
}
