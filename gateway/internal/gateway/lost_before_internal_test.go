package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/invocation"
)

// What's one change, on data and never on wording, for a mail and for a refund.
func TestWhatIsTheSameChange(t *testing.T) {
	// As the database compares them (invocation.Store.Lost).
	one := func(a, b invocation.Alike) bool {
		return a.Change == b.Change || a.Record != "" && a.Record == b.Record && (a.Amount == "" || b.Amount == "" || a.Amount == b.Amount)
	}
	mail := Tool{Name: "send"}
	refund := Tool{Name: "refund", AmountArg: "amount", ResourceArg: "charge"}
	keyed := Tool{Name: "send", IdempotencyArg: "op"}
	nested := Tool{Name: "refund", AmountArg: "amount", AmountPath: "payment.amount", ResourceArg: "charge", ResourcePath: "payment.charge"}
	for _, c := range []struct {
		name string
		tool Tool
		a, b string
		want bool
	}{
		{"the same mail, its fields in another order", mail, `{"to":"a@x.example","text":"Hello"}`, `{"text":"Hello","to":"a@x.example"}`, true},
		{"other words", mail, `{"to":"a@x.example","text":"Hello"}`, `{"to":"a@x.example","text":"Hello again"}`, false},
		{"another recipient", mail, `{"to":"a@x.example","text":"Hello"}`, `{"to":"b@x.example","text":"Hello"}`, false},
		{"the same refund for another reason", refund, `{"charge":"ch_1","amount":500,"reason":"broken"}`, `{"charge":"ch_1","amount":500,"reason":"late"}`, true},
		{"another amount", refund, `{"charge":"ch_1","amount":500}`, `{"charge":"ch_1","amount":600}`, false},
		{"another charge", refund, `{"charge":"ch_1","amount":500}`, `{"charge":"ch_2","amount":500}`, false},
		{"the amount left for the app to fill", refund, `{"charge":"ch_1","amount":500}`, `{"charge":"ch_1"}`, true},
		{"no charge named", refund, `{"amount":500}`, `{"amount":500,"reason":"late"}`, false},
		{"inside another field", nested, `{"payment":{"charge":"ch_1","amount":500},"note":"a"}`, `{"payment":{"charge":"ch_1","amount":500},"note":"b"}`, true},
		{"inside another field, another amount", nested, `{"payment":{"charge":"ch_1","amount":500}}`, `{"payment":{"charge":"ch_1","amount":501}}`, false},
		{"an id that KIFF itself sets", keyed, `{"to":"a@x.example","op":"1"}`, `{"to":"a@x.example","op":"2"}`, true},
	} {
		if got := one(c.tool.alike("", json.RawMessage(c.a)), c.tool.alike("", json.RawMessage(c.b))); got != c.want {
			t.Errorf("%s: %v", c.name, got)
		}
	}
	// What a call is kept as goes by KIFF's class of it, and never by what its connection marks the tool.
	args := json.RawMessage(`{"to":"a@x.example"}`)
	if got := (Tool{Name: "send", ReadOnly: true}).alike(string(ClassIrreversible), args); got.Change == "" {
		t.Error("a send its connection marks as a look isn't kept as a change")
	}
	if got := mail.alike(string(ClassRead), args); got != (invocation.Alike{}) {
		t.Errorf("a look is kept as a change: %+v", got)
	}
	a, b := Tool{Name: "send_1", App: "Gmail", VendorTool: "GMAIL_SEND_EMAIL"}, Tool{Name: "send_2", App: "gmail", VendorTool: "GMAIL_SEND_EMAIL"}
	if !sameOperation(a, b) {
		t.Error("one operation on two connections of an app is two")
	}
	own := Tool{Name: "add_1", UpstreamURL: "https://tools.example/mcp", UpstreamTool: "add_label"}
	for name, x := range map[string]struct {
		tool Tool
		want bool
	}{
		"the same tool at the same address": {Tool{Name: "add_2", UpstreamURL: own.UpstreamURL, UpstreamTool: "add_label"}, true},
		"another tool there":                {Tool{Name: "add_2", UpstreamURL: own.UpstreamURL, UpstreamTool: "remove_label"}, false},
		"that name at another address":      {Tool{Name: "add_2", UpstreamURL: "https://other.example/mcp", UpstreamTool: "add_label"}, false},
		"an app's, at that address":         {Tool{Name: "add_2", App: "acmecrm", UpstreamURL: own.UpstreamURL, UpstreamTool: "add_label"}, false},
	} {
		if sameOperation(own, x.tool) != x.want || sameOperation(x.tool, own) != x.want {
			t.Errorf("a directly connected tool and %s: want %v", name, x.want)
		}
	}
	for name, x := range map[string]Tool{"another app's": {App: "Outlook", VendorTool: "GMAIL_SEND_EMAIL"}, "another operation": {App: "Gmail", VendorTool: "GMAIL_CREATE_DRAFT"}, "of no known app": {VendorTool: "GMAIL_SEND_EMAIL"}} {
		if sameOperation(a, x) || sameOperation(x, x) && x.App == "" {
			t.Errorf("%s is the same operation", name)
		}
	}
}

// Only a planque connection of this account says that an app's answer was lost, and only in its own fields.
func TestOnlyTheConnectionSaysAnAnswerWasLost(t *testing.T) {
	answer := func(isError bool, structured string) json.RawMessage {
		b, _ := json.Marshal(map[string]any{"content": []any{map[string]any{"type": "text", "text": "Sent, but its answer was lost."}}, "isError": isError, "structuredContent": json.RawMessage(structured)})
		return b
	}
	const lost = `{"refused_by":"connection","code":"answer_lost","sent":"unknown"}`
	const waits = `{"refused_by":"connection","code":"waits_at_app","sent":"unknown"}`
	relay := Tool{Mode: ModeRelay, UpstreamURL: "https://planque.example/mcp/t1/grt_1", Audience: "https://planque.example/mcp/t1/grt_1"}
	look := relay
	look.App, look.VendorTool, look.ReadOnly = "acmecrm", "ACMECRM_FIND_LABEL", true
	// Marked a look, and KIFF doesn't take the mark alone.
	destroys, handsOver := look, look
	destroys.DestructiveHint, handsOver.HandOver = true, true
	other := relay
	other.UpstreamURL, other.Audience = "https://vendor.example/mcp/t1/grt_1", "https://vendor.example/mcp/t1/grt_1"
	for _, c := range []struct {
		name   string
		tool   Tool
		tenant string
		res    json.RawMessage
		want   string
	}{
		{"the connection's word", relay, "t1", answer(true, lost), ReasonResponseLost},
		{"the app keeps it for its owner's approval", relay, "t1", answer(true, waits), ReasonWaitsAtApp},
		{"a look, whose taf hears the connection's words", look, "t1", answer(true, lost), ""},
		{"a look by its mark, that its vendor also marks destructive", destroys, "t1", answer(true, lost), ReasonResponseLost},
		{"a look by its mark, whose answer hands over access", handsOver, "t1", answer(true, lost), ReasonResponseLost},
		{"an answer that isn't an error", relay, "t1", answer(false, lost), ""},
		{"another account's", relay, "t2", answer(true, lost), ""},
		{"a vendor's own", other, "t1", answer(true, lost), ""},
		{"a vendor's own word that it waits", other, "t1", answer(true, waits), ""},
		{"refused before it was sent", relay, "t1", answer(true, `{"refused_by":"connection","code":"answer_lost","sent":false}`), ""},
		{"an app's no", relay, "t1", answer(true, `{"refused_by":"app","code":"answer_lost","sent":"unknown"}`), ""},
		{"another code", relay, "t1", answer(true, `{"refused_by":"connection","code":"halted","sent":"unknown"}`), ""},
	} {
		if got := connectionLost(c.tool, string(c.tool.Class()), []string{"https://planque.example"}, c.tenant, c.res); got != c.want {
			t.Errorf("%s: %q", c.name, got)
		}
		// A reader from before it reads no refusal in it: the room it drew stays drawn.
		if c.want != "" && connectionRefusal(c.tool, []string{"https://planque.example"}, c.tenant, c.res) != "" {
			t.Errorf("%s: read as a refusal that sent nothing", c.name)
		}
	}
	if contract.CodeAnswerLost != "answer_lost" || contract.CodeWaitsAtApp != "waits_at_app" {
		t.Error("the codes are on the wire")
	}
}

// lostStore answers Lost alone, and keeps what it was asked.
type lostStore struct {
	Store
	keys  []string
	err   error
	tools []string
	asked int
}

func (s *lostStore) Lost(_ context.Context, _ invocation.Invocation, tools []string, _ invocation.Alike) ([]string, error) {
	s.asked++
	s.tools = tools
	return s.keys, s.err
}

type toolsOf []Tool

func (c toolsOf) Tools(context.Context, string) ([]Tool, error) { return c, nil }

// Invariant: KIFF is told of every call like this one whose answer was lost, before it decides it
// Category: money, sends
// Attack: a refund whose answer was lost is asked for again, by another taf or on a connection made again
// Refused: it reaches KIFF naming the lost one, which holds it; where nobody can look, it isn't sent on a guess
func TestAChangeReachesKIFFWithTheLostOnesLikeIt(t *testing.T) {
	refund := Tool{Name: "refund_1", App: "stripe", VendorTool: "create_refund"}
	again := Tool{Name: "refund_2", App: "stripe", VendorTool: "create_refund"}
	catalog := toolsOf{refund, again, {Name: "list_1", App: "stripe", VendorTool: "list_charges"}}
	for name, c := range map[string]struct {
		tool  Tool
		trial string
		named bool
	}{
		"a change": {tool: refund, named: true},
		"a look":   {tool: Tool{Name: "list_1", App: "stripe", VendorTool: "list_charges", ReadOnly: true}},
		"a look by its mark, that its vendor also marks destructive": {tool: Tool{Name: "refund_1", App: "stripe", VendorTool: "create_refund", ReadOnly: true, DestructiveHint: true}, named: true},
		"a look by its mark, whose answer hands over access":         {tool: Tool{Name: "refund_1", App: "stripe", VendorTool: "create_refund", ReadOnly: true, HandOver: true}, named: true},
		"a case's own read":       {tool: Tool{Name: "read_1", App: "stripe", VendorTool: "read_charge", caseRead: true}},
		"a pay, which has a case": {tool: Tool{Name: "browse_pay_1", UpstreamTool: "browse_pay"}},
		"a practice run":          {tool: refund, trial: "trial-1"},
	} {
		store := &lostStore{keys: []string{"tc-lost"}}
		a := &agent{g: &Gateway{Store: store, Catalog: catalog}, trial: c.trial}
		sent := map[string]any{"amount": 500}
		got, err := a.withLostBefore(context.Background(), c.tool, invocation.Invocation{KiffClass: string(c.tool.Class()), Arguments: json.RawMessage(`{"amount":500}`)}, sent)
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if keys, _ := got[contract.ParamLostBefore].([]string); (len(keys) == 1 && keys[0] == "tc-lost") != c.named || (store.asked == 1) != c.named {
			t.Errorf("%s: KIFF is sent %v, looked %d times", name, got, store.asked)
		}
		if c.named && (len(store.tools) != 2 || store.tools[0] != "refund_1" || store.tools[1] != "refund_2") {
			t.Errorf("%s: looked among %v, want its operation on both connections", name, store.tools)
		}
		if len(sent) != 1 {
			t.Errorf("%s: the caller's own parameters were changed: %v", name, sent)
		}
	}
	a := &agent{g: &Gateway{Store: &lostStore{err: errors.New("no database")}, Catalog: catalog}}
	if _, err := a.withLostBefore(context.Background(), refund, invocation.Invocation{Arguments: json.RawMessage(`{}`)}, nil); err == nil {
		t.Error("a change went on where nobody could look for a lost one")
	}
}
