package gateway

import (
	"cmp"
	"context"
	"encoding/json"
	"log/slog"
	"slices"
	"sync"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/invocation"
)

// A send that its connection handed to a person ends where they leave it: sent, declined, or run out. The agent's own read of the
// hand tells KIFF (endHeld), and an agent that never reads it left the call saying that it waits for them. So KIFF asks the
// connection itself (contract.MethodHands), with no permit and no agent: the answer is written once, as the agent's read is, and
// allows nothing. What the Card gets back of one that wasn't sent, apps/api gives from this same record (tooloutcome.HandWatch).

// openHands is where handed sends with no end yet are found and ended (invocation.Store).
type openHands interface {
	// OpenHands are at most limit of them that are due to be asked about, and marks each as asked now.
	OpenHands(ctx context.Context, limit int) ([]invocation.Invocation, error)
	EndHeld(ctx context.Context, key, end string) (bool, error)
}

const (
	// handsAtOnce is how many are asked about in one pass, over all accounts.
	handsAtOnce = 100
	// handsConnections is how many connections are asked side by side.
	handsConnections = 2
	// handsWait is how long one connection has to answer.
	handsWait = 5 * time.Second
)

// SweepHands asks each connection how the sends it handed to a person ended, and records those that did. It returns how many.
// One it can't ask about, or that says no end, stays as it is, and is asked about again later (OpenHands).
func (g *Gateway) SweepHands(ctx context.Context) (int, error) {
	hs, ok := g.Store.(openHands)
	rc, relays := g.Forward.(RelayCaller)
	if !ok || !relays || len(g.Relays) == 0 {
		return 0, nil
	}
	due, err := hs.OpenHands(ctx, handsAtOnce)
	if err != nil {
		return 0, err
	}
	type question struct {
		tenant string
		tool   Tool
		hands  []contract.HandAsked
	}
	var asks []*question
	open := map[[2]string]*question{} // the one being filled, by account and address
	catalogs := map[string][]Tool{}
	for _, in := range due {
		tools, read := catalogs[in.TenantID]
		if !read {
			if tools, err = g.tools(ctx, in.TenantID); err != nil {
				g.handsLog(ctx, "gateway: an account's tools can't be read to ask how its handed sends ended", in.Key, err)
			}
			catalogs[in.TenantID] = tools
		}
		i := slices.IndexFunc(tools, func(t Tool) bool { return t.Name == in.Tool })
		if i < 0 || connectionGrant(tools[i], g.Relays, in.TenantID) == "" {
			continue
		}
		at := [2]string{in.TenantID, tools[i].UpstreamURL}
		q := open[at]
		if q == nil || len(q.hands) == contract.MaxHandsAsked {
			q = &question{tenant: in.TenantID, tool: tools[i]}
			open[at], asks = q, append(asks, q)
		}
		q.hands = append(q.hands, contract.HandAsked{Op: in.Key, Hand: in.HeldHand})
	}
	var (
		mu    sync.Mutex
		ended int
		wg    sync.WaitGroup
		slots = make(chan struct{}, handsConnections)
	)
	for _, q := range asks {
		slots <- struct{}{}
		wg.Go(func() {
			defer func() { <-slots }()
			answer, err := g.askHands(ctx, rc, q.tenant, q.tool, q.hands)
			if err != nil {
				return // a connection that doesn't know the question, or gives no answer: asked again later
			}
			for op, end := range contract.HandsEnds(q.hands, answer) {
				won, err := hs.EndHeld(ctx, op, end)
				if err != nil {
					g.handsLog(ctx, "gateway: a handed send's end was not recorded", op, err)
				}
				if !won {
					continue
				}
				if g.Logger != nil {
					g.Logger.InfoContext(ctx, "gateway: a handed send ended", slog.String("event", "gateway_held_end"),
						slog.String("invocation", op), slog.String("held_end", end), slog.String("told_by", "connection"))
				}
				mu.Lock()
				ended++
				mu.Unlock()
			}
		})
	}
	wg.Wait()
	return ended, nil
}

func (g *Gateway) askHands(ctx context.Context, rc RelayCaller, tenant string, t Tool, hands []contract.HandAsked) (json.RawMessage, error) {
	credential := ""
	if g.Credentials != nil {
		var err error
		if credential, err = g.Credentials.Credential(ctx, tenant, t.Name); err != nil {
			return nil, err
		}
	}
	ctx, cancel := context.WithTimeout(ctx, handsWait)
	defer cancel()
	return rc.CallMethod(forControl(ctx, t), t.UpstreamURL, credential, contract.MethodHands, contract.HandsAsked{Hands: hands})
}

func (g *Gateway) handsLog(ctx context.Context, msg, key string, err error) {
	if g.Logger != nil {
		g.Logger.WarnContext(ctx, msg, slog.String("invocation", key), slog.String("err", err.Error()))
	}
}

// RunHands sweeps every interval until ctx ends, apart from the gateway's other sweeps: a connection that's slow to answer holds
// none of them.
func (g *Gateway) RunHands(ctx context.Context, every time.Duration) {
	t := time.NewTicker(cmp.Or(every, time.Minute))
	defer t.Stop()
	for {
		if _, err := g.SweepHands(ctx); err != nil {
			g.handsLog(ctx, "gateway: how handed sends ended couldn't be asked", "", err)
		}
		select {
		case <-ctx.Done():
			return
		case <-t.C:
		}
	}
}
