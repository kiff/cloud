package gateway

import (
	"maps"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a step on a page is a search only where the page itself marks its box as one, its person's own words are typed there on
// one line, and one press sends them to the page's own site, on a connection its person signed; nothing else is done in that call
// Category: what leaves, authority
// Attack: a taf calls a message a search; a contact form that only fetches takes one line; a value out of the person's records is
// typed; a second field is filled or a box ticked beside it; the form goes to another site; the connection has no yes
// Refused: each is no search, so a Card that lets a search go asks
func TestAStepIsASearchByThePageAlone(t *testing.T) {
	besidePlanque(t)
	revision := int64(1)
	act := asPlanqueGrant(Tool{Name: "browse_act_k3x9", UpstreamTool: browseAct, ProfileRevision: &revision, SignedSites: []string{"shop.example"}, marks: map[string]string{"f1": MarkRequest}})
	mark := func(with ...any) map[string]any {
		m := map[string]any{"method": "get", "action": "https://shop.example/search", "enctype": formURLEncoded, "fields": map[string]any{"q": float64(1)}, "search": true}
		for i := 0; i < len(with); i += 2 {
			if m[with[i].(string)] = with[i+1]; with[i+1] == nil {
				delete(m, with[i].(string))
			}
		}
		return m
	}
	typed := map[string]any{"fill": "f1", "value": "hp 305xl", "submits": false}
	enter := func(form any) map[string]any {
		return map[string]any{"press": "f1", "key": "Enter", "submits": true, "form": form}
	}
	scroll := map[string]any{"scroll": "down"}
	on := func(url string, st ...map[string]any) map[string]any {
		args := steps(st...)
		args["url"] = url
		return args
	}
	const page = "https://shop.example/pens"
	with := func(change func(*Tool)) Tool { x := act; change(&x); return x }
	for name, c := range map[string]struct {
		tool Tool
		args map[string]any
		want string
	}{
		"typed, and Enter":            {act, on(page, typed, enter(mark())), contract.StepSearch},
		"typed, and its button":       {act, on(page, typed, map[string]any{"click": "b1", "submits": true, "form": mark()}), contract.StepSearch},
		"with a scroll beside it":     {act, on(page, scroll, typed, enter(mark()), scroll), contract.StepSearch},
		"a scroll alone":              {act, on(page, scroll), contract.StepScroll},
		"a form that only fetches":    {act, on(page, typed, enter(mark("search", nil))), ""},
		"a mark that says no":         {act, on(page, typed, enter(mark("search", false))), ""},
		"a mark in words":             {act, on(page, typed, enter(mark("search", "true"))), ""},
		"a mark without its fields":   {act, on(page, typed, enter(map[string]any{"method": "get", "action": "https://shop.example/search", "search": true})), ""},
		"one that sends":              {act, on(page, typed, enter(mark("method", "post"))), ""},
		"to another site":             {act, on(page, typed, enter(mark("action", "https://ads.example/search"))), ""},
		"typed and left there":        {act, on(page, typed), ""},
		"sent with nothing typed":     {act, on(page, enter(mark())), ""},
		"a second field":              {with(func(x *Tool) { x.marks = map[string]string{"f1": MarkRequest, "f2": MarkRequest} }), on(page, typed, map[string]any{"fill": "f2", "value": "blue", "submits": false}, enter(mark())), ""},
		"a box ticked beside it":      {act, on(page, typed, map[string]any{"check": "c1", "submits": false}, enter(mark())), ""},
		"a second press":              {act, on(page, typed, enter(mark()), enter(mark())), ""},
		"a click that sends nothing":  {act, on(page, map[string]any{"click": "l1", "submits": false}), ""},
		"two lines":                   {act, on(page, map[string]any{"fill": "f1", "value": "hp\n305xl", "submits": false}, enter(mark())), ""},
		"words nobody knows of":       {with(func(x *Tool) { x.marks = nil }), on(page, typed, enter(mark())), ""},
		"out of their records":        {with(func(x *Tool) { x.marks = map[string]string{"f1": MarkRecords} }), on(page, typed, enter(mark())), ""},
		"their records, elsewhere":    {with(func(x *Tool) { x.marks = map[string]string{"f1": MarkRequest, "f9": MarkRecords} }), on(page, typed, enter(mark())), ""},
		"a connection with no yes":    {with(func(x *Tool) { x.ProfileRevision = nil }), on(page, typed, enter(mark())), ""},
		"a page elsewhere":            {act, on("https://ads.example/pens", typed, enter(mark("action", "https://ads.example/search"))), ""},
		"a scroll elsewhere":          {act, on("https://ads.example/pens", scroll), ""},
		"a part of its site":          {act, on("https://www.shop.example/pens", typed, enter(mark("action", "https://www.shop.example/search"))), contract.StepSearch},
		"its sites aren't known":      {with(func(x *Tool) { x.SignedSites = nil }), on(page, typed, enter(mark())), ""},
		"somebody else's server":      {with(func(x *Tool) { x.UpstreamURL, x.Audience = "https://other.example/mcp", "https://other.example/mcp" }), on(page, typed, enter(mark())), ""},
		"another tool of the browser": {with(func(x *Tool) { x.UpstreamTool = "browse_open" }), on(page, typed, enter(mark())), ""},
		"no page":                     {act, steps(typed, enter(mark())), ""},
	} {
		if got := c.tool.pageStep(c.args); got != c.want {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
		params, err := c.tool.params(maps.Clone(c.args))
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		args, _ := params[ClassArgsParam].(map[string]string)
		if args[contract.ClassArgStep] != c.want || c.want == contract.StepSearch && params[ClassWordsParam] != true {
			t.Errorf("%s: KIFF is told %v, on its person's words %v", name, args, params[ClassWordsParam])
		}
	}
	// A taf's own word for it, among the call's arguments, is nobody's.
	args := on(page, typed, enter(mark("search", nil)))
	args["step"] = contract.StepSearch
	if got := act.pageStep(args); got != "" {
		t.Errorf("the taf says that it's a search: %q", got)
	}
}
