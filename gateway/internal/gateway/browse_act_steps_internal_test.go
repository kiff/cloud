package gateway

import (
	"context"
	"encoding/json"
	"testing"
)

func stepsArgs(t *testing.T, steps string) map[string]any {
	t.Helper()
	var args map[string]any
	if err := json.Unmarshal([]byte(`{"url":"https://shop.example/","steps":`+steps+`}`), &args); err != nil {
		t.Fatal(err)
	}
	return args
}

// A browse_act call is a write only when none of its steps may submit; every
// step it can't read as not submitting fails closed (the browser risk
// table's row 4, as ruled).
func TestABrowseActCallIsAWriteOnlyWhenNoStepSubmits(t *testing.T) {
	for _, c := range []struct {
		name, steps string
		want        Class
	}{
		{"a fill", `[{"fill":"r1","label":"Search","value":"usb-c cable"}]`, ClassWrite},
		{"a fill, submits false", `[{"fill":"r1","label":"Search","value":"x","submits":false}]`, ClassWrite},
		{"a select, a check, a scroll and back", `[{"select":"r2","option":"Price","label":"Sort"},{"check":"r3","label":"In stock"},{"scroll":"down"},{"back":true}]`, ClassWrite},
		{"a click on a link", `[{"click":"r4","label":"Cables","to":"shop.example"}]`, ClassWrite},
		{"a click that submits", `[{"fill":"r1","label":"Search","value":"x"},{"click":"r5","label":"Search","submits":true}]`, ClassIrreversible},
		{"submits not a boolean", `[{"click":"r5","label":"Go","submits":"no"}]`, ClassIrreversible},
		{"submits null", `[{"click":"r5","label":"Go","submits":null}]`, ClassIrreversible},
		{"a press of Enter", `[{"press":"r1","key":"Enter","label":"Search","submits":true}]`, ClassIrreversible},
		{"a press of Escape", `[{"press":"r1","key":"Escape","label":"Search"}]`, ClassIrreversible},
		{"keys with a line break", `[{"fill":"r1","label":"Search","value":"x\n","keys":true}]`, ClassIrreversible},
		{"keys with a carriage return", `[{"fill":"r1","label":"Search","value":"x\r","keys":true}]`, ClassIrreversible},
		{"keys, no line break", `[{"fill":"r1","label":"Search","value":"x","keys":true}]`, ClassWrite},
		{"keys not a boolean", `[{"fill":"r1","label":"Search","value":"x","keys":"yes"}]`, ClassIrreversible},
		{"a value that isn't text", `[{"fill":"r1","label":"Search","value":5}]`, ClassIrreversible},
		{"a sealed fill", `[{"fill":"r1","label":"Password","sealed":"h1"}]`, ClassIrreversible},
		{"an unknown kind", `[{"drag":"r1","label":"x"}]`, ClassIrreversible},
		{"two kinds in one step", `[{"fill":"r1","click":"r2","label":"x"}]`, ClassIrreversible},
		{"a key the kind doesn't take", `[{"select":"r2","option":"a","label":"Sort","submits":false}]`, ClassIrreversible},
		{"an unknown key", `[{"fill":"r1","label":"Search","value":"x","method":"get"}]`, ClassIrreversible},
		{"a step that isn't an object", `["fill r1"]`, ClassIrreversible},
		{"no steps", `[]`, ClassIrreversible},
		{"steps not a list", `{"fill":"r1"}`, ClassIrreversible},
		{"21 steps", `[` + repeatStep(21) + `]`, ClassIrreversible},
		{"20 steps", `[` + repeatStep(20) + `]`, ClassWrite},
	} {
		// Row 5's switch changes none of these: none carries a form mark.
		for _, getSearch := range []bool{false, true} {
			if got := browseActStepsClass(stepsArgs(t, c.steps), getSearch); got != c.want {
				t.Errorf("%s (get search %v): %s, want %s", c.name, getSearch, got, c.want)
			}
		}
	}
	if got := browseActStepsClass(map[string]any{"url": "https://shop.example/"}, true); got != ClassIrreversible {
		t.Errorf("no steps argument: %s", got)
	}
}

func repeatStep(n int) string {
	s := ""
	for i := 0; i < n; i++ {
		if i > 0 {
			s += ","
		}
		s += `{"scroll":"down"}`
	}
	return s
}

// Only planque's own browse_act, with the switch on, is classed by its steps:
// the same name on any other server, a tool not on a relay grant, or the
// switch off keeps irreversible as unknown; and the recorded class (a draft's
// openings, the Card's closed line) stays irreversible.
func TestOnlyPlanquesBrowseActWithTheSwitchOnIsClassedByItsSteps(t *testing.T) {
	fill := stepsArgs(t, `[{"fill":"r1","label":"Search","value":"usb-c cable"}]`)
	submit := stepsArgs(t, `[{"click":"r5","label":"Send","submits":true}]`)
	planque := Tool{Name: "browse_act_4vxj", UpstreamTool: "browse_act", Universal: true, StepsClassed: true}
	if c, _, by := planque.CallClassBy(fill); c != ClassWrite || by != "" {
		t.Errorf("planque's browse_act, a fill: %s %q", c, by)
	}
	if c, _, by := planque.CallClassBy(submit); c != ClassIrreversible || by != ClassByUnknown {
		t.Errorf("planque's browse_act, a submit: %s %q", c, by)
	}
	if r := planque.ClassRecord(); r.Class != string(ClassIrreversible) || !r.Unknown {
		t.Errorf("the recorded class: %+v", r)
	}
	other := planque
	other.StepsClassed = false
	if c, _, by := other.CallClassBy(fill); c != ClassIrreversible || by != ClassByUnknown {
		t.Errorf("browse_act elsewhere, or the switch off: %s %q", c, by)
	}
	search := stepsArgs(t, `[{"fill":"r1","label":"Search","value":"x"},{"press":"r1","key":"Enter","label":"Search","submits":true,"form":{"method":"get","action":"https://shop.example/search"}}]`)
	if c, _, by := planque.CallClassBy(search); c != ClassIrreversible || by != ClassByUnknown {
		t.Errorf("a search, get search off: %s %q", c, by)
	}
	searching := planque
	searching.GetSearch = true
	if c, _, by := searching.CallClassBy(search); c != ClassWrite || by != "" {
		t.Errorf("a search, get search on: %s %q", c, by)
	}
	if c, _, by := searching.CallClassBy(submit); c != ClassIrreversible || by != ClassByUnknown {
		t.Errorf("a submit, get search on: %s %q", c, by)
	}
	if r := searching.ClassRecord(); r.Class != string(ClassIrreversible) || !r.Unknown {
		t.Errorf("the recorded class, get search on: %+v", r)
	}
	named := planque
	named.UpstreamTool = "browse_act_plus"
	if c, _, _ := named.CallClassBy(fill); c != ClassIrreversible {
		t.Errorf("another tool on a planque grant: %s", c)
	}
}

// StepsClassed is set only with the switch on, and only for a tool on a
// planque relay grant of this account.
func TestStepsClassedOnlyForThisAccountsPlanqueGrantWithTheSwitchOn(t *testing.T) {
	relay := "http://planque.test"
	onGrant := Tool{Name: "act", UpstreamTool: "browse_act", Mode: ModeRelay, UpstreamURL: relay + "/mcp/t_1/grt_1", Audience: relay + "/mcp/t_1/grt_1"}
	otherTenant := onGrant
	otherTenant.UpstreamURL, otherTenant.Audience = relay+"/mcp/t_2/grt_1", relay+"/mcp/t_2/grt_1"
	elsewhere := onGrant
	elsewhere.UpstreamURL, elsewhere.Audience = "http://tools.test/mcp/t_1/grt_1", "http://tools.test/mcp/t_1/grt_1"
	verify := onGrant
	verify.Mode = ModeVerify
	for _, c := range []struct {
		name string
		tool Tool
		on   bool
		want bool
	}{
		{"on a grant, switch on", onGrant, true, true},
		{"on a grant, switch off", onGrant, false, false},
		{"another account's grant", otherTenant, true, false},
		{"not a relay this KIFF runs beside", elsewhere, true, false},
		{"not relay mode", verify, true, false},
	} {
		g := &Gateway{Relays: []string{relay}, BrowseActSteps: c.on, Catalog: catalogOf{c.tool}}
		tools, err := g.tools(t.Context(), "t_1")
		if err != nil || len(tools) != 1 || tools[0].StepsClassed != c.want {
			t.Errorf("%s: %v %v", c.name, tools, err)
		}
		// Row 5's switch goes only where the steps switch does, and only when on.
		for _, search := range []bool{false, true} {
			g := &Gateway{Relays: []string{relay}, BrowseActSteps: c.on, BrowseGetSearch: search, Catalog: catalogOf{c.tool}}
			tools, err := g.tools(t.Context(), "t_1")
			if err != nil || len(tools) != 1 || tools[0].GetSearch != (c.want && search) {
				t.Errorf("%s, get search %v: %v %v", c.name, search, tools, err)
			}
		}
	}
	g := &Gateway{Relays: []string{relay}, BrowseGetSearch: true, Catalog: catalogOf{onGrant}}
	if tools, err := g.tools(t.Context(), "t_1"); err != nil || tools[0].GetSearch || tools[0].StepsClassed {
		t.Errorf("get search on alone: %v %v", tools, err)
	}
}

type catalogOf []Tool

func (c catalogOf) Tools(context.Context, string) ([]Tool, error) {
	return append([]Tool(nil), c...), nil
}

// With row 5's switch, a call whose last step is a same-site GET search is a
// write; every part of the form mark fails closed, and without the switch
// the mark is an unknown key, so the call stays irreversible.
func TestASameSiteGetSearchIsAWriteOnlyWithItsSwitchAndItsExactMark(t *testing.T) {
	const fill = `{"fill":"r1","label":"Search","value":"usb-c cable"},`
	enter := func(form string) string {
		return `[` + fill + `{"press":"r1","key":"Enter","label":"Search","submits":true,"form":` + form + `}]`
	}
	get := `{"method":"get","action":"https://shop.example/search"}`
	for _, c := range []struct {
		name, steps string
		want        Class
	}{
		{"Enter in the box, a GET to the same host", enter(get), ClassWrite},
		{"the search button, a GET to the same host", `[` + fill + `{"click":"r5","label":"Search","submits":true,"form":` + get + `}]`, ClassWrite},
		{"the host in capitals", enter(`{"method":"get","action":"https://SHOP.example/search"}`), ClassWrite},
		{"a POST", enter(`{"method":"post","action":"https://shop.example/search"}`), ClassIrreversible},
		{"a dialog", enter(`{"method":"dialog","action":"https://shop.example/search"}`), ClassIrreversible},
		{"GET in capitals (the driver lower-cases it)", enter(`{"method":"GET","action":"https://shop.example/search"}`), ClassIrreversible},
		{"another host", enter(`{"method":"get","action":"https://search.example/q"}`), ClassIrreversible},
		{"a subdomain", enter(`{"method":"get","action":"https://search.shop.example/q"}`), ClassIrreversible},
		{"a parent domain", enter(`{"method":"get","action":"https://example/q"}`), ClassIrreversible},
		{"http", enter(`{"method":"get","action":"http://shop.example/search"}`), ClassIrreversible},
		{"a port", enter(`{"method":"get","action":"https://shop.example:8443/search"}`), ClassIrreversible},
		{"a user", enter(`{"method":"get","action":"https://u@shop.example/search"}`), ClassIrreversible},
		{"a query", enter(`{"method":"get","action":"https://shop.example/search?q=x"}`), ClassIrreversible},
		{"an empty query", enter(`{"method":"get","action":"https://shop.example/search?"}`), ClassIrreversible},
		{"a fragment", enter(`{"method":"get","action":"https://shop.example/search#top"}`), ClassIrreversible},
		{"a relative action", enter(`{"method":"get","action":"/search"}`), ClassIrreversible},
		{"no action", enter(`{"method":"get"}`), ClassIrreversible},
		{"an extra key in the form", enter(`{"method":"get","action":"https://shop.example/search","fields":"q"}`), ClassIrreversible},
		{"a form that isn't an object", enter(`"get"`), ClassIrreversible},
		{"no form", `[` + fill + `{"press":"r1","key":"Enter","label":"Search","submits":true}]`, ClassIrreversible},
		{"submits left out", `[` + fill + `{"press":"r1","key":"Enter","label":"Search","form":` + get + `}]`, ClassIrreversible},
		{"another key than Enter", `[` + fill + `{"press":"r1","key":"Space","label":"Search","submits":true,"form":` + get + `}]`, ClassIrreversible},
		{"a fill that submits, with a form", `[{"fill":"r1","label":"Email","value":"x","submits":true,"form":` + get + `}]`, ClassIrreversible},
		{"an unknown key beside the form", `[` + fill + `{"press":"r1","key":"Enter","label":"Search","submits":true,"to":"x","form":` + get + `}]`, ClassIrreversible},
		{"the search, then another step", `[` + fill + `{"press":"r1","key":"Enter","label":"Search","submits":true,"form":` + get + `},{"scroll":"down"}]`, ClassIrreversible},
		{"two searches", `[{"press":"r1","key":"Enter","label":"Search","submits":true,"form":` + get + `},{"press":"r1","key":"Enter","label":"Search","submits":true,"form":` + get + `}]`, ClassIrreversible},
		{"a submitting click before the search", `[{"click":"r9","label":"Send","submits":true},{"press":"r1","key":"Enter","label":"Search","submits":true,"form":` + get + `}]`, ClassIrreversible},
	} {
		if got := browseActStepsClass(stepsArgs(t, c.steps), true); got != c.want {
			t.Errorf("%s: %s, want %s", c.name, got, c.want)
		}
		if got := browseActStepsClass(stepsArgs(t, c.steps), false); got != ClassIrreversible {
			t.Errorf("%s, switch off: %s, want irreversible", c.name, got)
		}
	}
	for _, page := range []string{"http://shop.example/", "https://other.example/", "shop.example", ""} {
		args := stepsArgs(t, enter(get))
		args["url"] = page
		if got := browseActStepsClass(args, true); got != ClassIrreversible {
			t.Errorf("the call's url %q: %s, want irreversible", page, got)
		}
	}
	args := stepsArgs(t, enter(get))
	delete(args, "url")
	if got := browseActStepsClass(args, true); got != ClassIrreversible {
		t.Errorf("no url: %s", got)
	}
}
