package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/contract"
)

// Invariant: whoever is asked about a step on a page reads where its form goes and each number it sends that no step before it
// says, and never how often a name is sent, which reads as another quantity
// Category: what a yes is given to
// Attack: a shop's script that sends twenty under a card that reads "quantity: 1"
// Refused: the card reads "quantity: 20", and no other number under that name
func TestAHeldPageStepShowsWhereItGoesAndHowMany(t *testing.T) {
	const act = "browse_act_k3x9"
	const click = `{"click":"c1","label":"Add to cart","submits":true,"form":%}`
	call := func(form string) string {
		return `{"steps":[{"fill":"f2","label":"How many","submits":false,"value":"2"},` + strings.Replace(click, "%", form, 1) + `],"url":"https://shop.example/list"}`
	}
	const cart = `"action":"https://shop.example/cart/add","enctype":"application/x-www-form-urlencoded","fields":{"product_id":1,"quantity":1,"size":2},"method":"post"`
	for name, c := range map[string]struct {
		action, form string
		want         string // "" where it's shown as it came
		lines        []string
	}{
		"a number no field shows": {act, `{` + cart + `,"counts":{"quantity":"20"}}`, `{"sends":{"quantity":"20"},"to":"https://shop.example/cart/add"}`,
			[]string{"    form:", "      sends:", "        quantity: 20", "      to: https://shop.example/cart/add"}},
		"two, one of them twice": {act, `{` + cart + `,"counts":{"product_id":"182","size":"1, 3"}}`, `{"sends":{"product_id":"182","size":"1, 3"},"to":"https://shop.example/cart/add"}`,
			[]string{"        product_id: 182", "        size: 1, 3"}},
		"none, so where it goes alone": {act, `{` + cart + `}`, `{"to":"https://shop.example/cart/add"}`, []string{"      to: https://shop.example/cart/add"}},
		"a search":                     {act, `{"action":"https://shop.example/find","enctype":"application/x-www-form-urlencoded","fields":{"q":1},"method":"get","search":true}`, `{"to":"https://shop.example/find"}`, nil},
		"the unmarked tool's own name": {"browse_act", `{` + cart + `}`, `{"to":"https://shop.example/cart/add"}`, nil},
		// What KIFF can't read whole is shown whole.
		"a form's site alone":             {act, `{"host":"pay.example"}`, "", []string{"      host: pay.example"}},
		"a key KIFF doesn't know":         {act, `{` + cart + `,"counts":{"quantity":"1"},"gift":"yes"}`, "", []string{"      gift: yes"}},
		"a number under no name of it":    {act, `{` + cart + `,"counts":{"gift":"1"}}`, "", []string{"        gift: 1"}},
		"more numbers than it's sent":     {act, `{` + cart + `,"counts":{"quantity":"1, 2"}}`, "", nil},
		"four digits":                     {act, `{` + cart + `,"counts":{"quantity":"2026"}}`, "", nil},
		"counts that hold nothing":        {act, `{` + cart + `,"counts":{}}`, "", nil},
		"a mark that says no address":     {act, `{"method":"post","fields":{"q":1}}`, "", nil},
		"another tool that says the same": {"run_steps", `{` + cart + `}`, "", nil},
	} {
		args := call(c.form)
		want := args
		if c.want != "" {
			want = call(c.want)
		}
		got := shownArguments(c.action, json.RawMessage(args))
		var a, b any
		if json.Unmarshal(got, &a) != nil || json.Unmarshal([]byte(want), &b) != nil {
			t.Fatalf("%s: %s", name, got)
		}
		x, _ := json.Marshal(a)
		y, _ := json.Marshal(b)
		if string(x) != string(y) {
			t.Errorf("%s:\n got %s\nwant %s", name, x, y)
		}
		v := withHeldWords(map[string]any{"arguments": json.RawMessage(args)}, mandate.Exception{ID: "e", Action: c.action}, "https://app.example", wordsIn("en"))
		lines := v["details"].([]string)
		for _, l := range c.lines {
			if !slices.ContainsFunc(lines, func(s string) bool { return strings.TrimSpace(s) == strings.TrimSpace(l) }) {
				t.Errorf("%s: no line %q in\n%s", name, l, strings.Join(lines, "\n"))
			}
		}
		if c.want == "" {
			continue
		}
		if s, _ := json.Marshal(v); strings.Contains(string(s), "fields") || strings.Contains(string(s), "quantity: 1\"") || strings.Contains(string(s), "enctype") {
			t.Errorf("%s: how often a name is sent is shown: %s", name, s)
		}
	}
}

// The apps' list and one held call are shown that view, and what's kept, decided on and held to is the whole mark.
func TestTheAppsAreShownThatViewAndTheRecordStaysWhole(t *testing.T) {
	const whole = `{"url":"https://shop.example/list","steps":[{"click":"c1","label":"Add to cart","submits":true,"form":{"method":"post","action":"https://shop.example/cart/add","enctype":"application/x-www-form-urlencoded","fields":{"quantity":1},"counts":{"quantity":"20"}}}]}`
	store := mandate.NewMemoryStore()
	e := mandate.Exception{ID: "exc-cart", TenantID: "t1", ProposalID: "tc-cart", Action: "browse_act_k3x9", Subject: "shop", CreatedAt: time.Date(2026, 12, 28, 9, 0, 0, 0, time.UTC),
		Request: mandate.Request{Domain: "gateway"}, Status: mandate.ExceptionHeld}
	if err := store.SaveException(t.Context(), e); err != nil {
		t.Fatal(err)
	}
	rec := &outcomeAndArgs{args: map[string]json.RawMessage{"tc-cart": json.RawMessage(whole)}}
	mux := http.NewServeMux()
	NewMandatesHandler(store, nil, WithMandatesToolOutcomes(rec)).Register(mux)
	for _, path := range []string{"/v1/me/card-exceptions", "/v1/me/card-exceptions/exc-cart"} {
		body := do(t, mux, owner(), http.MethodGet, path, nil).Body.String()
		if !strings.Contains(body, `"form":{"sends":{"quantity":"20"},"to":"https://shop.example/cart/add"}`) || !strings.Contains(body, "quantity: 20") {
			t.Errorf("%s: %s", path, body)
		}
		if strings.Contains(body, `"fields"`) || strings.Contains(body, "enctype") {
			t.Errorf("%s shows how often a name is sent: %s", path, body)
		}
	}
	if string(rec.args["tc-cart"]) != whole {
		t.Errorf("the record changed: %s", rec.args["tc-cart"])
	}
	if !contract.IsBrowseAct("browse_act_k3x9") || contract.IsBrowseAct("browse_act_K3X9") || contract.IsBrowseAct("browse_action") {
		t.Error("the page's tool is known by another name")
	}
}
