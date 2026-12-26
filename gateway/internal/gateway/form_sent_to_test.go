package gateway

import (
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: a page's form that goes to another site has both sites named to KIFF, and the call's class stays as it was without that
// Category: authority, what leaves
// Attack: a call that sends two forms, with the site of one named for both; one site in two spellings, named as two; a mark with a path, a name or a second key in it, so that words of a taf's choosing reach the card; a server that isn't
// planque saying where a form goes; a mark that lowers what the step is
// Refused: none is taken, and the step is one KIFF can't class, which asks
func TestAFormSentToAnotherSiteIsNamedToKIFF(t *testing.T) {
	act := registeredAct(t)
	step := func(form any) map[string]any {
		st := map[string]any{"click": "c4", "label": "Continue", "submits": true}
		if form != nil {
			st["form"] = form
		}
		return st
	}
	host := func(h any) map[string]any { return map[string]any{"host": h} }
	const page = "https://shop.example/checkout"
	other := act
	other.UpstreamURL = "https://tools.example/mcp"
	for name, c := range map[string]struct {
		tool     Tool
		page     string
		steps    []map[string]any
		to, from string
	}{
		"another site":                              {act, page, []map[string]any{step(host("https://pay.example"))}, "pay.example", "shop.example"},
		"another port of the same site":             {act, page, []map[string]any{step(host("https://shop.example:8443"))}, "shop.example:8443", "shop.example"},
		"after a field filled in":                   {act, page, []map[string]any{{"fill": "f1", "value": "x", "label": "Street", "submits": false}, step(host("https://pay.example"))}, "pay.example", "shop.example"},
		"the page's address as it's typed":          {act, "HTTPS://Shop.Example:443/checkout?a=1", []map[string]any{step(host("https://pay.example"))}, "pay.example", "shop.example"},
		"after their address filled in":             {act, page, []map[string]any{{"fill": "f1", "value": "x", "label": "Street", "submits": true}, step(host("https://pay.example"))}, "pay.example", "shop.example"},
		"two forms, one other site":                 {act, page, []map[string]any{step(host("https://pay.example")), step(host("https://pay.example"))}, "pay.example", "shop.example"},
		"two forms, two other sites":                {act, page, []map[string]any{step(host("https://pay.example")), step(host("https://post.example"))}, "", ""},
		"another site, then the page's":             {act, page, []map[string]any{step(host("https://pay.example")), step(host("https://shop.example"))}, "", ""},
		"the page's, then another":                  {act, page, []map[string]any{step(host("https://shop.example")), step(host("https://pay.example"))}, "", ""},
		"another site, then one that isn't said":    {act, page, []map[string]any{step(host("https://pay.example")), step(nil)}, "", ""},
		"one that isn't said, then another":         {act, page, []map[string]any{step(nil), step(host("https://pay.example"))}, "", ""},
		"another site, then one that can't be read": {act, page, []map[string]any{step(host("https://pay.example")), step(host(""))}, "", ""},
		"another site, then a form KIFF knows":      {act, page, []map[string]any{step(host("https://pay.example")), step(map[string]any{"method": "post", "action": "https://post.example/x"})}, "", ""},
		"another site, then Enter in a field":       {act, page, []map[string]any{step(host("https://pay.example")), {"fill": "f1", "value": "x\n", "keys": true, "label": "Search", "submits": true}}, "", ""},
		"the page's address with an empty port":     {act, "https://shop.example:/checkout", []map[string]any{step(host("https://shop.example"))}, "", ""},
		"an empty port, and another site":           {act, "https://shop.example:/checkout", []map[string]any{step(host("https://pay.example"))}, "pay.example", "shop.example"},
		"the page's port with a nought before it":   {act, "https://shop.example:0443/checkout", []map[string]any{step(host("https://shop.example"))}, "", ""},
		"a dot after the page's name":               {act, "https://shop.example./checkout", []map[string]any{step(host("https://shop.example"))}, "", ""},
		"a dot after the other's name":              {act, page, []map[string]any{step(host("https://shop.example."))}, "", ""},
		"the page's own site":                       {act, page, []map[string]any{step(host("https://shop.example"))}, "", ""},
		"a site the browser couldn't read":          {act, page, []map[string]any{step(host(""))}, "", ""},
		"a path with it":                            {act, page, []map[string]any{step(host("https://pay.example/shop.example"))}, "", ""},
		"a name with it":                            {act, page, []map[string]any{step(host("https://shop.example@pay.example"))}, "", ""},
		"words for a site":                          {act, page, []map[string]any{step(host("https://pay.example is safe"))}, "", ""},
		"another script's letters":                  {act, page, []map[string]any{step(host("https://pаy.example"))}, "", ""},
		"no encryption":                             {act, page, []map[string]any{step(host("http://pay.example"))}, "", ""},
		"a second key":                              {act, page, []map[string]any{step(map[string]any{"host": "https://pay.example", "method": "get"})}, "", ""},
		"a host that isn't text":                    {act, page, []map[string]any{step(host(1))}, "", ""},
		"a form that isn't a mark":                  {act, page, []map[string]any{step("https://pay.example")}, "", ""},
		"a form KIFF knows as before":               {act, page, []map[string]any{step(map[string]any{"method": "post", "action": "https://pay.example/x"})}, "", ""},
		"a page with no encryption":                 {act, "http://shop.example/", []map[string]any{step(host("https://pay.example"))}, "", ""},
		"a server that isn't planque":               {other, page, []map[string]any{step(host("https://pay.example"))}, "", ""},
	} {
		args := steps(c.steps...)
		args["url"] = c.page
		params, err := c.tool.params(args)
		if err != nil {
			t.Fatal(err)
		}
		to, sentTo := params[contract.ParamFormTo]
		from, sentFrom := params[contract.ParamFormFrom]
		if c.to == "" {
			if sentTo || sentFrom {
				t.Errorf("%s: KIFF is told %v and %v", name, to, from)
			}
		} else if to != c.to || from != c.from {
			t.Errorf("%s: KIFF is told %v and %v, want %s and %s", name, to, from, c.to, c.from)
		}
		if params[ClassParam] != string(ClassIrreversible) {
			t.Errorf("%s: its class is %v", name, params[ClassParam])
		}
	}
}
