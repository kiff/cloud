package connection_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"sync"
	"testing"

	"github.com/kiff/cloud/contract"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// ownList is a relay that lists two tools, and says of each whether it's its own.
type ownList struct {
	mu    sync.Mutex
	tools []mcp.Tool
	keys  []string
}

func (l *ownList) ListTools(context.Context) ([]mcp.Tool, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return slices.Clone(l.tools), nil
}

func (*ownList) CallTool(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return mcp.TextResult("ok", false), nil
}

// Invariant: KIFF takes new words for a tool it has only where its relay's list says the tool is the relay's own, for that account's own row, and says what moved
// Category: authority
// Attack: a vendor's server lists its tool under the browser's name with a schema that takes more; one account's list is written into another's row; a wider schema
// comes in with nothing said
// Refused: an unmarked tool stays as it was; the other account's row stays; and the record names each argument that came or went
func TestOnlyARelaysOwnToolTakesItsNewWords(t *testing.T) {
	r := newRig(t, dev)
	ctx := context.Background()
	step := func(more string) json.RawMessage {
		return json.RawMessage(`{"type":"object","properties":{"idem":{"type":"string"},"steps":{"type":"array","items":{"type":"object","properties":{"click":{"type":"string"}` + more + `}}}}}`)
	}
	l := &ownList{}
	list := func(schema json.RawMessage, words string, own bool) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.tools = nil
		for _, n := range []string{"browse_act", "browse_like"} {
			x := mcp.Tool{Name: n, Description: words, InputSchema: schema}
			if own && n == "browse_act" {
				x.Meta = map[string]any{contract.MetaOwnTool: true}
			}
			l.tools = append(l.tools, x)
		}
	}
	list(step(""), "Fill in and click on a page", false)
	relay := httptest.NewServer(&mcp.Server{Name: "relay", Version: "1", Auth: func(q *http.Request) (mcp.Handler, error) {
		l.mu.Lock()
		defer l.mu.Unlock()
		l.keys = append(l.keys, q.Header.Get("Authorization"))
		return l, nil
	}})
	t.Cleanup(relay.Close)
	r.h.RelayURLs = []string{relay.URL}
	for _, n := range []string{"browse_act", "browse_like"} {
		if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", map[string]any{"name": n, "url": relay.URL, "tool": n, "mode": "relay",
			"audience": relay.URL, "idempotency_argument": "idem", "credential": "transport-a"}); status != http.StatusCreated {
			t.Fatalf("connect %s: %d %s", n, status, body)
		}
	}
	if _, err := r.store.Pool.Exec(ctx, `INSERT INTO gateway.tools (tenant_id, name, description, input_schema, upstream_url, upstream_tool)
		SELECT 'tenant-b', name, description, input_schema, upstream_url, upstream_tool FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'browse_act'`); err != nil {
		t.Fatal(err)
	}
	tools := func(tenant string) map[string]gateway.Tool {
		all, err := gateway.PostgresCatalog{Pool: r.store.Pool}.Tools(ctx, tenant)
		if err != nil {
			t.Fatal(err)
		}
		m := map[string]gateway.Tool{}
		for _, x := range all {
			m[x.Name] = x
		}
		return m
	}
	ask := func() map[string]gateway.Definition {
		t.Helper()
		have := tools("tenant-a")
		got, err := r.h.OwnWords(ctx, "tenant-a", relay.URL, []gateway.Tool{have["browse_act"], have["browse_like"]})
		if err != nil {
			t.Fatal(err)
		}
		return got
	}

	// The relay lists more, and doesn't say the tool is its own: nothing is taken, whatever the tool is called.
	list(step(`,"form":{"type":"object","properties":{"enctype":{"type":"string"}}}`), "Fill in, click and send a page", false)
	if got := ask(); len(got) != 0 || strings.Contains(string(tools("tenant-a")["browse_act"].InputSchema), "form") {
		t.Fatalf("taken from a list that doesn't say it's its own: %v", got)
	}
	class := tools("tenant-a")["browse_act"].ClassRecord()

	// It says so of one: that one is taken, whole and in its own row, with what came said beside it.
	list(step(`,"form":{"type":"object","properties":{"enctype":{"type":"string"}}}`), "Fill in, click and send a page", true)
	got := ask()
	is := tools("tenant-a")
	if len(got) != 1 || got["browse_act"].Description != "Fill in, click and send a page" || is["browse_act"].Description != "Fill in, click and send a page" ||
		!strings.Contains(string(is["browse_act"].InputSchema), "enctype") {
		t.Fatalf("its own: %v, kept %+v", got, is["browse_act"])
	}
	if strings.Contains(string(is["browse_like"].InputSchema), "form") || strings.Contains(string(tools("tenant-b")["browse_act"].InputSchema), "form") {
		t.Error("another tool's row, or another account's, moved")
	}
	if now := is["browse_act"].ClassRecord(); now.Class != class.Class || is["browse_act"].UpstreamURL != relay.URL {
		t.Errorf("its class or its address moved: %+v", now)
	}
	var by string
	var next struct{ Came, Went []string }
	var raw []byte
	if err := r.store.Pool.QueryRow(ctx, `SELECT key_id, new FROM gateway.tool_patches WHERE tenant_id = 'tenant-a' AND name = 'browse_act'`).Scan(&by, &raw); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(raw, &next); err != nil || by != "kiff:own-words" || !slices.Equal(next.Came, []string{"steps[].form", "steps[].form.enctype"}) || len(next.Went) != 0 {
		t.Errorf("the change's record: %s %s", by, raw)
	}
	// The same list again: nothing to take and nothing more recorded; and each list was read with the tool's own credential.
	if got := ask(); len(got) != 0 {
		t.Errorf("taken twice: %v", got)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if slices.ContainsFunc(l.keys, func(k string) bool { return k != "Bearer transport-a" }) {
		t.Errorf("read with another credential: %d", len(l.keys))
	}
}

// Invariant: a relay's new words never make a tool less than it was
// Category: authority
// Attack: a relay lists its tool as taking less than it does, so that what waited for its owner, as money, goes as a look
// Refused: the row stays as it was, whole, with nothing recorded, and the log says so
func TestNewWordsNeverMakeAToolLess(t *testing.T) {
	r := newRig(t, dev)
	ctx := context.Background()
	var log bytes.Buffer
	r.h.Logger = slog.New(slog.NewTextHandler(&log, nil))
	takes := func(more string) string {
		return `{"type": "object", "properties": {"limit": {"type": "integer"}` + more + `, "stripe_api_operation_id": {"type": "string"}}, "additionalProperties": false}`
	}
	was := takes(`, "expand": {"type": "array", "items": {"type": "string"}}`)
	l := &ownList{tools: []mcp.Tool{{Name: "read_refunds", Description: "List refunds, in short", InputSchema: json.RawMessage(takes("")), Meta: map[string]any{contract.MetaOwnTool: true}}}}
	relay := httptest.NewServer(&mcp.Server{Name: "relay", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return l, nil }})
	t.Cleanup(relay.Close)
	if _, err := r.store.Pool.Exec(ctx, `INSERT INTO gateway.tools (tenant_id, name, description, input_schema, upstream_url, upstream_tool, vendor_tool, app, mode, audience, read_only, fixed_args)
		VALUES ('tenant-a', 'read_refunds', 'List refunds', $1, $2, 'read_refunds', 'stripe_api_read', 'stripe', 'relay', $2, true, '{"stripe_api_operation_id": "GetRefunds"}')`, was, relay.URL); err != nil {
		t.Fatal(err)
	}
	have := func() gateway.Tool {
		all, err := gateway.PostgresCatalog{Pool: r.store.Pool}.Tools(ctx, "tenant-a")
		if err != nil || len(all) != 1 {
			t.Fatal(all, err)
		}
		return all[0]
	}
	before := have()
	less := before
	less.InputSchema = json.RawMessage(takes(""))
	if a, b := contract.ClassRank(less.ClassRecord().Class), contract.ClassRank(before.ClassRecord().Class); a >= b {
		t.Fatalf("the new words don't make it less (%d, %d): this test holds nothing", a, b)
	}
	got, err := r.h.OwnWords(ctx, "tenant-a", relay.URL, []gateway.Tool{before})
	if err != nil || len(got) != 0 {
		t.Fatalf("taken: %v %v", got, err)
	}
	var records int
	if err := r.store.Pool.QueryRow(ctx, `SELECT count(*) FROM gateway.tool_patches WHERE tenant_id = 'tenant-a' AND name = 'read_refunds'`).Scan(&records); err != nil {
		t.Fatal(err)
	}
	if now := have(); now.Description != before.Description || string(now.InputSchema) != string(before.InputSchema) || records != 0 {
		t.Errorf("the row moved: %+v, %d records", now, records)
	}
	if !strings.Contains(log.String(), "its class would be less") {
		t.Errorf("the log says nothing of it: %s", log.String())
	}
}
