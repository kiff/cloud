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

// withLostBefore is params with the keys of the account's calls like in whose answer was lost, by whichever of its tafs. A
// look is never held by one, and nor is a call KIFF makes no such question of: a trial's, a case's own read, a pay, whose
// purchase has its own record of what became of it.
func (a *agent) withLostBefore(ctx context.Context, t Tool, in invocation.Invocation, params map[string]any) (map[string]any, error) {
	if t.ReadOnly || t.caseRead || a.trial != "" || isPay(t) {
		return params, nil
	}
	lost, err := a.g.Store.Lost(ctx, a.me.TenantID)
	if err != nil || len(lost) == 0 {
		return params, err
	}
	tools, err := a.g.tools(ctx, a.me.TenantID)
	if err != nil {
		return nil, err
	}
	byName := make(map[string]Tool, len(tools))
	for _, x := range tools {
		byName[x.Name] = x
	}
	var keys []string
	for _, l := range lost {
		if l.Key == in.Key {
			continue
		}
		of, connected := byName[l.Tool]
		if l.Tool != t.Name && !(connected && sameOperation(of, t)) {
			continue
		}
		if t.sameChange(l.Arguments, in.Arguments) {
			keys = append(keys, l.Key)
		}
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

// sameOperation says that a and b are one operation of one app, on whichever connection of the account. KIFF isn't told which
// of the person's accounts at the app a connection is of, so two of them count as one: the second change is asked about, and
// never sent on a guess.
func sameOperation(a, b Tool) bool {
	return a.App != "" && strings.EqualFold(a.App, b.App) && strings.EqualFold(a.classedName(), b.classedName())
}

// sameChange says that two calls of t's operation ask for one change: the same arguments, compared as data; and where an
// amount is counted on a record, the same record and amount, whatever else is worded otherwise. A record with an amount that
// one of the two leaves out is taken for the same: what's left out is the app's to fill.
func (t Tool) sameChange(a, b json.RawMessage) bool {
	x, errX := invocation.CanonicalJSON(a)
	y, errY := invocation.CanonicalJSON(b)
	if errX != nil || errY != nil {
		return true // what can't be compared isn't known to be another
	}
	if bytes.Equal(x, y) {
		return true
	}
	if t.AmountArg == "" || t.ResourceArg == "" {
		return false
	}
	at := func(raw []byte, path string) string { return textAt([]any{decoded(raw)}, path) }
	rx, ry := at(x, t.resourcePath()), at(y, t.resourcePath())
	if rx == "" || rx != ry {
		return false
	}
	ax, ay := at(x, t.amountPath()), at(y, t.amountPath())
	return ax == "" || ay == "" || ax == ay
}

// decoded is raw as data, its numbers as written; nil when it can't be read.
func decoded(raw []byte) any {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	_ = dec.Decode(&v)
	return v
}
