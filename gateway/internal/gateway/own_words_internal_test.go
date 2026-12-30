package gateway

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"strings"
	"testing"
)

const oldStep = `{"type":"object","required":["steps"],"properties":{"steps":{"type":"array","items":{"type":"object","additionalProperties":false,"properties":{"click":{"type":"string"}}}}}}`
const newStep = `{"type":"object","required":["steps"],"properties":{"steps":{"type":"array","items":{"type":"object","additionalProperties":false,"properties":{"click":{"type":"string"},"form":{"type":"object"}}}}}}`

func ownTools() (own, vendors, theirs, elsewhere Tool) {
	at := func(url, name string) Tool {
		return Tool{Name: name + "_x1y2", UpstreamTool: name + "_x1y2", VendorTool: name, Mode: ModeRelay, UpstreamURL: url, Audience: url, Description: "as it was", InputSchema: json.RawMessage(oldStep)}
	}
	return at("https://planque.example/mcp/t1/grt_1", "browse_act"), at("https://planque.example/mcp/t1/grt_1", "GMAIL_SEND_EMAIL"),
		at("https://planque.example/mcp/t2/grt_9", "browse_act"), at("https://relay.customer.example/mcp/t1/grt_1", "browse_act")
}

// Invariant: an agent reads planque's own browser's tools as planque lists them now, and nobody else's are asked about
// Category: authority
// Attack: a vendor changes its tool under a signed connection, or names it as the browser's; an account reads another's grant; an agent that lists its tools at
// each turn makes KIFF ask planque each time; planque is slow or down and an agent is left with no tools
// Refused: only the browser's, on the caller's own grant at our planque, once in ten minutes; and what can't be read stays as it was
func TestTheBrowsersToolsAreAsTheirRelayListsThemNow(t *testing.T) {
	own, vendors, theirs, elsewhere := ownTools()
	var asked []string
	var fails error
	g := &Gateway{Relays: []string{"https://planque.example/"}, OwnWords: func(ctx context.Context, tenant, url string, tools []Tool) (map[string]Definition, error) {
		if _, bounded := ctx.Deadline(); !bounded || tenant != "t1" {
			t.Errorf("asked for %s with no bound, or another account", tenant)
		}
		for _, x := range tools {
			asked = append(asked, url+" "+x.Name)
		}
		return map[string]Definition{own.Name: {Description: "as it is", InputSchema: json.RawMessage(newStep)}}, fails
	}}
	all := []Tool{vendors, own, theirs, elsewhere}
	got := g.withOwnWords(t.Context(), "t1", all, ownWordsEvery)
	if !slices.Equal(asked, []string{own.UpstreamURL + " " + own.Name}) {
		t.Fatalf("asked about %v", asked)
	}
	if got[1].Description != "as it is" || string(got[1].InputSchema) != newStep || got[1].UpstreamURL != own.UpstreamURL {
		t.Fatalf("the browser's: %+v", got[1])
	}
	for _, i := range []int{0, 2, 3} {
		if got[i].Description != "as it was" {
			t.Errorf("%s at %s moved", got[i].Name, got[i].UpstreamURL)
		}
	}
	if all[1].Description != "as it was" {
		t.Error("the caller's own list was written into")
	}
	g.withOwnWords(t.Context(), "t1", all, ownWordsEvery)
	if len(asked) != 1 {
		t.Errorf("asked again within ten minutes: %v", asked)
	}
	fails = errors.New("planque is down")
	g.wordsRead = wordsRead{}
	if got := g.withOwnWords(t.Context(), "t1", all, ownWordsEvery); len(got) != 4 || got[1].Description != "as it was" {
		t.Errorf("planque down: %+v", got)
	}
}

// A step that doesn't fit KIFF's copy is held to what planque lists now before it's refused, once a minute at most; one that fits
// neither is refused by today's words; and a vendor's tool is refused by its own copy, with nobody asked.
func TestAStepIsRefusedByTodaysWordsAlone(t *testing.T) {
	own, vendors, _, _ := ownTools()
	asks := 0
	g := &Gateway{Relays: []string{"https://planque.example/"}, OwnWords: func(context.Context, string, string, []Tool) (map[string]Definition, error) {
		asks++
		return map[string]Definition{own.Name: {Description: "as it is", InputSchema: json.RawMessage(newStep)}}, nil
	}}
	withForm := argsOf(t, `{"steps":[{"click":"c1","form":{"method":"post"}}]}`)
	if now, why := g.misfitNow(t.Context(), "t1", own, withForm); why != (misfit{}) || string(now.InputSchema) != newStep || asks != 1 {
		t.Fatalf("%+v, asked %d", why, asks)
	}
	if _, why := g.misfitNow(t.Context(), "t1", own, withForm); why == (misfit{}) || asks != 1 {
		t.Errorf("a second one at once: %+v, asked %d", why, asks)
	}
	g.wordsRead = wordsRead{}
	if _, why := g.misfitNow(t.Context(), "t1", own, argsOf(t, `{"steps":[{"wipe":"c1"}]}`)); !strings.Contains(why.says, "has wipe") || asks != 2 {
		t.Errorf("fits neither: %+v, asked %d", why, asks)
	}
	if _, why := g.misfitNow(t.Context(), "t1", own, argsOf(t, `{"steps":[{"click":"c1"}]}`)); why != (misfit{}) || asks != 2 {
		t.Errorf("one that fits asks nobody: %+v, asked %d", why, asks)
	}
	g.wordsRead = wordsRead{}
	if _, why := g.misfitNow(t.Context(), "t1", vendors, withForm); why == (misfit{}) || asks != 2 {
		t.Errorf("a vendor's: %+v, asked %d", why, asks)
	}
}
