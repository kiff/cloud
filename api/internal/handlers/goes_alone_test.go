package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a change says that a tool goes by itself where each call asked only where today's Cards ask about its calls, and always there
// Category: authority, truth of what's said
// Attack: a look that goes ahead with no figure gets one, and the first line above the yes says that it asked until now; or a send that
// asked at each call goes by itself inside a figure, and nothing says it, so the change is on with no yes
// Refused: each way to have a tool, against each other way, there and back, for a look, a harmless change, a send, and a tool nobody knows
func TestGoesByItselfIsSaidOnlyWhereItAsked(t *testing.T) {
	classes := classedTools{
		"read_mail":    {Class: mandate.ClassRead, Known: true, HandsOutRead: true},
		"post_message": {Class: mandate.ClassWrite, Known: true, HandsOutRead: true},
		"send_mail":    {Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true},
		"some_mail":    {Class: mandate.ClassIrreversible, Known: true, HandsOutRead: true, Sheds: true}, // a call of it that reaches nobody is a plain change
		"new_tool":     {Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true},
	}
	yaml := rulesYAML
	for tool := range classes {
		if !strings.Contains(yaml, "name: "+tool+"\n") {
			yaml += "  - name: " + tool + "\n    allowed_states: [requested]\n    required_permissions: [tools.call]\n    risk: low\n    approval: never\n    executor: cloud.proxy\n"
		}
	}
	twenty := func(past string) []any {
		return []any{map[string]any{"of": "count", "most": 20, "window": "calendar_day", "past": past}}
	}
	ways := map[string]map[string]any{
		"no figure":              {"each_call": "runs"},
		"20 a day, then asks":    {"each_call": "runs", "limits": twenty("asks")},
		"20 a day, then refused": {"each_call": "runs", "limits": twenty("refused")},
		"each call asks":         {"each_call": "asks"},
	}
	const said = "go by itself, where each call asked you first"
	for tool := range classes {
		looks := tool == "read_mail" || tool == "post_message"
		asks := func(way string) bool {
			return way == "each call asks" || way == "no figure" && !looks || tool == "new_tool"
		} // no figure answers for what nobody knows
		tried := 0
		for from, was := range ways {
			for to, is := range ways {
				if from == to {
					continue // nothing to sign
				}
				r := newDraftRigOn(t, stubDomainSource{yaml: yaml}, WithMandatesToolTitles(classes))
				body := func(way map[string]any) map[string]any {
					rule := map[string]any{"tool": tool}
					for k, v := range way {
						rule[k] = v
					}
					return map[string]any{"agent_id": "rae", "label": "Rae", "rules": []any{rule}, "actions": []any{map[string]any{"tool": tool, "action": tool}}}
				}
				preview := func(way map[string]any) (map[string]any, map[string]any) {
					b := body(way)
					rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/preview", b)
					var out map[string]any
					if err := json.Unmarshal(rr.Body.Bytes(), &out); err != nil || rr.Code != http.StatusOK {
						t.Fatalf("%s, %s to %s: preview %d %s", tool, from, to, rr.Code, rr.Body)
					}
					b["openings_digest"], b["suggested"] = out["openings_digest"], []any{}
					return b, out
				}
				b, _ := preview(was)
				if rr := doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b); rr.Code != http.StatusCreated {
					t.Fatalf("%s, %s: %d %s", tool, from, rr.Code, rr.Body)
				}
				if asks(from) && asks(to) {
					continue // nothing to sign: it asked, and asks
				}
				b, out := preview(is)
				want := asks(from) && !asks(to)
				lines := mustJSON(t, out["category_lines"])
				if strings.Contains(lines, said) != want {
					t.Errorf("%s, from %q to %q: says that it goes by itself %v, want %v:\n%s", tool, from, to, !want, want, lines)
				}
				if want { // and it waits for a yes
					rr := do(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts", b)
					var made map[string]any
					if _ = json.Unmarshal(rr.Body.Bytes(), &made); made["status"] != "draft" || made["confirm_key"] != "critical" {
						t.Errorf("%s, from %q to %q: on with no yes: %d %v %v", tool, from, to, rr.Code, made["status"], made["confirm_key"])
					}
				}
				tried++
			}
		}
		if all := map[string]int{"read_mail": 12, "post_message": 12, "send_mail": 10, "some_mail": 10, "new_tool": 0}[tool]; tried != all {
			t.Errorf("%s: %d changes, want %d", tool, tried, all)
		}
	}
}

// Where what a tool does isn't kept, or can't be read, a change that puts a figure on it says that it goes by itself: KIFF can't tell
// that it did.
func TestGoesByItselfStaysSaidWhereNobodyCanTell(t *testing.T) {
	guard, twenty := mandate.KIFFGuard(), mandate.Aggregate{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 20, Window: mandate.WindowCalendarDay}
	card := func(a mandate.Aggregate) mandate.Mandate {
		return mandate.Mandate{ID: "a", TenantID: "t1", Subject: "rae", Domain: gatewayDomain, Grants: []mandate.Grant{{Action: "read_mail"}}, Aggregates: []mandate.Aggregate{a}, OnExceed: mandate.OnExceedOwner}
	}
	look := tooloutcome.ToolClass{Class: mandate.ClassRead, Known: true, HandsOutRead: true}
	for name, c := range map[string]struct {
		opts []MandatesOption
		said bool
	}{
		"a look":                     {[]MandatesOption{WithMandatesToolTitles(classedTools{"read_mail": look})}, false},
		"no class is kept of it":     {[]MandatesOption{WithMandatesToolTitles(classedTools{"other": look})}, true},
		"some calls hand out access": {[]MandatesOption{WithMandatesToolTitles(classedTools{"read_mail": {Class: mandate.ClassRead, Known: true, HandsOut: true, HandsOutRead: true}})}, true},
		"nobody can be asked":        {nil, true},
	} {
		r := newDraftRig(t, c.opts...)
		if err := r.store.Issue(context.Background(), card(guard), "ana"); err != nil {
			t.Fatal(err)
		}
		ws, err := r.h.widensInForce(httptest.NewRequest(http.MethodGet, "/", nil), "t1", []mandate.Mandate{card(twenty)})
		if err != nil {
			t.Fatal(err)
		}
		if got := slices.ContainsFunc(ws, func(w cardWidening) bool { return w.Kind == mandate.GoesAlone }); got != c.said {
			t.Errorf("%s: said %v, want %v: %+v", name, got, c.said, ws)
		}
	}
}
