package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// Invariant: a person's own word may decide a tool only where nothing but its name held it
// Category: authority
// Attack: they say that a tool only changes something, and it moves money, deletes, writes to somebody, hands out access or a link, or
// KIFF has read what it does
// Refused: such a tool has no digest to sign, so no word of theirs is taken for it; and none for a call that carries a sum
func TestWhichToolsAPersonsOwnWordDecides(t *testing.T) {
	tool := func(app, name, props string, as ...func(*Tool)) Tool {
		x := realTool{app, name, ""}.managed()
		x.InputSchema = json.RawMessage(`{"type":"object","properties":{` + props + `}}`)
		for _, f := range as {
			f(&x)
		}
		return x
	}
	note := `"note":{"type":"string"}`
	for name, c := range map[string]struct {
		tool Tool
		has  bool
	}{
		"a verb nobody knows":          {tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note), true},
		"one of another kind of app":   {tool("studiotime", "STUDIOTIME_BOOK_ROOM", `"room":{"type":"string"},"at":{"type":"string"}`), true},
		"a change nothing proves":      {tool("acmecrm", "ACMECRM_ADD_LABEL", note), true},
		"a look, by its vendor":        {tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) { x.ReadOnly = true }), false},
		"destructive, by its vendor":   {tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) { x.DestructiveHint = true }), false},
		"money, by its connection":     {tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) { x.Money = true }), false},
		"an amount, by its connection": {tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) { x.AmountArg = "amount" }), false},
		"a word of money":              {tool("acmecrm", "ACMECRM_CREATE_REFUND", note), false},
		"a delete":                     {tool("acmecrm", "ACMECRM_DELETE_LABEL", note), false},
		"a send":                       {tool("acmecrm", "ACMECRM_SEND_NOTE", note), false},
		"access":                       {tool("acmecrm", "ACMECRM_CREATE_SHARE_LINK", note), false},
		"an address":                   {tool("acmecrm", "ACMECRM_LOG_ACTIVITY", `"to":{"type":"string"}`), false},
		"a row of ours":                {tool("quickbooks", "QUICKBOOKS_QUERY_INVOICES", note), false},
		"nothing of what it takes":     {tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) { x.InputSchema = nil }), false},
	} {
		class, by := c.tool.ClassBy()
		if of := c.tool.SaidOf(class, by); (of != "") != c.has {
			t.Errorf("%s (%s, %s): digest %q, want one: %v", name, class, by, of, c.has)
		}
	}
	// Each of them by itself, whatever else has held the call: the same tool has a digest without it.
	plain := tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note)
	if plain.SaidOf(ClassIrreversible, ClassByUnproved) == "" || plain.SaidOf(ClassIrreversible, ClassByUnknown) == "" {
		t.Fatal("a tool that only its name held has no digest")
	}
	for name, x := range map[string]Tool{
		"a look, by its vendor":    tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) { x.ReadOnly = true }),
		"money, by its connection": tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) { x.Money = true }),
		"an amount":                tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) { x.AmountArg = "amount" }),
		"one that hands over":      tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) { x.HandOver = true }),
		"an answer with a key in it": tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note, func(x *Tool) {
			x.OutputSchema = json.RawMessage(`{"type":"object","properties":{"api_key":{"type":"string"}}}`)
		}),
		"one named for access":      tool("acmecrm", "ACMECRM_CREATE_SHARE_LINK", note),
		"one that KIFF has read":    tool("quickbooks", "QUICKBOOKS_QUERY_INVOICES", note),
		"one that reaches somebody": tool("acmecrm", "ACMECRM_LOG_ACTIVITY", `"to":{"type":"string"}`),
	} {
		for _, by := range []string{ClassByUnproved, ClassByUnknown} {
			if x.SaidOf(ClassIrreversible, by) != "" {
				t.Errorf("%s (%s): a word of theirs is taken for it", name, by)
			}
		}
	}
	if plain.SaidOf(ClassIrreversible, "") != "" || plain.SaidOf(ClassWrite, ClassByUnproved) != "" {
		t.Error("one whose class a rule gave, or that isn't held: a word of theirs is taken for it")
	}
	log := tool("acmecrm", "ACMECRM_LOG_ACTIVITY", note+`,"price":{"type":"number"}`)
	for name, c := range map[string]struct {
		args map[string]any
		sent bool
	}{
		"a note":           {map[string]any{"note": "rang them"}, true},
		"a sum in a note":  {map[string]any{"note": "€50"}, false},
		"a note on a sum":  {map[string]any{"note": "they paid €50 in March"}, true},
		"a sum in a field": {map[string]any{"note": "rang them", "price": json.Number("50")}, false},
	} {
		p, err := log.params(c.args)
		if err != nil {
			t.Fatal(err)
		}
		if got := p[SaidOfParam] != nil; got != c.sent {
			t.Errorf("%s: the call names its tool %v, want %v", name, got, c.sent)
		}
	}
}

// Invariant: the digest is of what a tool takes, and of which tool it is
// Category: correctness
// Attack: a field comes, goes or changes after the yes and the word still counts; or a vendor rewrites a sentence and everybody is asked anew
// Refused: a change of a field, its type, its values or what's required is another digest; a word beside one isn't, wherever the schema puts it
func TestTheDigestOfATool(t *testing.T) {
	of := func(name, schema string) string {
		x := realTool{"acmecrm", name, ""}.managed()
		x.InputSchema = json.RawMessage(schema)
		class, by := x.ClassBy()
		return x.SaidOf(class, by)
	}
	const base = `{"type":"object","description":"Logs it.","properties":{"title":{"type":"string","description":"What to call it"},"kind":{"type":"string","enum":["call","visit"]}},"required":["title"]}`
	was := of("ACMECRM_LOG_ACTIVITY", base)
	if !strings.HasPrefix(was, "sha256:") {
		t.Fatalf("no digest: %q", was)
	}
	for name, schema := range map[string]string{
		"its words":       strings.Replace(strings.Replace(base, "Logs it.", "Logs an activity.", 1), "What to call it", "Its name", 1),
		"its order":       `{"required":["title"],"properties":{"kind":{"enum":["call","visit"],"type":"string"},"title":{"type":"string"}},"type":"object"}`,
		"an example more": strings.Replace(base, `"What to call it"`, `"What to call it","examples":["Call Ana"]`, 1),
	} {
		if got := of("ACMECRM_LOG_ACTIVITY", schema); got != was {
			t.Errorf("%s: another digest", name)
		}
	}
	other := realTool{"othercrm", "ACMECRM_LOG_ACTIVITY", ""}.managed()
	other.InputSchema = json.RawMessage(base)
	for name, got := range map[string]string{
		"the same name in another app": other.SaidOf(ClassIrreversible, ClassByUnknown),
		"a field more":                 of("ACMECRM_LOG_ACTIVITY", strings.Replace(base, `"kind":{`, `"public":{"type":"boolean"},"kind":{`, 1)),
		"the field called title":       of("ACMECRM_LOG_ACTIVITY", strings.Replace(base, `"title":{"type":"string","description":"What to call it"},`, "", 1)),
		"another type":                 of("ACMECRM_LOG_ACTIVITY", strings.Replace(base, `"title":{"type":"string"`, `"title":{"type":"object"`, 1)),
		"a value more":                 of("ACMECRM_LOG_ACTIVITY", strings.Replace(base, `"visit"]`, `"visit","post"]`, 1)),
		"no longer required":           of("ACMECRM_LOG_ACTIVITY", strings.Replace(base, `,"required":["title"]`, "", 1)),
		"another tool of the app":      of("ACMECRM_START_TIMER", base),
	} {
		if got == was || got == "" {
			t.Errorf("%s: digest %q, want another", name, got)
		}
	}
}
