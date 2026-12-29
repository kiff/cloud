package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
	"github.com/kiff/cloud/gateway/internal/secret"
)

// Before a new call waits for a person's yes, its connection is asked whether it would take it (contract.MethodReady): a yes comes
// to nothing on an app that's signed out, and on a call that the connection can't take as it's written, such as a press that may
// place an order and doesn't say so. The answer allows nothing. Either ends the call, as the connection ends it after a yes, so
// its agent hears why with nobody asked. Anything else, and no answer in time, leaves the call to KIFF's decision, as if nothing
// had been asked.
//
// What goes ahead by itself asks nothing, and neither does a call that's held already: its yes, once given, is used as it stands.

// readyWait is how long the connection has to answer.
const readyWait = 2 * time.Second

// maxReadyWords bounds the connection's words, which the agent reads: each thing that the call lacks is named at once.
const maxReadyWords = 2000

// maxReadyArguments bounds the arguments sent with the question. A call with more is asked about by its tool's name alone.
const maxReadyArguments = 256 << 10

// asksConnectionFirst is whether t's connection is asked before anybody is asked about in: a new call, on a connection whose word on
// a refusal KIFF takes (connectionGrant), whatever its app. A pay isn't: its connection has just read the checkout.
func (a *agent) asksConnectionFirst(t Tool, in invocation.Invocation) bool {
	if in.State != invocation.StateDeciding || a.describesPay(t) || connectionGrant(t, a.g.Relays, a.me.TenantID) == "" {
		return false
	}
	_, ok := a.g.Forward.(RelayCaller)
	return ok
}

// connectionTurnsBack asks t's connection about a call with the arguments body, and says why it wouldn't take it, by its code, with
// the words the call gets then: "" where it would, or doesn't say.
func (a *agent) connectionTurnsBack(ctx context.Context, t Tool, body json.RawMessage) (code, words string) {
	rc, ok := a.g.Forward.(RelayCaller)
	if !ok {
		return "", ""
	}
	credential := ""
	if a.g.Credentials != nil {
		var err error
		if credential, err = a.g.Credentials.Credential(ctx, a.me.TenantID, t.Name); err != nil {
			return "", ""
		}
	}
	ctx, cancel := context.WithTimeout(ctx, readyWait)
	defer cancel()
	call := contract.ReadyCall{Name: t.UpstreamTool}
	if len(body) <= maxReadyArguments {
		call.Arguments = body
	}
	res, err := rc.CallMethod(forControl(ctx, t), t.UpstreamURL, credential, contract.MethodReady, call)
	if err != nil {
		return "", ""
	}
	if code, words = contract.ReadyRefusal(res); code == "" {
		return "", ""
	}
	words = strings.TrimSpace(secret.Redact(words, credential, a.g.ControlTransport))
	if r := []rune(words); len(r) > maxReadyWords {
		words = string(r[:maxReadyWords])
	}
	switch {
	case words != "":
	case code == contract.CodeSignedOut:
		words = "Not sent: this connection's app is signed out. Its owner signs in to it again in tafs."
	default:
		words = "Not sent, and nobody was asked: this connection can't take the call as it's written (" + code + ")."
	}
	return code, words
}

// turnedBackUnasked ends in as its connection ends a call that it refuses, with nobody asked: the same answer to the agent and the
// same record here. KIFF's own record says that it wasn't sent.
func (a *agent) turnedBackUnasked(ctx context.Context, t Tool, in invocation.Invocation, p kiffapi.Proposal, from []invocation.State, code, words string) (json.RawMessage, error) {
	p.ConnectionFirst, p.ConnectionRefused = false, code
	if _, err := a.g.API.Decide(ctx, a.key, p); err != nil && a.g.Logger != nil {
		a.g.Logger.WarnContext(ctx, "gateway: a call its connection turned back was not recorded by KIFF",
			slog.String("invocation", in.Key), slog.String("err", err.Error()))
	}
	var res map[string]any
	_ = json.Unmarshal(mcp.TextResult(words, true), &res)
	res["structuredContent"] = map[string]any{"refused_by": contract.RefusedByConnection, "sent": false, "code": code}
	b, _ := json.Marshal(res)
	stored, _ := keptWithoutMedia(b)
	te := toolError(stored)
	return a.finish(ctx, in.Key, from, invocation.StateForwarded,
		invocation.Update{Result: stored, ToolError: te, ToolOutcome: toolOutcome(te), ConnectionRefusal: code}, nil)
}
