package handlers

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// Invariant: a draft names each look by its app's mark, on a line of its own, and the one yes to that Card lets that very tool's calls go
// Category: truth of what's signed
// Attack: a tool changes between the reading and the yes, a drafter names a tool that isn't one, or a stricter word of the person's is lost
// Refused: the yes is refused and read again; the draft is refused; and what a grant says already is kept
func TestADraftNamesEachLookByItsAppsMark(t *testing.T) {
	of := "sha256:" + strings.Repeat("c3", 32)
	look := tooloutcome.ToolClass{Class: "irreversible", Floor: "read", SaidOf: of, HandsOutRead: true, App: "acmenotes"}
	tools := classedTools{"list_notebooks": look}
	r := newDraftRigOn(t, stubDomainSource{yaml: strings.ReplaceAll(strings.Replace(strings.Replace(refundCentsYAML, "required_parameters: [amount_cents]", "required_parameters: []", 1),
		"      - name: amount_cents\n        type: int\n        min: 0\n        unit: EUR\n        scale: 2\n", "      - name: top\n        type: string\n", 1), "refund", "list_notebooks")}, WithMandatesToolTitles(tools))
	drafted := func(id string, as func(g map[string]any)) map[string]any {
		c := card(id, "rae")
		c["aggregates"] = []map[string]any{}
		g := map[string]any{"action": "list_notebooks"}
		as(g)
		c["grants"] = []map[string]any{g}
		return c
	}
	submit := func(c map[string]any) (int, map[string]any) {
		// As Coach sends it, with no yes on it: that comes after, on what the draft then says.
		rr := do(t, r.mux, agentKey("setup-agent", ""), http.MethodPost, "/v1/me/agent-drafts", map[string]any{"agent_id": "rae", "label": "Rae", "cards": []any{c}})
		var out map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &out)
		return rr.Code, out
	}
	code, d := submit(drafted("rae-look", func(map[string]any) {}))
	if code != http.StatusCreated {
		t.Fatalf("submit: %d %v", code, d)
	}
	id, version := d["id"].(string), d["version"].(string)
	rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+id, nil)
	var v map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &v)
	shown := v["cards"].([]any)[0].(map[string]any)
	g := jsonObjects(shown["grants"])[0]
	if g["kind"] != "read" || g["kind_from"] != "app" || g["said_of"] != of || g["gate"] != "none" || g["may_say_alone"] != nil || g["opens"] != nil ||
		g["tool_class"] != "read" || g["kind_floor"] != "read" || g["kind_unknown"] != nil || g["kind_known"] != false || fmt.Sprint(g["kind_choices"]) != "[read irreversible delete]" {
		t.Fatalf("the look as drafted: %v", g)
	}
	lines := fmt.Sprint(shown["lines"])
	if !strings.Contains(lines, "only looks, by its app's own word. It runs on its own, for this job.") || strings.Contains(lines, "undone") || strings.Contains(lines, "You said") {
		t.Errorf("its lines: %s", lines)
	}
	if l := fmt.Sprint(v["category_lines"]); !strings.Contains(l, "category:read category_words:Read group:goes_ahead") || strings.Contains(l, "category:irreversible") {
		t.Errorf("by category: %s", l)
	}
	confirm := func() int {
		return doApproved(t, r.mux, admin(), http.MethodPost, "/v1/me/agent-drafts/"+id+"/confirm", map[string]any{"version": version}).Code
	}
	changed := look
	changed.SaidOf = "sha256:" + strings.Repeat("d4", 32)
	tools["list_notebooks"] = changed
	if code := confirm(); code < 400 {
		t.Fatalf("read of one tool and signed of another: %d", code)
	}
	tools["list_notebooks"] = look
	if code := confirm(); code != http.StatusOK {
		t.Fatalf("the yes: %d", code)
	}
	m := r.cardTerms("rae-look")
	if g := m.Grants[0]; g.Kind != mandate.ClassRead || g.KindFrom != "app" || g.SaidOf != of || len(g.Opens) != 0 || !m.StopsEveryTry() {
		t.Errorf("the issued Card: %+v, stops every try %v", g, m.StopsEveryTry())
	}
	inForce := do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil)
	var signed map[string]any
	_ = json.Unmarshal(inForce.Body.Bytes(), &signed)
	if cs := jsonObjects(signed["mandates"]); len(cs) == 0 {
		t.Error("no Card in force")
	} else if g := jsonObjects(cs[0]["grants"])[0]; g["tool_class"] != "read" || g["kind_floor"] != "read" || g["gate"] != "none" {
		t.Errorf("the look on its Card in force: %v", g)
	}
	// Once the tool isn't that one, the Card says that it asks; and the next change is read of the tool as it is.
	tools["list_notebooks"] = changed
	rr = do(t, r.mux, admin(), http.MethodGet, "/v1/me/mandates", nil)
	var all map[string]any
	_ = json.Unmarshal(rr.Body.Bytes(), &all)
	for _, c := range jsonObjects(all["mandates"]) {
		g, l := jsonObjects(c["grants"])[0], fmt.Sprint(c["lines"])
		if g["gate"] != "asks" || g["tool_class"] != "irreversible" || g["kind_floor"] != "irreversible" || !strings.Contains(l, "has changed since you approved it, so it asks you each time.") || strings.Contains(l, "on its own") {
			t.Errorf("the Card once its tool changed: %v, %s", g, l)
		}
	}
	for name, c := range map[string]struct {
		as   func(map[string]any)
		want string // the digest on the draft; "refused", or "" for a grant left as it was
	}{
		"named of the tool before": {func(g map[string]any) { g["kind"], g["kind_from"], g["said_of"] = "read", "app", of }, changed.SaidOf},
		"a stricter kind":          {func(g map[string]any) { g["kind"], g["kind_from"] = "irreversible", "person" }, ""},
		"an opening of its own":    {func(g map[string]any) { g["opens"] = []map[string]any{{"class": "irreversible"}} }, ""},
		"a person's word, drafted": {func(g map[string]any) { g["kind"], g["kind_from"], g["said_of"] = "write", "person", changed.SaidOf }, "refused"},
	} {
		code, d := submit(drafted("rae-look", c.as))
		if c.want == "refused" {
			if code != http.StatusBadRequest {
				t.Errorf("%s: %d %v", name, code, d)
			}
			continue
		}
		if code != http.StatusCreated {
			t.Errorf("%s: %d %v", name, code, d)
			continue
		}
		rr := do(t, r.mux, admin(), http.MethodGet, "/v1/me/agent-drafts/"+d["id"].(string), nil)
		var v map[string]any
		_ = json.Unmarshal(rr.Body.Bytes(), &v)
		if g := jsonObjects(v["cards"].([]any)[0].(map[string]any)["grants"])[0]; jsonStr(g["said_of"]) != c.want {
			t.Errorf("%s: %v", name, g)
		}
	}
	// A tool that isn't one is never drafted as one, and Coach's own tools, given to ask, go on asking.
	tools["list_notebooks"] = tooloutcome.ToolClass{Class: "irreversible", Unproved: true, Floor: "write", SaidOf: of, HandsOutRead: true}
	if code, d := submit(drafted("rae-look", func(g map[string]any) { g["kind"], g["kind_from"], g["said_of"] = "read", "app", of })); code != http.StatusCreated ||
		jsonObjects(d["cards"])[0] != nil && jsonStr(jsonObjects(jsonObjects(d["cards"])[0]["grants"])[0]["said_of"]) != "" {
		t.Errorf("a tool whose app marks nothing is drafted as a look: %d %v", code, d)
	}
}

// Invariant: on any Card that grants a page's opener, the calls of it that carry a value from the person's records ask them
// Category: truth of what's shown
// Attack: the Card opens nothing for the tool, so its row says that such a call is refused while KIFF asks
// Refused: the row says it asks, for that tool alone
func TestAPagesOpenerSaysThatWhatCarriesARecordAsks(t *testing.T) {
	for action, want := range map[string]string{"browse_open": gateAsks, "browse_open_k3x9": gateAsks, "browse_read_k3x9": gateAsks, "browse_look": gateAsks,
		"browse_hand_result": gateClosed, "browse_opener": gateClosed, "list_notebooks": gateClosed} {
		if got := accessGate(mandate.Grant{Action: action}, string(mandate.ClassWrite)); got != want {
			t.Errorf("%s: %s, want %s", action, got, want)
		}
	}
}
