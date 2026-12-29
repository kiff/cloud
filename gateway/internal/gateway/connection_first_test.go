package gateway_test

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// askedConnection is a connection that KIFF can ask whether it's ready, and that answers as say does.
type askedConnection struct {
	*fakeTool
	say    func(context.Context) (json.RawMessage, error)
	asked  int
	bearer string
	params any
}

func (c *askedConnection) CallMethod(ctx context.Context, _, bearer, method string, params any) (json.RawMessage, error) {
	if method != contract.MethodReady {
		return nil, &mcp.RPCError{Code: -32601, Message: "method not found"}
	}
	c.asked++
	c.bearer, c.params = bearer, params
	return c.say(ctx)
}

func connectionRig(t *testing.T, say string) (*rig, *askedConnection) {
	t.Helper()
	r := newRig(t)
	relay := refundTool
	relay.Mode, relay.UpstreamURL = gateway.ModeRelay, "https://planque.example/mcp/t1/grt_1"
	relay.Audience = relay.UpstreamURL
	c := &askedConnection{fakeTool: r.tool, say: func(context.Context) (json.RawMessage, error) { return json.RawMessage(say), nil }}
	r.gw.Catalog, r.gw.Relays, r.gw.Forward = catalog{relay}, []string{"https://planque.example"}, c
	r.gw.Credentials = creds{"t1/issue_refund": "relay-transport"}
	return r, c
}

const signedOut = `{"ready":false,"code":"signed_out","words":"Shop ended the sign-in; its owner signs in again (relay-transport)"}`

// Invariant: where a call's app is signed out, nobody is asked for a yes on it, and its agent hears what it hears after a yes
// Category: truth
// Attack: a refund that its Card holds, on an app that ended its sign-in; its agent asks for it again under the same id
// Refused: no question, no call to the app; the connection's own code and words, with no credential in them; the second time the same
func TestNobodyIsAskedAboutACallOnASignedOutApp(t *testing.T) {
	r, c := connectionRig(t, signedOut)
	for range 2 {
		got := r.call(t, "agent-key", amount(5000, "op-out"))
		if !got.isError || !strings.Contains(got.text, "Shop ended the sign-in") || strings.Contains(got.text, "relay-transport") {
			t.Fatalf("its agent reads %+v", got)
		}
		if got.call["exception_id"] != nil || got.call["review_url"] != nil || r.tool.count() != 0 || c.asked != 1 {
			t.Fatalf("%v: %d calls, asked %d times", got.call, r.tool.count(), c.asked)
		}
	}
	in := recorded(t, r.store, "op-out")
	if in.State != invocation.StateForwarded || in.ConnectionRefusal != contract.CodeSignedOut || in.ExceptionID != "" {
		t.Errorf("recorded %s, refusal %q, hold %q", in.State, in.ConnectionRefusal, in.ExceptionID)
	}
	if n := len(r.api.proposed); n != 2 || !r.api.proposed[0].ConnectionFirst || r.api.proposed[1].ConnectionFirst || r.api.proposed[1].ConnectionRefused != contract.CodeSignedOut {
		t.Errorf("KIFF was asked %+v", r.api.proposed)
	}
}

// Invariant: a call that its connection can't take as it's written is turned back before anybody is asked, and its agent hears all of why
// Category: truth
// Attack: a press that may place an order and doesn't say so waits for its person, and only their yes brings the refusal; or the words
// come cut, empty, or with the credential in them
// Refused: no question and nothing sent; the connection's own code and words; the call written anew is asked about as any other
func TestACallTheConnectionCantTakeIsTurnedBackUnasked(t *testing.T) {
	const lacking = `{"ready":false,"call":true,"code":"may_place_an_order","words":"step 6: say may_place_an_order (relay-transport)"}`
	r, c := connectionRig(t, lacking)
	got := r.call(t, "agent-key", amount(5000, "op-press"))
	if !got.isError || !strings.Contains(got.text, "step 6: say may_place_an_order") || strings.Contains(got.text, "relay-transport") || got.call["exception_id"] != nil || r.tool.count() != 0 {
		t.Fatalf("its agent reads %+v, %d calls", got, r.tool.count())
	}
	// The connection is asked about this call, as it would be sent.
	call, _ := c.params.(contract.ReadyCall)
	if call.Name != refundTool.UpstreamTool || !strings.Contains(string(call.Arguments), "5000") || !strings.Contains(string(call.Arguments), `"idempotency_key":"tc-`) {
		t.Errorf("asked about %q with %s", call.Name, call.Arguments)
	}
	in := recorded(t, r.store, "op-press")
	if in.State != invocation.StateForwarded || in.ConnectionRefusal != "may_place_an_order" || in.ExceptionID != "" {
		t.Errorf("recorded %s, refusal %q, hold %q", in.State, in.ConnectionRefusal, in.ExceptionID)
	}
	if n := len(r.api.proposed); n != 2 || r.api.proposed[1].ConnectionRefused != "may_place_an_order" {
		t.Errorf("KIFF was asked %+v", r.api.proposed)
	}
	c.say = func(context.Context) (json.RawMessage, error) {
		return json.RawMessage(`{"ready":false,"call":true,"code":"may_place_an_order"}`), nil
	}
	if got := r.call(t, "agent-key", amount(5000, "op-mute")); !strings.Contains(got.text, "may_place_an_order") || strings.Contains(got.text, "signed out") {
		t.Errorf("with no words: %q", got.text)
	}
	c.say = func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"ready":true}`), nil }
	if got := r.call(t, "agent-key", amount(5000, "op-said")); got.call["state"] != "held" || got.call["exception_id"] == nil {
		t.Errorf("written anew: %+v", got)
	}
}

// Invariant: a connection's answer allows nothing: with any but one of the two it can turn a call back with, the call waits for its person as ever
// Category: authority
// Attack: the connection says that it's ready, says something KIFF doesn't know, knows no such question, fails, or never answers
// Refused: each: the call is held, and nothing is sent
func TestAnyOtherAnswerLeavesTheCallToItsPerson(t *testing.T) {
	for name, say := range map[string]func(context.Context) (json.RawMessage, error){
		"ready": func(context.Context) (json.RawMessage, error) { return json.RawMessage(`{"ready":true}`), nil },
		"a code not known": func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(`{"ready":false,"code":"paused"}`), nil
		},
		"this call, and a code that isn't one": func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(`{"ready":false,"call":true,"code":"Not Whole!"}`), nil
		},
		"this call, said oddly": func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(`{"ready":false,"call":"true","code":"may_place_an_order"}`), nil
		},
		"ready, and a code beside it": func(context.Context) (json.RawMessage, error) {
			return json.RawMessage(`{"ready":true,"call":true,"code":"may_place_an_order"}`), nil
		},
		"no such question": func(context.Context) (json.RawMessage, error) {
			return nil, &mcp.RPCError{Code: -32601, Message: "method not found"}
		},
		"it fails":             func(context.Context) (json.RawMessage, error) { return nil, errors.New("connection reset") },
		"it never answers":     func(ctx context.Context) (json.RawMessage, error) { <-ctx.Done(); return nil, ctx.Err() },
		"an answer unreadable": func(context.Context) (json.RawMessage, error) { return json.RawMessage(`"signed_out"`), nil },
	} {
		t.Run(name, func(t *testing.T) {
			r, c := connectionRig(t, "")
			c.say = say
			began := time.Now()
			got := r.call(t, "agent-key", amount(5000, "op-wait"))
			if got.call["state"] != "held" || got.call["exception_id"] == nil || r.tool.count() != 0 || c.asked != 1 {
				t.Fatalf("%+v: %d calls, asked %d times", got, r.tool.count(), c.asked)
			}
			if took := time.Since(began); took > 10*time.Second {
				t.Errorf("it waited %s for the connection", took)
			}
			if c.bearer != "relay-transport" {
				t.Errorf("asked with %q", c.bearer)
			}
		})
	}
}

// Invariant: a connection is asked only before its person would be: never for a call that goes ahead, is refused, waits already or
// has its yes, and never where it's no connection of ours
// Category: privacy
// Attack: a small refund; one the Card refuses; a retry of a held one; one that's approved, on an app since signed out; a business's own server
// Refused: none of them asks it
func TestAConnectionIsAskedOnlyBeforeItsPersonIs(t *testing.T) {
	r, c := connectionRig(t, `{"ready":true}`)
	if got := r.call(t, "agent-key", amount(500, "op-small")); got.isError || c.asked != 0 {
		t.Fatalf("one that goes ahead: %+v, asked %d times", got, c.asked)
	}
	held := r.call(t, "agent-key", amount(5000, "op-big"))
	key, _ := held.call["invocation"].(string)
	if held.call["state"] != "held" || c.asked != 1 {
		t.Fatalf("one that waits: %+v, asked %d times", held, c.asked)
	}
	c.say = func(context.Context) (json.RawMessage, error) { return json.RawMessage(signedOut), nil }
	if got := r.call(t, "agent-key", amount(5000, "op-big")); got.call["state"] != "held" || c.asked != 1 {
		t.Errorf("its retry: %+v, asked %d times", got, c.asked)
	}
	r.api.mu.Lock()
	r.api.approved[key] = true
	r.api.mu.Unlock()
	if got := r.call(t, "agent-key", amount(5000, "op-big")); got.isError || c.asked != 1 || r.tool.count() != 2 {
		t.Errorf("with its yes: %+v, asked %d times, %d calls", got, c.asked, r.tool.count())
	}
	r.gw.Relays = []string{"https://another.example"}
	if got := r.call(t, "agent-key", apart(5000, "op-own")); got.call["state"] != "held" || c.asked != 1 {
		t.Errorf("a server of a business's own: %+v, asked %d times", got, c.asked)
	}
}

// Invariant: the question is KIFF's alone: an agent can't put it through the gateway, and finds it in no list
// Category: privacy
// Attack: an agent sends kiff/ready itself, or calls it as a tool
// Refused: both, and the connection hears nothing
func TestAnAgentCantAskAConnectionWhetherItsReady(t *testing.T) {
	r, c := connectionRig(t, signedOut)
	if _, out := r.rpc(t, "agent-key", contract.MethodReady, map[string]any{}); out["error"] == nil || out["result"] != nil {
		t.Errorf("asked as a method: %v", out)
	}
	if _, out := r.rpc(t, "agent-key", "tools/call", map[string]any{"name": contract.MethodReady, "arguments": map[string]any{}}); out["error"] == nil {
		t.Errorf("called as a tool: %v", out)
	}
	if _, out := r.rpc(t, "agent-key", "tools/list", map[string]any{}); strings.Contains(mustText(t, out), contract.MethodReady) {
		t.Errorf("listed: %v", out)
	}
	if c.asked != 0 || r.tool.count() != 0 {
		t.Errorf("the connection was asked %d times, and called %d", c.asked, r.tool.count())
	}
}

func mustText(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}
