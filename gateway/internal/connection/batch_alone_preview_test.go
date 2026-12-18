package connection_test

import (
	"context"
	"net/http"
	"slices"
	"strings"
	"testing"
)

// A batch asked on its own (no draft: the account's Cards are already in
// force) is worded by KIFF too: the gateway checks each connection as the
// batch would, builds the contract the batch would apply, and has KIFF word
// what connecting does over it (the tools by their titles, and the Cards in
// force they come under). The phone draws and signs only KIFF's lines, so
// the gateway adds no words of its own, and a batch it would refuse is
// worded not at all. With a draft, the preview words the draft as before.
func TestABatchAskedAloneIsWordedByKIFFOverTheContractItApplies(t *testing.T) {
	r := newRig(t, dev)
	open := openToolServer(t)
	controlServers(t, open.URL)
	tool := func(name string, readOnly bool) map[string]any {
		return map[string]any{"name": name, "title": "Coach " + name, "url": open.URL, "tool": "refund", "mode": "verify", "read_only": readOnly,
			"audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}
	}
	conns := []any{tool("taf_task", false), tool("taf_read", true)}
	const path = "/v1/connections/batch/preview"

	status, body := r.do(t, "owner-a", http.MethodPost, path, map[string]any{"connections": conns})
	if status != http.StatusOK || !strings.Contains(body, `"contract_digest":"b1"`) {
		t.Fatalf("a batch alone: %d %s", status, body)
	}
	r.api.mu.Lock()
	asked := append([]fakeBatchPreview(nil), r.api.batchPreviews...)
	drafts := len(r.api.previews)
	r.api.mu.Unlock()
	if len(asked) != 1 || drafts != 0 {
		t.Fatalf("KIFF was asked to word %d batches and %d drafts, want one batch", len(asked), drafts)
	}
	p := asked[0]
	if p.key != "owner-a" || p.titles["taf_task"] != "Coach taf_task" || p.titles["taf_read"] != "Coach taf_read" ||
		!strings.Contains(p.contract, "name: taf_task") || !strings.Contains(p.contract, "name: taf_read") ||
		!slices.Equal(p.tools, []string{"taf_read", "taf_task"}) || len(p.classes) != len(conns) {
		t.Fatalf("asked KIFF with %+v", p)
	}
	if got, _ := r.store.List(context.Background(), "tenant-a"); len(got) != 0 {
		t.Fatalf("a preview left %d tools", len(got))
	}
	// The batch then applies exactly the contract KIFF worded.
	if status, body := r.do(t, "owner-a", http.MethodPost, "/v1/connections/batch", map[string]any{"connections": conns}); status != http.StatusCreated {
		t.Fatalf("batch: %d %s", status, body)
	}
	r.api.mu.Lock()
	applied := r.api.applied["owner-a"]
	r.api.mu.Unlock()
	if applied != p.contract {
		t.Fatalf("the batch applied another contract than the one worded:\napplied:\n%s\nworded:\n%s", applied, p.contract)
	}

	// A batch the gateway would refuse: refused in its words, nothing worded.
	for name, c := range map[string][]any{
		"a name twice":    {tool("taf_z", false), tool("taf_z", false)},
		"a vendor's tool": {map[string]any{"name": "issue_refund", "url": r.tool.URL, "tool": "refund", "credential": toolSecret}},
		"none":            {},
	} {
		if status, body := r.do(t, "owner-a", http.MethodPost, path, map[string]any{"connections": c}); status < 400 || status == http.StatusServiceUnavailable {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	// A draft that isn't one is still refused, never taken as a batch alone.
	for name, d := range map[string]any{"a list": []any{}, "null": nil, "a string": "x"} {
		if status, body := r.do(t, "owner-a", http.MethodPost, path, map[string]any{"connections": conns, "draft": d}); status != http.StatusBadRequest {
			t.Errorf("draft %s: %d %s", name, status, body)
		}
	}
	r.api.mu.Lock()
	n := len(r.api.batchPreviews)
	r.api.previewDown = true
	r.api.mu.Unlock()
	if n != 1 {
		t.Fatalf("refused previews reached KIFF: %d asks", n)
	}
	// KIFF unreachable: said so, never words of the gateway's own.
	if status, body := r.do(t, "owner-a", http.MethodPost, path, map[string]any{"connections": conns}); status != http.StatusServiceUnavailable {
		t.Errorf("KIFF down: %d %s", status, body)
	}
}
