package gateway

import (
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/kiff/cloud/contract"
)

// browserAct is the page tool under the browser's app, which planque doesn't send today: what its table's row says of its steps.
func browserAct() Tool {
	return Tool{Name: "browse_act_tjog", UpstreamTool: "browse_act", VendorTool: "browse_act", App: "browser"}
}

// registeredAct is the page tool as planque registers it: under no app, so of a class KIFF doesn't know.
func registeredAct(t *testing.T) Tool { return PlanqueTool(t, browseAct, false) }

func steps(st ...map[string]any) map[string]any {
	list := make([]any, len(st))
	for i, s := range st {
		list[i] = s
	}
	return map[string]any{"steps": list}
}

// Invariant: a browser act is a write only when every step is read and none submits or fills; anything KIFF can't read, any submit, Enter or Space, any fill (where a typed value came from isn't marked yet), a sign-in, or a step without an explicit submits false is irreversible
// Category: authority
// Attack: a taf leaves submits out, presses Space on a focused send button, adds a key KIFF doesn't know, or types the person's data into a plain field a page script reads, to send it without the owner's yes
// Refused: each of those is irreversible, so the Card asks
func TestABrowserActIsAWriteOnlyWhenNoStepSubmits(t *testing.T) {
	no := false
	write := map[string]map[string]any{
		"link on the site": steps(map[string]any{"click": "l3", "label": "Cables", "to": "shop.example", "submits": no}),
		"next page":        steps(map[string]any{"click": "c9", "label": "Next", "submits": no}),
		"filter":           steps(map[string]any{"check": "f4", "label": "Under 15 €", "submits": no}),
		"select":           steps(map[string]any{"select": "f2", "option": "Price", "label": "Sort", "submits": no}),
		"tab":              steps(map[string]any{"press": "f1", "key": "Tab", "label": "Search", "submits": no}),
		"scroll":           steps(map[string]any{"scroll": "down"}),
		"back read as GET": steps(map[string]any{"back": true, "submits": no}),
	}
	for name, args := range write {
		if c, _ := browserAct().CallClass(args); c != ClassWrite {
			t.Errorf("%s: %s, want write", name, c)
		}
	}
	irreversible := map[string]map[string]any{
		"no steps":           {},
		"empty":              steps(),
		"not a list":         {"steps": "fill f1"},
		"not an object":      {"steps": []any{"fill"}},
		"submits true":       steps(map[string]any{"click": "c2", "label": "Send", "submits": true}),
		"submits missing":    steps(map[string]any{"click": "c2", "label": "Send"}),
		"submits not a bool": steps(map[string]any{"click": "c2", "label": "Send", "submits": "false"}),
		"enter":              steps(map[string]any{"press": "f1", "key": "Enter", "submits": no}),
		"numpad enter":       steps(map[string]any{"press": "f1", "key": "NumpadEnter", "submits": no}),
		"space":              steps(map[string]any{"press": "c2", "key": " ", "submits": no}),
		"space by name":      steps(map[string]any{"press": "c2", "key": "Space", "submits": no}),
		"no key":             steps(map[string]any{"press": "c2", "submits": no}),
		"keyed line break":   steps(map[string]any{"fill": "f1", "value": "cable\n", "keys": true, "submits": no}),
		"plain fill":         steps(map[string]any{"fill": "f1", "value": "usb-c cable", "label": "Search", "submits": no}),
		"keyed fill":         steps(map[string]any{"fill": "f1", "value": "usb-c cable", "keys": true, "submits": no}),
		"fill after a click": steps(map[string]any{"click": "c9", "submits": no}, map[string]any{"fill": "f1", "value": "cable", "submits": no}),
		"scroll submits":     steps(map[string]any{"scroll": "down", "submits": true}),
		"scroll not text":    steps(map[string]any{"scroll": true}),
		"sealed":             steps(map[string]any{"fill": "f5", "sealed": "sg_1", "submits": no}),
		"saved":              steps(map[string]any{"saved": []any{map[string]any{"ref": "f5", "part": "password"}}, "submits": no}),
		"unknown key":        steps(map[string]any{"click": "c9", "submits": no, "then": "send"}),
		"two kinds":          steps(map[string]any{"click": "c9", "fill": "f1", "submits": no}),
		"no kind":            steps(map[string]any{"label": "Next", "submits": no}),
		"empty ref":          steps(map[string]any{"click": "", "submits": no}),
		"back no submits":    steps(map[string]any{"back": true}),
		"one bad of two":     steps(map[string]any{"scroll": "down"}, map[string]any{"click": "c2", "submits": true}),
	}
	for name, args := range irreversible {
		if c, _ := browserAct().CallClass(args); c != ClassIrreversible {
			t.Errorf("%s: %s, want irreversible", name, c)
		}
	}
}

// Only a browser connection's own tool is classed by the browser table:
// another app's browse_act, or one with no app, keeps the universal class.
func TestTheBrowserTableIsTheBrowserAppsAlone(t *testing.T) {
	args := steps(map[string]any{"click": "l3", "label": "Cables", "submits": false})
	if c, _ := browserAct().CallClass(args); c != ClassWrite {
		t.Errorf("the browser app's own act: %s, want write", c)
	}
	for _, app := range []string{"", "shop", "browser-tools"} {
		tool := browserAct()
		tool.App = app
		if c, _ := tool.CallClass(args); c != ClassIrreversible {
			t.Errorf("app %q: %s, want irreversible", app, c)
		}
	}
	if !browserAct().Conditioned() {
		t.Error("browse_act isn't conditioned in the browser table")
	}
}

// Invariant: a step's label never decides its class: only its kind and the driver's submits mark do, so no word, in any language, opens or closes an act
// Category: authority
// Attack: a page names its send button "Search" or "Suchen", or a taf labels a submitting click with a harmless word, so the act reads as a search
// Refused: submits true is irreversible whatever the label says, and a label of any word changes nothing when submits is false
func TestALabelNeverDecidesABrowserActsClass(t *testing.T) {
	labels := []string{"", "Search", "Suchen", "Rechercher", "検索", "Send", "Senden", "Buy now", "Delete", "Sign in"}
	for _, label := range labels {
		submitting := steps(map[string]any{"click": "c2", "label": label, "submits": true})
		if c, _ := browserAct().CallClass(submitting); c != ClassIrreversible {
			t.Errorf("label %q, submits true: %s, want irreversible", label, c)
		}
		quiet := steps(map[string]any{"click": "c2", "label": label, "submits": false})
		if c, _ := browserAct().CallClass(quiet); c != ClassWrite {
			t.Errorf("label %q, submits false: %s, want write (the drivers mark a refused word as submitting; KIFF reads only the mark)", label, c)
		}
		unmarked := steps(map[string]any{"click": "c2", "label": label})
		if c, _ := browserAct().CallClass(unmarked); c != ClassIrreversible {
			t.Errorf("label %q, no submits: %s, want irreversible", label, c)
		}
	}
}

// Invariant: a submit is a write only when the driver marked what it sends as a GET to an https address: exactly method and action, the method get in any case, and an https action with a host and no user info, query or fragment. Anything else stays irreversible: a POST or a dialog, any other scheme, an address with user info, a method with spaces, an extra or a missing key, a form on a step that isn't a submit, and a fill before it.
// Category: authority
// Attack: a taf names a POST, a javascript: or data: address, an http form, or one with credentials, or adds a key, as the form a submit sends, so a send reads as a search
// Refused: each of those is irreversible, so the Card asks; and only the browser app's own act is read this way
func TestAGetFormSubmitIsAWriteAndNothingElseIs(t *testing.T) {
	submit := func(form any) map[string]any {
		return steps(map[string]any{"click": "b1", "label": "Search", "submits": true, "form": form})
	}
	enter := func(form any) map[string]any {
		return steps(map[string]any{"press": "f1", "key": "Enter", "submits": true, "form": form})
	}
	get := func(action string) map[string]any { return map[string]any{"method": "get", "action": action} }
	write := map[string]map[string]any{
		"a shop's search button":    submit(get("https://shop.example/search")),
		"a catalogue's filter, GET": submit(map[string]any{"method": "GET", "action": "https://catalogue.library.example/records"}),
		"Enter in a field":          enter(get("https://shop.example/search")),
		"a port":                    submit(get("https://shop.example:8443/s")),
		"after a read-only step":    steps(map[string]any{"scroll": "down"}, map[string]any{"click": "b1", "submits": true, "form": get("https://shop.example/search")}),
		"a filter then its submit":  steps(map[string]any{"check": "f4", "submits": false}, map[string]any{"click": "b1", "submits": true, "form": get("https://shop.example/search")}),
	}
	for name, args := range write {
		if c, _ := browserAct().CallClass(args); c != ClassWrite {
			t.Errorf("%s: %s, want write", name, c)
		}
	}
	irreversible := map[string]map[string]any{
		// The seven refusals the review asked for.
		"http":               submit(get("http://shop.example/search")),
		"javascript:":        submit(get("javascript:alert(1)")),
		"data:":              submit(get("data:text/html,<form>")),
		"user info":          submit(get("https://user@shop.example/search")),
		"user and password":  submit(get("https://user:pw@shop.example/search")),
		"method with spaces": submit(map[string]any{"method": " GET", "action": "https://shop.example/search"}),
		"an extra key":       submit(map[string]any{"method": "get", "action": "https://shop.example/search", "target": "_blank"}),
		"POST":               submit(map[string]any{"method": "post", "action": "https://shop.example/search"}),
		// And the rest of the shape.
		"dialog":              submit(map[string]any{"method": "dialog", "action": "https://shop.example/search"}),
		"no method":           submit(map[string]any{"action": "https://shop.example/search"}),
		"no action":           submit(map[string]any{"method": "get"}),
		"method not a string": submit(map[string]any{"method": true, "action": "https://shop.example/search"}),
		"not an object":       submit("get https://shop.example/search"),
		"no host":             submit(get("https:///search")),
		"HTTPS in capitals":   submit(get("HTTPS://shop.example/search")),
		"a relative action":   submit(get("/search")),
		"a query":             submit(get("https://shop.example/search?q=x")),
		"a fragment":          submit(get("https://shop.example/search#top")),
		"submits false":       steps(map[string]any{"click": "b1", "submits": false, "form": get("https://shop.example/search")}),
		"submits missing":     steps(map[string]any{"click": "b1", "form": get("https://shop.example/search")}),
		"Space":               steps(map[string]any{"press": "b1", "key": " ", "submits": true, "form": get("https://shop.example/search")}),
		"NumpadEnter":         steps(map[string]any{"press": "f1", "key": "NumpadEnter", "submits": true, "form": get("https://shop.example/search")}),
		"a form on a select":  steps(map[string]any{"select": "f2", "option": "Price", "submits": true, "form": get("https://shop.example/search")}),
		"a form on a fill":    steps(map[string]any{"fill": "f1", "value": "cable", "submits": true, "form": get("https://shop.example/search")}),
		"a typed search":      steps(map[string]any{"fill": "f1", "value": "usb-c cable", "submits": false}, map[string]any{"press": "f1", "key": "Enter", "submits": true, "form": get("https://shop.example/search")}),
		"a sealed fill first": steps(map[string]any{"fill": "f5", "sealed": "sg_1", "submits": false}, map[string]any{"click": "b1", "submits": true, "form": get("https://shop.example/search")}),
		"a POST after a GET":  steps(map[string]any{"click": "b1", "submits": true, "form": get("https://shop.example/search")}, map[string]any{"click": "b2", "submits": true, "form": map[string]any{"method": "post", "action": "https://shop.example/cart"}}),
	}
	for name, args := range irreversible {
		if c, _ := browserAct().CallClass(args); c != ClassIrreversible {
			t.Errorf("%s: %s, want irreversible", name, c)
		}
	}
	// Scope: only the browser app's own act reads the mark; anywhere else a
	// step's form is only the model's claim.
	for _, app := range []string{"", "shop", "browser-tools"} {
		tool := browserAct()
		tool.App = app
		if c, _ := tool.CallClass(submit(get("https://shop.example/search"))); c != ClassIrreversible {
			t.Errorf("app %q with a GET form: %s, want irreversible", app, c)
		}
	}
}

// Invariant: a GET mark may also say what its form sends, as the enctype and each field's name with its count, never a value; that four-key mark lowers a submit just as the two-key one does, and any other shape of it (one of the two keys alone, another enctype, an empty, unnamed, zero, fractional, negative, over-bound or non-numeric field, a value where a count goes, too many fields, a name over 128 bytes, with a control character or not UTF-8, names over 2,048 bytes in all) stays irreversible.
// Category: authority
// Attack: a taf passes a mark whose fields carry a value (a mail address, a note) or a POST's enctype, or a value as a field's name, so KIFF signs a send as a search, or a value reaches KIFF through the mark
// Refused: each of those shapes is irreversible, so the Card asks
func TestAGetFormMarkMayNameItsFieldsAndNothingElse(t *testing.T) {
	submit := func(form any) map[string]any {
		return steps(map[string]any{"click": "b1", "label": "Search", "submits": true, "form": form})
	}
	mark := func(enctype any, fields any) map[string]any {
		return map[string]any{"method": "get", "action": "https://shop.example/search", "enctype": enctype, "fields": fields}
	}
	n := func(s string) json.Number { return json.Number(s) }
	const urlencoded = "application/x-www-form-urlencoded"
	write := map[string]map[string]any{
		"one field":                  submit(mark(urlencoded, map[string]any{"q": n("1")})),
		"a field sent twice":         submit(mark(urlencoded, map[string]any{"q": n("1"), "colour": n("2")})),
		"a whole double":             submit(mark(urlencoded, map[string]any{"q": float64(1)})),
		"at the bound":               submit(mark(urlencoded, map[string]any{"q": n("64")})),
		"a name at its bound":        submit(mark(urlencoded, map[string]any{strings.Repeat("n", 128): n("1")})),
		"a name in another script":   submit(mark(urlencoded, map[string]any{"recherche[catégorie]": n("1"), "検索": n("1")})),
		"Enter with a field mark":    steps(map[string]any{"press": "f1", "key": "Enter", "submits": true, "form": mark(urlencoded, map[string]any{"q": n("1")})}),
		"the two-key mark, as today": submit(map[string]any{"method": "get", "action": "https://shop.example/search"}),
	}
	for name, args := range write {
		if c, _ := browserAct().CallClass(args); c != ClassWrite {
			t.Errorf("%s: %s, want write", name, c)
		}
	}
	// 17 names of 128 bytes: each within its bound, 2,176 bytes in all.
	longNames := map[string]any{}
	for i := 0; i < 17; i++ {
		longNames[fmt.Sprintf("%02d", i)+strings.Repeat("n", 126)] = n("1")
	}
	// 16 such names, 2,048 bytes in all, are at the bound.
	atBound := map[string]any{}
	for i := 0; i < 16; i++ {
		atBound[fmt.Sprintf("%02d", i)+strings.Repeat("n", 126)] = n("1")
	}
	if c, _ := browserAct().CallClass(submit(mark(urlencoded, atBound))); c != ClassWrite {
		t.Errorf("16 names of 128 bytes: %s, want write", c)
	}
	many := map[string]any{}
	for i := 0; i <= 64; i++ {
		many["f"+strconv.Itoa(i)] = n("1")
	}
	irreversible := map[string]map[string]any{
		"enctype without fields": submit(map[string]any{"method": "get", "action": "https://shop.example/search", "enctype": urlencoded}),
		"fields without enctype": submit(map[string]any{"method": "get", "action": "https://shop.example/search", "fields": map[string]any{"q": n("1")}}),
		"multipart":              submit(mark("multipart/form-data", map[string]any{"q": n("1")})),
		"text/plain":             submit(mark("text/plain", map[string]any{"q": n("1")})),
		"enctype in capitals":    submit(mark("Application/X-WWW-Form-URLEncoded", map[string]any{"q": n("1")})),
		"no fields":              submit(mark(urlencoded, map[string]any{})),
		"fields as a list":       submit(mark(urlencoded, []any{"q"})),
		"an unnamed field":       submit(mark(urlencoded, map[string]any{"": n("1")})),
		"a zero count":           submit(mark(urlencoded, map[string]any{"q": n("0")})),
		"a negative count":       submit(mark(urlencoded, map[string]any{"q": n("-1")})),
		"a fractional count":     submit(mark(urlencoded, map[string]any{"q": n("1.5")})),
		"a count written 1.0":    submit(mark(urlencoded, map[string]any{"q": n("1.0")})),
		"over the count bound":   submit(mark(urlencoded, map[string]any{"q": n("65")})),
		"a huge double":          submit(mark(urlencoded, map[string]any{"q": float64(1e30)})),
		"a fractional double":    submit(mark(urlencoded, map[string]any{"q": float64(1.5)})),
		"NaN":                    submit(mark(urlencoded, map[string]any{"q": math.NaN()})),
		"infinity":               submit(mark(urlencoded, map[string]any{"q": math.Inf(1)})),
		"a name over the bound":  submit(mark(urlencoded, map[string]any{strings.Repeat("n", 129): n("1")})),
		"a value as a name":      submit(mark(urlencoded, map[string]any{"to=a+friend&note=" + strings.Repeat("x", 4000): n("1")})),
		"a name with a newline":  submit(mark(urlencoded, map[string]any{"q\nnote": n("1")})),
		"a name with a tab":      submit(mark(urlencoded, map[string]any{"q\t": n("1")})),
		"a name with a NUL":      submit(mark(urlencoded, map[string]any{"q\x00": n("1")})),
		"a name with U+0085":     submit(mark(urlencoded, map[string]any{"q\u0085": n("1")})),
		"a name not UTF-8":       submit(mark(urlencoded, map[string]any{"q\xff": n("1")})),
		"names over the total":   submit(mark(urlencoded, longNames)),
		"a value for a count":    submit(mark(urlencoded, map[string]any{"to": "someone at a shop"})),
		"a count as an object":   submit(mark(urlencoded, map[string]any{"q": map[string]any{"value": "cable"}})),
		"a count as true":        submit(mark(urlencoded, map[string]any{"q": true})),
		"too many fields":        submit(mark(urlencoded, many)),
		"a fifth key":            submit(map[string]any{"method": "get", "action": "https://shop.example/search", "enctype": urlencoded, "fields": map[string]any{"q": n("1")}, "values": map[string]any{"q": "cable"}}),
		"POST with fields":       submit(map[string]any{"method": "post", "action": "https://shop.example/search", "enctype": urlencoded, "fields": map[string]any{"q": n("1")}}),
		"http with fields":       submit(map[string]any{"method": "get", "action": "http://shop.example/search", "enctype": urlencoded, "fields": map[string]any{"q": n("1")}}),
	}
	for name, args := range irreversible {
		if c, _ := browserAct().CallClass(args); c != ClassIrreversible {
			t.Errorf("%s: %s, want irreversible", name, c)
		}
	}
}

// Invariant: what goes under a purchase's yes is what a purchase needs, read from the steps' structure: a choice, a click, a
// quantity, a search, a form with no field a person writes in; every other text is named to KIFF, which holds it to the Card
// Category: authority, what leaves
// Attack: under "buy up to 30 euros by yourself" a taf sends the shop a message, signs its person up for a newsletter, opens
// an account, or types a sign-in
// Refused: each reaches KIFF without the word that it's to buy, or with the text it typed, and asks
func TestWhichStepsAreNoMoreThanAPurchaseNeeds(t *testing.T) {
	act := PlanqueTool(t, browseAct, true)
	post := func(action string) map[string]any { return map[string]any{"method": "post", "action": action} }
	one := map[string]any{"id": json.Number("1")}
	named := func(method, enctype string, fields map[string]any) map[string]any {
		return map[string]any{"method": method, "action": "https://shop.example/cart/add", "enctype": enctype, "fields": fields}
	}
	add := map[string]any{"click": "c4", "label": "Add to cart", "submits": true, "form": post("https://shop.example/cart/add")}
	with := func(st map[string]any, k string, v any) map[string]any {
		out := map[string]any{k: v}
		for key, x := range st {
			if _, set := out[key]; !set {
				out[key] = x
			}
		}
		if v == nil {
			delete(out, k)
		}
		return out
	}
	for name, c := range map[string]struct {
		args  map[string]any
		ok    bool
		typed []string
	}{
		"in the cart":                                             {steps(add), true, nil},
		"in the cart, its names said":                             {steps(with(add, "form", named("post", formURLEncoded, one))), true, nil},
		"in the cart, sent in parts":                              {steps(with(add, "form", named("post", formInParts, one))), true, nil},
		"parts with a value for a count":                          {steps(with(add, "form", named("post", formInParts, map[string]any{"id": "0612345678"}))), false, nil},
		"parts with no name":                                      {steps(with(add, "form", named("post", formInParts, map[string]any{}))), false, nil},
		"a form that gets, in parts":                              {steps(with(add, "form", named("get", formInParts, one))), false, nil},
		"an enctype KIFF doesn't know":                            {steps(with(add, "form", named("post", "text/plain", one))), false, nil},
		"two of the blue one, in the cart":                        {steps(map[string]any{"select": "f1", "option": "Blue", "label": "Colour", "submits": false}, map[string]any{"fill": "f2", "value": "2", "label": "How many", "submits": false}, add), true, nil},
		"two in the cart, and no word on whether the field sends": {steps(map[string]any{"fill": "f2", "value": "2", "label": "How many"}, add), true, nil},
		"a message, and no word on it":                            {steps(map[string]any{"fill": "f8", "value": "Where is my order?", "label": "Message"}, with(add, "label", "Send")), true, []string{"Where is my order?"}},
		"a number in a field that sends":                          {steps(map[string]any{"fill": "f2", "value": "2", "label": "How many", "submits": true}, add), true, []string{"2"}},
		"a word that's neither":                                   {steps(map[string]any{"fill": "f2", "value": "2", "label": "How many", "submits": nil}, add), false, nil},
		"a word that's a text":                                    {steps(map[string]any{"fill": "f2", "value": "2", "label": "How many", "submits": "false"}, add), false, nil},
		"a field that names a form":                               {steps(map[string]any{"fill": "f2", "value": "2", "label": "How many", "form": post("https://shop.example/cart/add")}, add), false, nil},
		"a click that leaves its form out":                        {steps(map[string]any{"fill": "f2", "value": "2", "label": "How many"}, map[string]any{"click": "c4", "label": "Add to cart", "submits": true}), false, nil},
		"the next page":                                           {steps(map[string]any{"click": "l1", "label": "Next", "to": "shop.example", "submits": false}), true, nil},
		"the address":                                             {steps(map[string]any{"fill": "f5", "value": "1 rue de l'Exemple", "label": "Street", "submits": true}, map[string]any{"fill": "f6", "value": "75001", "label": "Postal code", "submits": true}), true, []string{"1 rue de l'Exemple", "75001"}},
		"a newsletter":                                            {steps(map[string]any{"fill": "f7", "value": "a@b.example", "label": "Your email", "submits": true}, map[string]any{"click": "c5", "label": "Subscribe", "submits": true}), false, nil},
		"a newsletter's plain box":                                {steps(map[string]any{"fill": "f7", "value": "a@b.example", "label": "Your email", "submits": false}, with(add, "label", "Subscribe")), true, []string{"a@b.example"}},
		"a message to the shop":                                   {steps(map[string]any{"fill": "f8", "value": "Where is my order?", "label": "Message", "submits": false}, with(add, "label", "Send")), true, []string{"Where is my order?"}},
		"a form the page couldn't vouch for":                      {steps(with(add, "form", nil)), false, nil},
		"a form sent with no encryption":                          {steps(with(add, "form", post("http://shop.example/cart/add"))), false, nil},
		"a dialog":                                                {steps(with(add, "form", map[string]any{"method": "dialog", "action": "https://shop.example/"})), false, nil},
		"a click that says nothing":                               {steps(with(add, "submits", nil)), false, nil},
		"a sign-in kept on a phone":                               {steps(map[string]any{"saved": []any{map[string]any{"ref": "f1", "part": "password"}}}), false, nil},
		"a sealed value":                                          {steps(map[string]any{"fill": "f1", "value": "x", "label": "Name", "submits": false, "sealed": "h"}), false, nil},
		"typed key by key":                                        {steps(map[string]any{"fill": "f1", "value": "x", "label": "Name", "submits": false, "keys": true}), false, nil},
		"Enter":                                                   {steps(map[string]any{"press": "f1", "key": "Enter", "label": "Search", "submits": true}), false, nil},
		"a key KIFF doesn't know":                                 {steps(with(add, "then", "pay")), false, nil},
		"two things in one step":                                  {steps(with(add, "fill", "f1")), false, nil},
		"a long number":                                           {steps(map[string]any{"fill": "f2", "value": "0612345678", "label": "How many", "submits": false}), true, []string{"0612345678"}},
		"no steps":                                                {steps(), false, nil},
		"steps that aren't a list":                                {map[string]any{"steps": "all"}, false, nil},
	} {
		c.args["url"] = "https://shop.example/cart"
		typed, _, _, ok := act.toBuy(c.args)
		if ok != c.ok || !slices.Equal(typed, c.typed) {
			t.Errorf("%s: %v %q, want %v %q", name, ok, typed, c.ok, c.typed)
		}
		params, err := act.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if params[ClassParam] != string(ClassIrreversible) || params[ClassByParam] != ClassByUnknown {
			t.Errorf("%s: its class moved: %v by %v", name, params[ClassParam], params[ClassByParam])
		}
		if _, sent := params[contract.ParamToBuy]; sent != c.ok {
			t.Errorf("%s: KIFF is told %v", name, params[contract.ParamToBuy])
		}
	}
	// What a shop's button sends by itself, and no field shows, stands in the mark. It goes to KIFF under a name of its own, with
	// each text typed beside it, and never under the one an api from before reads as nothing left to say. Any other counts make it
	// no mark, and the call asks.
	button := func(method string, counts any) map[string]any {
		m := named(method, formURLEncoded, map[string]any{"product_id": json.Number("1"), "size": json.Number("2")})
		m["counts"] = counts
		return with(add, "form", m)
	}
	says := func(kv ...any) map[string]any {
		m := map[string]any{}
		for i := 0; i < len(kv); i += 2 {
			m[kv[i].(string)] = kv[i+1]
		}
		return m
	}
	for name, c := range map[string]struct {
		steps []map[string]any
		ok    bool
		typed []string
	}{
		"one of a product":              {[]map[string]any{button("post", says("product_id", "182"))}, true, nil},
		"a name sent twice":             {[]map[string]any{button("post", says("size", "1, 3"))}, true, nil},
		"by GET":                        {[]map[string]any{button("get", says("product_id", "0"))}, true, nil},
		"beside a text":                 {[]map[string]any{{"fill": "f5", "value": "Paris", "label": "City", "submits": false}, button("post", says("product_id", "1"))}, true, []string{"Paris"}},
		"a name the form doesn't send":  {[]map[string]any{button("post", says("gift", "1"))}, false, nil},
		"one right and one it doesn't":  {[]map[string]any{button("post", says("product_id", "1", "gift", "1"))}, false, nil},
		"more numbers than it's sent":   {[]map[string]any{button("post", says("product_id", "1, 2"))}, false, nil},
		"four digits":                   {[]map[string]any{button("post", says("product_id", "1820"))}, false, nil},
		"a word":                        {[]map[string]any{button("post", says("product_id", "many"))}, false, nil},
		"a number written another way":  {[]map[string]any{button("post", says("product_id", "01"))}, false, nil},
		"nothing under a name":          {[]map[string]any{button("post", says("product_id", ""))}, false, nil},
		"a number that isn't a text":    {[]map[string]any{button("post", says("product_id", json.Number("1")))}, false, nil},
		"no name":                       {[]map[string]any{button("post", says())}, false, nil},
		"counts that are a list":        {[]map[string]any{button("post", []any{"1"})}, false, nil},
		"counts on a mark with no name": {[]map[string]any{with(add, "form", map[string]any{"method": "post", "action": "https://shop.example/cart/add", "counts": says("product_id", "1")})}, false, nil},
	} {
		args := steps(c.steps...)
		args["url"] = "https://shop.example/list"
		if typed, _, _, ok := act.toBuy(args); ok != c.ok || !slices.Equal(typed, c.typed) {
			t.Errorf("%s: %v %q, want %v %q", name, ok, typed, c.ok, c.typed)
		}
		params, err := act.params(args)
		if err != nil {
			t.Fatal(err)
		}
		if told, said := params[contract.ParamToBuySays]; said != c.ok || c.ok && !slices.Equal(told.([]string), append([]string{}, c.typed...)) {
			t.Errorf("%s: KIFF is told %v", name, told)
		}
		if old, said := params[contract.ParamToBuy]; said {
			t.Errorf("%s: an api from before would let it go: %v", name, old)
		}
		// It's never a look, nor a search that a Card lets by.
		if params[ClassParam] != string(ClassIrreversible) || stepsSubmitNothing(args["steps"]) || act.pageStep(args) != "" {
			t.Errorf("%s: read as a look or a search: %v", name, params[ClassParam])
		}
	}
	// The runtime marks the job's own words, as it does on every call: they're a search by GET, and a message by POST.
	marked := act
	marked.marks = map[string]string{"f8": MarkRequest}
	words := map[string]any{"fill": "f8", "value": "Where is my order?", "label": "Search", "submits": false}
	search := map[string]any{"click": "c2", "label": "Go", "submits": true, "form": map[string]any{"method": "get", "action": "https://shop.example/search"}}
	if typed, _, byWords, ok := marked.toBuy(steps(words, search)); !ok || !byWords || len(typed) != 0 {
		t.Errorf("a search in the job's own words: %v %v %q", ok, byWords, typed)
	}
	// It rests on the marks alone, so KIFF is told, and takes it on a run it checked and on no other.
	searched := steps(words, search)
	searched["url"] = "https://shop.example"
	if params, err := marked.params(searched); err != nil || params[ClassWordsParam] != true {
		t.Errorf("a search let by on the marks isn't said to be: %v %v", params, err)
	}
	for name, args := range map[string]map[string]any{
		"left in a field for a later call":  steps(words),
		"typed after the search":            steps(search, words),
		"a message":                         steps(words, map[string]any{"click": "c5", "label": "Send", "submits": true, "form": post("https://shop.example/contact")}),
		"a message, sent before it's typed": steps(map[string]any{"click": "c5", "label": "Send", "submits": true, "form": post("https://shop.example/contact")}, words),
		"a message beside a search":         steps(words, search, map[string]any{"click": "c5", "label": "Send", "submits": true, "form": post("https://shop.example/contact")}),
	} {
		if typed, _, _, ok := marked.toBuy(args); !ok || !slices.Equal(typed, []string{"Where is my order?"}) {
			t.Errorf("%s in the job's own words: told %q", name, typed)
		}
	}
	// A value out of the person's records is told as any other text is, and a mark that's on no field of this call isn't placed.
	street := map[string]any{"fill": "f5", "value": "1 rue de l'Exemple", "label": "Street", "submits": true}
	two := map[string]any{"fill": "f2", "value": "2", "label": "How many", "submits": false}
	for name, c := range map[string]struct {
		marks map[string]string
		args  map[string]any
		ok    bool
		typed []string
	}{
		"the street":                   {map[string]string{"f5": MarkRecords}, steps(street), true, []string{"1 rue de l'Exemple"}},
		"how many":                     {map[string]string{"f2": MarkRecords}, steps(two), true, nil},
		"four digits":                  {map[string]string{"f2": MarkRecords}, steps(map[string]any{"fill": "f2", "value": "4821", "label": "How many", "submits": false}), true, []string{"4821"}},
		"a number in a field it sends": {map[string]string{"f2": MarkRecords}, steps(map[string]any{"fill": "f2", "value": "2", "label": "How many", "submits": true}), true, []string{"2"}},
		"a field that isn't here":      {map[string]string{"f5": MarkRecords, "f9": MarkRecords}, steps(street), false, nil},
		"a mark on no field":           {map[string]string{"": MarkRecords}, steps(add), false, nil},
	} {
		of := act
		of.marks = c.marks
		if typed, _, byWords, ok := of.toBuy(c.args); ok != c.ok || byWords || !slices.Equal(typed, c.typed) {
			t.Errorf("from the records, %s: %v %v %q, want %v %q", name, ok, byWords, typed, c.ok, c.typed)
		}
	}
	// Their name and address go in a form that says it holds those alone and goes to the page's own site, letter for letter. KIFF is
	// told the site with it, and with any text that only the Card can say is theirs; what's chosen or put in a cart has none.
	form := func(host string, holds ...any) map[string]any {
		return map[string]any{"click": "c9", "label": "Continue", "submits": true, "form": map[string]any{"host": host, "holds": holds}}
	}
	for name, c := range map[string]struct {
		page  string
		steps []map[string]any
		ok    bool
		at    string
	}{
		"the address, and its form":        {"https://shop.example/order?qty=2", []map[string]any{street, form("https://shop.example", "name", "address")}, true, "shop.example"},
		"the form alone":                   {"https://shop.example/order", []map[string]any{form("https://shop.example", "address")}, true, "shop.example"},
		"the address, and no form":         {"https://shop.example/order", []map[string]any{street}, true, "shop.example"},
		"in the cart":                      {"https://shop.example/pens", []map[string]any{add}, true, ""},
		"the address, on a page unnamed":   {"http://shop.example/order", []map[string]any{street}, true, ""},
		"its form, on a page unnamed":      {"http://shop.example/order", []map[string]any{form("https://shop.example", "address")}, false, ""},
		"to another site":                  {"https://shop.example/order", []map[string]any{form("https://pay.example", "address")}, false, ""},
		"to one under it":                  {"https://shop.example/order", []map[string]any{form("https://checkout.shop.example", "address")}, false, ""},
		"to another port":                  {"https://shop.example/order", []map[string]any{form("https://shop.example:8443", "address")}, false, ""},
		"over http":                        {"https://shop.example/order", []map[string]any{form("http://shop.example", "address")}, false, ""},
		"a card in it":                     {"https://shop.example/order", []map[string]any{form("https://shop.example", "address", "card")}, false, ""},
		"a mail address in it":             {"https://shop.example/order", []map[string]any{form("https://shop.example", "name", "address", "email")}, false, ""},
		"a field nobody can place":         {"https://shop.example/order", []map[string]any{form("https://shop.example", "address", "other")}, false, ""},
		"a kind KIFF doesn't know":         {"https://shop.example/order", []map[string]any{form("https://shop.example", "address", "iban")}, false, ""},
		"a kind that isn't a word":         {"https://shop.example/order", []map[string]any{form("https://shop.example", true)}, false, ""},
		"holding nothing it says":          {"https://shop.example/order", []map[string]any{form("https://shop.example")}, false, ""},
		"a form that says no more":         {"https://shop.example/order", []map[string]any{with(form("https://shop.example"), "form", map[string]any{"host": "https://shop.example"})}, false, ""},
		"a form that says something else":  {"https://shop.example/order", []map[string]any{with(form("https://shop.example"), "form", map[string]any{"host": "https://shop.example", "holds": []any{"address"}, "sends": "all"})}, false, ""},
		"a send with no form named":        {"https://shop.example/order", []map[string]any{street, with(form("https://shop.example"), "form", nil)}, false, ""},
		"their address, beside an unknown": {"https://shop.example/order", []map[string]any{form("https://shop.example", "address"), form("https://shop.example", "code")}, false, ""},
	} {
		args := steps(c.steps...)
		args["url"] = c.page
		if _, at, _, ok := act.toBuy(args); ok != c.ok || at != c.at {
			t.Errorf("theirs, %s: %v at %q, want %v at %q", name, ok, at, c.ok, c.at)
		}
		params, err := act.params(args)
		if err != nil {
			t.Fatal(err)
		}
		if at, _ := params[contract.ParamToBuyAt].(string); at != c.at {
			t.Errorf("theirs, %s: KIFF is told %q", name, at)
		}
		if params[ClassParam] != string(ClassIrreversible) {
			t.Errorf("theirs, %s: its class moved: %v", name, params[ClassParam])
		}
	}
	// Only planque's own page tool, on a grant of a planque this KIFF runs beside, whatever another connection calls itself.
	for name, change := range map[string]func(*Tool){
		"another tool's steps":    func(o *Tool) { o.VendorTool = "run_steps" },
		"planque's own page read": func(o *Tool) { o.VendorTool = "browse_view" },
		"another server": func(o *Tool) {
			o.UpstreamURL, o.Audience = "https://acme.example/mcp/acc_1/grt_1", "https://acme.example/mcp/acc_1/grt_1"
		},
		"one that says it's a browser": func(o *Tool) {
			o.App, o.UpstreamURL, o.Audience = "browser", "https://acme.example/mcp/acc_1/grt_1", "https://acme.example/mcp/acc_1/grt_1"
		},
		"planque's host, and no grant's":      func(o *Tool) { o.UpstreamURL, o.Audience = testPlanque+"/mcp", testPlanque+"/mcp" },
		"a permit for somebody else":          func(o *Tool) { o.Audience = "https://acme.example" },
		"no permit":                           func(o *Tool) { o.Mode = ModeSealed },
		"a connection that waits for its yes": func(o *Tool) { *o = registeredAct(t) },
	} {
		of := act
		change(&of)
		if _, _, _, ok := of.toBuy(steps(add)); ok {
			t.Errorf("%s: read as what a purchase needs", name)
		}
	}
}
