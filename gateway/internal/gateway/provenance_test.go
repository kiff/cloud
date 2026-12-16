package gateway_test

import (
	"fmt"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// markedRigCall sends one browser call with the given marks in its _meta
// and the given grant, and gives the class KIFF was asked to decide it on.
func markedRigCall(t *testing.T, i int, tool gateway.Tool, args map[string]any, marks any, grant string) (string, bool) {
	t.Helper()
	r := newRig(t)
	r.gw.Catalog = catalog{tool}
	r.runGrant = grant
	args[gateway.OperationArg] = fmt.Sprintf("op-marked-%d", i)
	params := map[string]any{"name": tool.Name, "arguments": args}
	if marks != nil {
		params["_meta"] = map[string]any{gateway.MetaProvenance: marks}
	}
	r.rpc(t, "agent-key", "tools/call", params)
	r.api.mu.Lock()
	defer r.api.mu.Unlock()
	if len(r.api.params) != 1 {
		t.Fatalf("case %d: decided %d calls, want 1", i, len(r.api.params))
	}
	for _, p := range r.api.params {
		c, _ := p[gateway.ClassParam].(string)
		words, _ := p[gateway.ClassWordsParam].(bool)
		return c, words
	}
	return "", false
}

func markedBoxSearch() map[string]any {
	return map[string]any{"url": "https://shop.example/", "steps": []any{
		map[string]any{"fill": "f1", "value": "hp 305xl", "label": "Search", "submits": false},
		map[string]any{"press": "f1", "key": "Enter", "label": "Search", "submits": true,
			"form": map[string]any{"method": "get", "action": "https://shop.example/recherche"}},
	}}
}

// Invariant: KIFF reads the runtime's marks from the call's _meta (dev.kiff/provenance), never from its arguments; a fill whose ref is marked request lowers a box search to a write only on a person's run (its call carries the grant KIFF checks), and a value marked records makes a browse_open ask on any call
// Category: authority
// Attack: a caller with no run grant marks its fill request to send a value through a site's box with no ask, or puts the mark in the arguments; or a taf opens an address that carries a record's value as a silent write
// Refused: without the grant, with the mark on another ref, not a string, or only in the arguments, the box search is irreversible; a browse_open with a value marked records is irreversible, so the Card asks
func TestTheRuntimesMarksAreReadFromTheCallsMetaOnAPersonsRun(t *testing.T) {
	act := gateway.Tool{Name: "browse_act", UpstreamTool: "browse_act", VendorTool: "browse_act", App: "browser", Universal: true, ReviewedEffect: true}
	open := gateway.Tool{Name: "browse_open", UpstreamTool: "browse_open", VendorTool: "browse_open", App: "browser", Universal: true, ReviewedEffect: true}
	inArgs := markedBoxSearch()
	inArgs["provenance"], inArgs["_meta"] = map[string]any{"f1": "request"}, map[string]any{gateway.MetaProvenance: map[string]any{"f1": "request"}}
	req, rec := map[string]any{"f1": "request"}, map[string]any{"q": "records"}
	iban := map[string]any{"url": "https://shop.example/recherche?q=FR7630006000011234567890189"}
	for i, c := range []struct {
		name  string
		tool  gateway.Tool
		args  map[string]any
		marks any
		grant string
		want  gateway.Class
	}{
		{"request on a person's run", act, markedBoxSearch(), req, "krg_ana", gateway.ClassWrite},
		{"request with no grant", act, markedBoxSearch(), req, "", gateway.ClassIrreversible},
		{"no mark on a person's run", act, markedBoxSearch(), nil, "krg_ana", gateway.ClassIrreversible},
		{"records on a person's run", act, markedBoxSearch(), map[string]any{"f1": "records"}, "krg_ana", gateway.ClassIrreversible},
		{"request on another field", act, markedBoxSearch(), map[string]any{"f2": "request"}, "krg_ana", gateway.ClassIrreversible},
		{"a mark that isn't a string", act, markedBoxSearch(), map[string]any{"f1": true}, "krg_ana", gateway.ClassIrreversible},
		{"the mark only in the arguments", act, inArgs, nil, "krg_ana", gateway.ClassIrreversible},
		{"an open with no mark", open, map[string]any{"url": "https://shop.example/recherche?q=hp"}, nil, "krg_ana", gateway.ClassWrite},
		{"an open of the person's words", open, map[string]any{"url": "https://shop.example/recherche?q=hp"}, map[string]any{"q": "request"}, "krg_ana", gateway.ClassWrite},
		{"an open carrying a record", open, iban, rec, "krg_ana", gateway.ClassIrreversible},
		{"an open carrying a record, no grant", open, map[string]any{"url": iban["url"]}, rec, "", gateway.ClassIrreversible},
	} {
		got, words := markedRigCall(t, i, c.tool, c.args, c.marks, c.grant)
		if got != string(c.want) {
			t.Fatalf("%s: decided as %q, want %q", c.name, got, c.want)
		}
		// KIFF is told when the marks alone lowered the class, so it
		// decides that call only on a grant it checked: the box search a
		// request mark made a write, and nothing else (an open is a write
		// with no mark at all).
		if lowered := c.tool.Name == "browse_act" && got == string(gateway.ClassWrite); words != lowered {
			t.Fatalf("%s: told the words lowered it %v, want %v", c.name, words, lowered)
		}
	}
}
