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

// Before a new call waits for a person's yes, its connection is asked whether its app is signed in (contract.MethodReady): a yes on
// one that's signed out comes to nothing. The answer allows nothing. Signed out ends the call, as the connection ends it after a
// yes. Anything else, and no answer in time, leaves the call to KIFF's decision, as if nothing had been asked.
//
// What goes ahead by itself asks nothing, and neither does a call that's held already: its yes, once given, is used as it stands.

// readyWait is how long the connection has to answer.
const readyWait = 2 * time.Second

// maxSignedOutWords bounds the connection's words, which the agent reads.
const maxSignedOutWords = 400

// asksConnectionFirst is whether t's connection is asked before anybody is asked about in: a new call, on a connection whose word on
// a refusal KIFF takes (connectionGrant), whatever its app. A pay isn't: its connection has just read the checkout.
func (a *agent) asksConnectionFirst(t Tool, in invocation.Invocation) bool {
	if in.State != invocation.StateDeciding || a.describesPay(t) || connectionGrant(t, a.g.Relays, a.me.TenantID) == "" {
		return false
	}
	_, ok := a.g.Forward.(RelayCaller)
	return ok
}

// connectionSignedOut asks t's connection, and says whether it said that its app is signed out, with the words a call gets then.
func (a *agent) connectionSignedOut(ctx context.Context, t Tool) (words string, out bool) {
	rc, ok := a.g.Forward.(RelayCaller)
	if !ok {
		return "", false
	}
	credential := ""
	if a.g.Credentials != nil {
		var err error
		if credential, err = a.g.Credentials.Credential(ctx, a.me.TenantID, t.Name); err != nil {
			return "", false
		}
	}
	ctx, cancel := context.WithTimeout(ctx, readyWait)
	defer cancel()
	res, err := rc.CallMethod(forControl(ctx, t), t.UpstreamURL, credential, contract.MethodReady, map[string]any{})
	if err != nil {
		return "", false
	}
	if words, out = contract.ReadySignedOut(res); !out {
		return "", false
	}
	words = strings.TrimSpace(secret.Redact(words, credential, a.g.ControlTransport))
	if words == "" || len([]rune(words)) > maxSignedOutWords {
		words = "Not sent: this connection's app is signed out. Its owner signs in to it again in tafs."
	}
	return words, true
}

// signedOutUnasked ends in as its connection ends a call on an app that's signed out, with nobody asked: the same answer to the
// agent and the same record here. KIFF's own record says that it wasn't sent.
func (a *agent) signedOutUnasked(ctx context.Context, t Tool, in invocation.Invocation, p kiffapi.Proposal, from []invocation.State, words string) (json.RawMessage, error) {
	p.ConnectionFirst, p.ConnectionRefused = false, contract.CodeSignedOut
	if _, err := a.g.API.Decide(ctx, a.key, p); err != nil && a.g.Logger != nil {
		a.g.Logger.WarnContext(ctx, "gateway: a call on an app that's signed out was not recorded by KIFF",
			slog.String("invocation", in.Key), slog.String("err", err.Error()))
	}
	var res map[string]any
	_ = json.Unmarshal(mcp.TextResult(words, true), &res)
	res["structuredContent"] = map[string]any{"refused_by": contract.RefusedByConnection, "sent": false, "code": contract.CodeSignedOut}
	b, _ := json.Marshal(res)
	stored, _ := keptWithoutMedia(b)
	te := toolError(stored)
	return a.finish(ctx, in.Key, from, invocation.StateForwarded,
		invocation.Update{Result: stored, ToolError: te, ToolOutcome: toolOutcome(te), ConnectionRefusal: contract.CodeSignedOut}, nil)
}
