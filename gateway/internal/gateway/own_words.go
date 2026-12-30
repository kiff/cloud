package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/kiff/cloud/gateway/internal/invocation"
)

// planque's browser is planque's own: what its tools take, and the words about them, come from the code that runs them, and
// change when that does. KIFF keeps a copy from the day a connection was made, serves it to the agent and holds each call to it
// (schema_check.go), so a connection made before a change was told, and held to, what no longer runs. That copy is brought up to
// what planque lists now by use, one grant at a time: when an agent lists its tools, and once more before a step is refused for
// not fitting. A vendor's tool is another thing, and never comes here: one that changed stops until its person has seen it.

// Definition is what a tool takes, and the words about it.
type Definition struct {
	Description string
	InputSchema json.RawMessage
}

// OwnWords reads what the relay at url lists now of tools, all of them its own and of one grant, keeps what differs, and answers
// it by the tool's name in KIFF. A tool whose words are as KIFF has them isn't in the answer.
type OwnWords func(ctx context.Context, tenantID, url string, tools []Tool) (map[string]Definition, error)

const (
	// ownWordsEvery is how long a grant's words are taken as today's, and ownWordsAgain how long at least between two reads
	// before a refusal, which a taf that goes on sending the same step would ask for at each.
	ownWordsEvery = 10 * time.Minute
	ownWordsAgain = time.Minute
	// ownWordsWait bounds one read, which an agent's list of its tools waits for.
	ownWordsWait = 3 * time.Second
	// ownWordsKept bounds how many grants' times are kept.
	ownWordsKept = 10_000
)

// wordsRead is when each grant's words were last asked for, by the grant's address.
type wordsRead struct {
	mu sync.Mutex
	at map[string]time.Time
}

// due says whether url's words were asked for less recently than every, and takes the turn if so: the next one to ask within it
// goes by the copy there is.
func (w *wordsRead) due(url string, now time.Time, every time.Duration) bool {
	w.mu.Lock()
	defer w.mu.Unlock()
	if at, ok := w.at[url]; ok && now.Sub(at) < every {
		return false
	}
	if w.at == nil {
		w.at = map[string]time.Time{}
	}
	if len(w.at) >= ownWordsKept {
		clear(w.at)
	}
	w.at[url] = now
	return true
}

// ownTool says t may be one of planque's own browser's tools: named as one, on the caller's own grant at one of the planques this
// KIFF runs beside. It says only whom to ask about: a server of anyone's can name its tool so, and what's taken is only what
// planque's own list marks as its own (contract.MetaOwnTool), which it knows from the grant and no vendor can say.
func ownTool(t Tool, relays []string, tenant string) bool {
	return strings.HasPrefix(t.UpstreamTool, "browse_") && connectionGrant(t, relays, tenant) != ""
}

// withOwnWords is tools with planque's own browser's as planque lists them now, where they weren't asked for within every. What
// can't be read stays as KIFF has it.
func (g *Gateway) withOwnWords(ctx context.Context, tenantID string, tools []Tool, every time.Duration) []Tool {
	if g.OwnWords == nil {
		return tools
	}
	byURL := map[string][]Tool{}
	for _, t := range tools {
		if ownTool(t, g.Relays, tenantID) {
			byURL[t.UpstreamURL] = append(byURL[t.UpstreamURL], t)
		}
	}
	now := time.Now()
	fresh := map[string]Definition{}
	var mu sync.Mutex
	var wg sync.WaitGroup
	for url, own := range byURL {
		if !g.wordsRead.due(url, now, every) {
			continue
		}
		wg.Go(func() {
			ctx, cancel := context.WithTimeout(ctx, ownWordsWait)
			defer cancel()
			got, err := g.OwnWords(ctx, tenantID, url, own)
			if err != nil {
				if g.Logger != nil {
					g.Logger.WarnContext(ctx, "gateway: a relay's own tools weren't read again", slog.Int("tools", len(own)), slog.String("err", err.Error()))
				}
				return
			}
			mu.Lock()
			defer mu.Unlock()
			for name, d := range got {
				fresh[url+" "+name] = d
			}
		})
	}
	wg.Wait()
	if len(fresh) == 0 {
		return tools
	}
	out := slices.Clone(tools)
	for i, t := range out {
		if d, ok := fresh[t.UpstreamURL+" "+t.Name]; ok {
			out[i].Description, out[i].InputSchema = d.Description, d.InputSchema
		}
	}
	return out
}

// misfitNow is why args don't fit t's schema, held to what planque lists now where they don't fit KIFF's copy of its own tool.
func (g *Gateway) misfitNow(ctx context.Context, tenantID string, t Tool, args map[string]any) (Tool, misfit) {
	why := toolSchemaRefusal(t, args)
	if why == (misfit{}) || !ownTool(t, g.Relays, tenantID) {
		return t, why
	}
	now := g.withOwnWords(ctx, tenantID, []Tool{t}, ownWordsAgain)[0]
	if string(now.InputSchema) == string(t.InputSchema) {
		return t, why
	}
	return now, toolSchemaRefusal(now, args)
}

// begun says op names a call of this agent's that KIFF took already: it fitted then, its person may have been asked about it as it
// was, and it goes on as it was, whatever its tool takes now. A record that can't be read names none. Not for a call that nobody
// waits for: it gets an id of its own, whatever it names, so nothing would hold it to the call it named.
func (a *agent) begun(ctx context.Context, tool, op string) bool {
	if op == "" {
		return false
	}
	is, err := a.g.Store.Begun(ctx, invocation.Call{TenantID: a.me.TenantID, CredentialID: a.credentialID, AgentID: a.me.AgentID, Tool: tool, OperationID: op})
	return err == nil && is
}
