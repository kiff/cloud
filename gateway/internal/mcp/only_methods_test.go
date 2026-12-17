package mcp

import (
	"bytes"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
)

// Invariant: a client on OnlyMethods sends only the listed JSON-RPC methods, and refuses anything else before it leaves
// Category: authority
// Attack: a job meant to list a relay's tools, holding a stored key, sends tools/call through the same client, so it calls a tool with someone's key
// Refused: the transport refuses tools/call (and a batch holding one, a non-POST, an unreadable body) before the request reaches the server
func TestAListOnlyClientSendsOnlyAList(t *testing.T) {
	var mu sync.Mutex
	got := []string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		var m struct {
			Method string `json:"method"`
			ID     any    `json:"id"`
		}
		_ = json.Unmarshal(b, &m)
		mu.Lock()
		got = append(got, m.Method)
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		switch m.Method {
		case "tools/list":
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{"tools": []any{map[string]any{"name": "ACME_GET_FILE", "inputSchema": map[string]any{"type": "object"}}}}})
		default:
			_ = json.NewEncoder(w).Encode(map[string]any{"jsonrpc": "2.0", "id": m.ID, "result": map[string]any{}})
		}
	}))
	defer srv.Close()
	hc := &http.Client{Transport: OnlyMethods{Base: http.DefaultTransport, Methods: ListOnly}}
	c := &Client{HTTP: hc}
	tools, err := c.ListTools(t.Context(), srv.URL, "key")
	if err != nil || len(tools) != 1 {
		t.Fatalf("list: %v %v", tools, err)
	}
	for _, m := range got {
		if m != "server/discover" && m != "initialize" && m != "notifications/initialized" && m != "tools/list" {
			t.Errorf("sent %q", m)
		}
	}
	sent := len(got)
	for name, body := range map[string]string{
		"a call":           `{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"ACME_DELETE"}}`,
		"a batch with one": `[{"jsonrpc":"2.0","id":1,"method":"tools/list"},{"jsonrpc":"2.0","id":2,"method":"tools/call"}]`,
		"no method":        `{"jsonrpc":"2.0","id":1}`,
		"not JSON":         `tools/call`,
	} {
		resp, err := hc.Post(srv.URL, "application/json", bytes.NewReader([]byte(body)))
		if err == nil {
			resp.Body.Close()
			t.Errorf("%s was sent", name)
		}
	}
	if resp, err := hc.Get(srv.URL); err == nil {
		resp.Body.Close()
		t.Error("a GET was sent")
	}
	if len(got) != sent {
		t.Errorf("the server got %d more requests", len(got)-sent)
	}
}
