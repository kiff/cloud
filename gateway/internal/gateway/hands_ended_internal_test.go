package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"sync"
	"testing"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/invocation"
)

// handsStore is the store of handed sends alone.
type handsStore struct {
	Store
	mu    sync.Mutex
	open  []invocation.Invocation
	ended map[string]string
}

func (s *handsStore) OpenHands(context.Context, int) ([]invocation.Invocation, error) {
	return s.open, nil
}

func (s *handsStore) EndHeld(_ context.Context, key, end string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.ended[key] != "" {
		return false, nil
	}
	s.ended[key] = end
	return true, nil
}

type handsCatalog map[string][]Tool

func (c handsCatalog) Tools(_ context.Context, tenant string) ([]Tool, error) { return c[tenant], nil }

type handsCreds struct{}

func (handsCreds) Credential(_ context.Context, tenant, tool string) (string, error) {
	return "for " + tenant + "/" + tool, nil
}

// handsConnection answers for each address, and keeps what it was asked.
type handsConnection struct {
	Forwarder
	mu     sync.Mutex
	say    func(url string, asked []contract.HandAsked) (string, error)
	asked  []string
	most   int
	bearer map[string]string
}

func (c *handsConnection) CallMethod(_ context.Context, url, bearer, method string, params any) (json.RawMessage, error) {
	asked := params.(contract.HandsAsked).Hands
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, h := range asked {
		c.asked = append(c.asked, method+" "+url+" "+h.Op+" "+h.Hand)
	}
	c.most, c.bearer[url] = max(c.most, len(asked)), bearer
	a, err := c.say(url, asked)
	return json.RawMessage(a), err
}

// Invariant: a send handed to a person says that it's over once its own connection says so, whether or not its agent ever looks; and only then
// Category: truth
// Attack: a person declines a send, its agent never reads that, and Activity says for days that it waits for them; or another account's
// connection, one that's no connection of ours, or an answer that fails or names another send, ends it
// Refused: the connection is asked, by the call's own id and with that tool's own credential; what it doesn't say of this send leaves it as it was
func TestAHandedSendsEndIsAskedOfItsOwnConnection(t *testing.T) {
	const base = "https://planque.example/mcp/"
	on := func(name, url string) Tool { return Tool{Name: name, Mode: ModeRelay, UpstreamURL: url, Audience: url} }
	held := func(tenant, key, tool string) invocation.Invocation {
		return invocation.Invocation{Key: key, TenantID: tenant, Tool: tool, HeldHand: "hh_" + key}
	}
	s := &handsStore{ended: map[string]string{}, open: []invocation.Invocation{
		held("t1", "declined", "act"), held("t1", "waiting", "act"), held("t2", "sent", "act"), held("t1", "fails", "down"),
		held("t1", "gone", "removed"), held("t1", "foreign", "theirs"), held("t1", "elsewhere", "own_server")}}
	c := &handsConnection{bearer: map[string]string{}, say: func(url string, asked []contract.HandAsked) (string, error) {
		switch url {
		case base + "t1/grt_1": // and says something of a send that's another account's
			return `{"hands":[{"op":"declined","state":"declined"},{"op":"waiting","state":"waiting"},{"op":"sent","state":"expired"}]}`, nil
		case base + "t2/grt_2":
			return `{"hands":[{"op":"sent","state":"sent"}]}`, nil
		}
		return "", errors.New("method not found")
	}}
	g := &Gateway{Store: s, Forward: c, Relays: []string{"https://planque.example"}, Credentials: handsCreds{}, Catalog: handsCatalog{
		"t1": {on("act", base+"t1/grt_1"), on("down", base+"t1/grt_3"), on("theirs", base+"t2/grt_2"), on("own_server", "https://shop.example/mcp")},
		"t2": {on("act", base+"t2/grt_2")}}}
	n, err := g.SweepHands(t.Context())
	if want := map[string]string{"declined": "declined", "sent": "sent"}; err != nil || n != 2 || !maps.Equal(s.ended, want) {
		t.Fatalf("%d ended, %v: %v, want %v", n, err, s.ended, want)
	}
	if len(c.asked) != 4 || !strings.HasPrefix(c.asked[0], contract.MethodHands+" ") || c.bearer[base+"t1/grt_1"] != "for t1/act" || c.bearer[base+"t2/grt_2"] != "for t2/act" {
		t.Errorf("asked %q with %v", c.asked, c.bearer)
	}
	// Asked again after its agent's own read ended it: the first end stands.
	if n, err := g.SweepHands(t.Context()); err != nil || n != 0 {
		t.Errorf("a second time: %d ended, %v", n, err)
	}

	// Many on one connection: each asked about, no question over its size.
	s.open, c.asked, c.most = nil, nil, 0
	for i := range 45 {
		s.open = append(s.open, held("t2", fmt.Sprint("n", i), "act"))
	}
	if _, err := g.SweepHands(t.Context()); err != nil || len(c.asked) != 45 || c.most != contract.MaxHandsAsked {
		t.Errorf("asked about %d, %d at most at once, %v", len(c.asked), c.most, err)
	}
}
