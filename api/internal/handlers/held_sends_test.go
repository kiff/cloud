package handlers

import (
	"encoding/json"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: whoever is asked about a step that sends something of theirs reads what goes and to which site, and nothing is named
// that isn't all of it
// Category: authority, privacy
// Attack: a step sends a second value that the sentence leaves out, typed, picked or by a part that KIFF doesn't know; a saved value, or arguments that can't be read, pass as "this sends
// X"; a site dresses its name up as another's; or the value stands in a mail, on a lock screen
// Refused: each keeps the sentence that names nothing, or says how many more; the view a mail is made from never names one
func TestAHeldStepSaysWhatItSendsAndWhere(t *testing.T) {
	en := words.Of("en")
	held := func(why, action, args string) (map[string]any, mandate.Exception) {
		e := mandate.Exception{Action: action, Breaches: []mandate.Breach{{Outcome: mandate.OutcomeLimitReached}}, Request: mandate.Request{Action: action, Class: mandate.ClassIrreversible, OwnerAsk: words.OwnerAskEachCall, EachCallWhy: why}}
		// It waits on a Card that opens it: the reason is that each call asks.
		return map[string]any{"arguments": json.RawMessage(args), "breaches": []map[string]any{askBreach(words.OwnerAskEachCall)}}, e
	}
	general := en.HeldRecordsOut()
	for name, c := range map[string]struct{ why, action, args, want string }{
		"a town in a site's search box": {"records", "browse_act_h7k2", `{"url":"https://www.meteo.example/previsions","steps":[{"fill":"f1","value":"Dijon"},{"click":"b2"}]}`,
			`This sends "Dijon" to meteo.example, so check it before you approve it`},
		"two":                        {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"fill":"f2","value":"Lyon"}]}`, `This sends "Ana" and "Lyon" to a.example, so check them before you approve it`},
		"more":                       {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"fill":"f2","value":"Lyon"},{"select":"f3","option":"69001","label":"Postcode"}]}`, `This sends "Ana" and 2 more to a.example, so check them before you approve it`},
		"one of them typed twice":    {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"fill":"f1","value":" Ana "}]}`, `This sends "Ana" to a.example, so check it before you approve it`},
		"a long one":                 {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"` + strings.Repeat("a", 90) + `"}]}`, `This sends "` + strings.Repeat("a", 59) + `…" to a.example, so check it before you approve it`},
		"a saved value beside it":    {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"saved":"address"}]}`, general},
		"an option picked":           {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"select":"f2","option":"Paris","label":"City","submits":false}]}`, `This sends "Ana" and "Paris" to a.example, so check them before you approve it`},
		"a search sent by Enter":     {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana","label":"Search","submits":false},{"press":"f1","key":"Enter","label":"Search","submits":true,"form":{"method":"get","action":"https://a.example/s"}}]}`, `This sends "Ana" to a.example, so check it before you approve it`},
		"a form that has more in it": {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"click":"b1","label":"Send","submits":true,"form":{"method":"post","action":"https://a.example/s","enctype":"x","fields":{"name":1,"n":1},"counts":{"n":"3"}}}]}`, general},
		"a form's names":             {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"click":"b1","label":"Send","submits":true,"form":{"method":"post","action":"https://a.example/s","enctype":"x","fields":{"name":1,"token":1}}}]}`, `This sends "Ana" to a.example, so check it before you approve it`},
		"a box ticked":               {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"check":"c1","label":"Married"}]}`, general},
		"a part nobody knows":        {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana","also":"Lyon"}]}`, general},
		"a kind nobody knows":        {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"drop":"f2","file":"x"}]}`, general},
		"two kinds in one step":      {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana","select":"f2","option":"Paris"}]}`, general},
		"a value that isn't text":    {"records", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"},{"fill":"f1","value":{"x":1}}]}`, general},
		"no page said":               {"records", "browse_act", `{"steps":[{"fill":"f1","value":"Ana"}]}`, general},
		"arguments let go":           {"records", "browse_act", ``, general},
		"a page opened, typed none":  {"records", "browse_open", `{"url":"https://a.example/?q=Ana"}`, general},
		"asked for another reason":   {"", "browse_act", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"}]}`, ""},
	} {
		v, e := held(c.why, c.action, c.args)
		asMailed, _ := withHeldWords(v, e, "https://app.example", en)["reason_text"].(string)
		if strings.Contains(asMailed, "Ana") || strings.Contains(asMailed, "Dijon") {
			t.Errorf("%s: what a mail is made from names it: %q", name, asMailed)
		}
		got, _ := sayingWhatGoes(v, e, json.RawMessage(c.args), en)["reason_text"].(string)
		if c.want != "" && !strings.Contains(got, c.want) || c.want == "" && got != asMailed {
			t.Errorf("%s: %q, want %q", name, got, c.want)
		}
	}
	// A page tool under a name of its connection's own is known by its vendor's.
	named, e := held("records", "fill_the_box", `{"url":"https://a.example/","steps":[{"fill":"f1","value":"Ana"}]}`)
	named["vendor_tool"] = "browse_act"
	if got := askedAs(named, e, "", en)["reason_text"].(string); !strings.HasPrefix(got, `This sends "Ana" to a.example`) {
		t.Errorf("by its vendor's name: %q", got)
	}
	// Their own letters are theirs, in any script; what hides, or ends the quote early to name another site, isn't said.
	for value, named := range map[string]bool{"Marsannay-la-Côte, au bord des vignes": true, "ディジョン": true, "l’Été d'Ana": true, "Ana\u202eevil": false, "A\u200bna": false,
		`Ana" to good.example, or "x`: false, "Ana” to good.example": false, "« x": false} {
		raw, _ := json.Marshal(map[string]any{"url": "https://a.example/", "steps": []any{map[string]any{"fill": "f1", "value": value}}})
		v, e := held("records", "browse_act", string(raw))
		want := general
		if named {
			want = `This sends "` + value + `" to a.example, so check it before you approve it`
		}
		if got := askedAs(v, e, "", en)["reason_text"].(string); got != want {
			t.Errorf("%q: %q, want %q", value, got, want)
		}
	}
	// Every language that says recordsOut in its own words names what goes too, and no other does.
	langs := append([]words.Lang{"pt-BR"}, words.All...)
	for l := range words.EmailMore {
		langs = append(langs, words.Lang(l))
	}
	for _, lang := range langs {
		w := words.Of(lang)
		line := w.HeldSends([]string{"Dijon"}, "a.example")
		if (line == "") != (w.HeldRecordsOut() == "") {
			t.Errorf("%s: %q beside %q", lang, line, w.HeldRecordsOut())
		}
		for n, values := range [][]string{{"V1"}, {"V1", "V2"}, {"V1", "V2", "V3"}} {
			if line := w.HeldSends(values, "a.example"); line != "" && (strings.Contains(line, "%!") || !strings.Contains(line, "V1") || !strings.Contains(line, "a.example") || n == 2 && !strings.Contains(line, "2")) {
				t.Errorf("%s, %d values: %q", lang, n+1, line)
			}
		}
	}
}
