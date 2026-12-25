package gateway

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"maps"
	"strings"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/invocation"
)

// A change isn't sent twice because its first answer was lost. One call is one sending: KIFF and the connection both keep it by
// its id. While nobody knows whether it was done, a new call like it waits, unsent, and the person says whether the first went
// through ("Did this happen?"). Once that's known, asking again is a second change, and goes as any.

// LostBeforeParam carries them to KIFF.
const LostBeforeParam = contract.ParamLostBefore

// ReasonLostUnread: KIFF couldn't look whether a call like this one was lost, so it sent nothing.
const ReasonLostUnread = "lost_calls_unread"

// changesNothing says that a call of class, as KIFF gave it when the call came, only looks: whatever became of one, it can be
// asked again. The vendor's mark alone doesn't say so: KIFF doesn't take it for a tool that's also marked destructive or whose
// answer hands over access, and a call kept with no class counts as a change.
func changesNothing(class string) bool { return class == string(ClassRead) }

// withLostBefore is params with the keys of the account's calls like in whose answer was lost, by whichever of its tafs. A
// look is never held by one, and nor is a call KIFF makes no such question of: a trial's, a case's own read, a pay, whose
// purchase has its own record of what became of it.
func (a *agent) withLostBefore(ctx context.Context, t Tool, in invocation.Invocation, params map[string]any) (map[string]any, error) {
	if changesNothing(in.KiffClass) || t.caseRead || a.trial != "" || isPay(t) {
		return params, nil
	}
	tools, err := a.g.tools(ctx, a.me.TenantID)
	if err != nil {
		return nil, err
	}
	// A connection made again has a new name for the tool, and what was lost under the old one is found while it's connected.
	names := []string{t.Name}
	for _, x := range tools {
		if x.Name != t.Name && sameOperation(x, t) {
			names = append(names, x.Name)
		}
	}
	keys, err := a.g.Store.Lost(ctx, in, names, t.alike(in.KiffClass, in.Arguments))
	if err != nil {
		return nil, err
	}
	if len(keys) == 0 {
		return params, nil
	}
	params = maps.Clone(params)
	params[LostBeforeParam] = keys
	return params, nil
}

// lostUnread ends a call KIFF couldn't look for: a held one keeps waiting, and a new one isn't sent.
func (a *agent) lostUnread(ctx context.Context, in invocation.Invocation, from []invocation.State, cause error) (json.RawMessage, error) {
	if in.State == invocation.StateHeld {
		c := callOf(in)
		c.Reasons, c.RetryAfterS = []string{ReasonLostUnread}, retryKIFFDown
		return kiffResult(fmt.Sprintf("KIFF couldn't look just now whether a call like this one was lost. Nothing was sent. "+
			"Retry the same call in about %d seconds.", retryKIFFDown), c), nil
	}
	return a.finish(ctx, in.Key, from, invocation.StateFailed, invocation.Update{
		Message: "KIFF couldn't look whether a call like this one was sent and lost its answer, so it wasn't sent. Retry with a new " + OperationArg + ".",
		Reasons: []string{ReasonLostUnread},
	}, cause)
}

// sameOperation says that a and b are one operation of one app, on whichever connection of the account. A tool connected
// directly names no app: there it's the same tool at the same address. KIFF isn't told which
// of the person's accounts at the app a connection is of, so two of them count as one: the second change is asked about, and
// never sent on a guess.
func sameOperation(a, b Tool) bool {
	if a.App == "" && b.App == "" {
		return a.UpstreamURL != "" && a.UpstreamURL == b.UpstreamURL && a.UpstreamTool != "" && a.UpstreamTool == b.UpstreamTool
	}
	return a.App != "" && strings.EqualFold(a.App, b.App) && strings.EqualFold(a.classedName(), b.classedName())
}

// alike is what tells that another call of t's operation asks for the change args do: the arguments, compared as data; and
// where an amount is counted on a record, the record and amount, whatever else is worded otherwise. What KIFF itself puts in
// a call isn't its sender's, and says nothing of the change. Nothing for a look.
func (t Tool) alike(class string, args json.RawMessage) invocation.Alike {
	var m map[string]any
	dec := json.NewDecoder(bytes.NewReader(args))
	dec.UseNumber()
	if changesNothing(class) || dec.Decode(&m) != nil {
		return invocation.Alike{}
	}
	delete(m, t.IdempotencyArg)
	whole, _ := json.Marshal(m)
	out := invocation.Alike{Change: string(whole)}
	if t.AmountArg != "" && t.ResourceArg != "" {
		if out.Record = textAt([]any{m}, t.resourcePath()); out.Record != "" {
			out.Amount = textAt([]any{m}, t.amountPath())
		}
	}
	return out
}
