package connection_test

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// listing is a relay whose listing of its one tool, read, can change: what
// it registered with, and what it lists today.
type listing struct {
	mu     sync.Mutex
	schema string
	fail   bool
	onList func()
	lists  int
	name   string // the name it lists its tool under; "read" when empty
}

func (l *listing) set(schema string, fail bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.schema, l.fail = schema, fail
}

func (l *listing) ListTools(context.Context) ([]mcp.Tool, error) {
	l.mu.Lock()
	schema, fail, onList, name := l.schema, l.fail, l.onList, l.name
	l.lists++
	l.mu.Unlock()
	if name == "" {
		name = "read"
	}
	if onList != nil {
		onList()
	}
	if fail {
		return nil, errors.New("listing down")
	}
	return []mcp.Tool{{Name: name, Description: "Read one list", InputSchema: json.RawMessage(schema)}}, nil
}

func (*listing) CallTool(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return mcp.TextResult("ok", false), nil
}

// failingLister answers every listing with err, noting whether the probe
// came with a deadline.
type failingLister struct {
	err     error
	bounded bool
}

func (f *failingLister) ListTools(ctx context.Context, _, _ string) ([]mcp.RemoteTool, error) {
	_, f.bounded = ctx.Deadline()
	return nil, f.err
}

// A relay that pins an argument it didn't list when it registered the tool
// gives it as fixed arguments once its listing has it: KIFF checks them
// against its own probe of the relay now, never against what the relay
// says, and never by skipping the check. The probe has to list the name
// as a top-level string, at the one value it lists if it lists one; a probe
// that fails refuses. The stored schema stays as it was, and the change's
// record keeps the probed schema's hash.
func TestARelayFixesAnArgumentOnlyAsItsServerListsItNow(t *testing.T) {
	r := newRig(t, dev)
	ctx := context.Background()
	l := &listing{}
	before := `{"type":"object","properties":{"limit":{"type":"integer"},"idem":{"type":"string"}}}`
	l.set(before, false)
	relay := httptest.NewServer(&mcp.Server{Name: "relay", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return l, nil }})
	t.Cleanup(relay.Close)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	conn := map[string]any{"name": "list_invoices", "url": relay.URL, "tool": "read", "vendor_tool": "read", "mode": "verify",
		"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem"}
	if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", conn); status != http.StatusCreated {
		t.Fatalf("connect: %d %s", status, body)
	}
	stored := func() (schema, fixed string) {
		var s, f []byte
		if err := r.store.Pool.QueryRow(ctx, `SELECT input_schema, fixed_args FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'list_invoices'`).Scan(&s, &f); err != nil {
			t.Fatal(err)
		}
		return string(s), string(f)
	}
	schemaBefore, _ := stored()
	records := func() int {
		var n int
		if err := r.store.Pool.QueryRow(ctx, `SELECT count(*) FROM gateway.tool_patches WHERE tenant_id = 'tenant-a' AND name = 'list_invoices'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	patch := func(fixed any) (int, string) {
		return r.do(t, "connector-a", http.MethodPatch, "/v1/connections/list_invoices",
			map[string]any{"app": "", "destructive_hint": false, "vendor_pins": []any{}, "fixed_arguments": fixed})
	}
	op := map[string]any{"op": "GetInvoices"}
	refused := func(what string, want int) {
		t.Helper()
		if status, body := patch(op); status != want {
			t.Fatalf("%s: %d %s", what, status, body)
		}
		if _, fixed := stored(); fixed != "" || records() != 0 {
			t.Fatalf("%s: refused, yet kept %q, %d records", what, fixed, records())
		}
	}
	listed := func(prop string) string {
		return `{"type":"object","properties":{"limit":{"type":"integer"},"idem":{"type":"string"},"op":` + prop + `}}`
	}

	// Only the key that registered it, and only then does KIFF probe the
	// relay: another key, an agent or the owner's session sends no request.
	l.mu.Lock()
	listsBefore := l.lists
	l.mu.Unlock()
	for _, key := range []string{"connector-a2", "agent-a", "owner-a"} {
		if status, body := r.do(t, key, http.MethodPatch, "/v1/connections/list_invoices",
			map[string]any{"app": "", "destructive_hint": false, "vendor_pins": []any{}, "fixed_arguments": op}); status != http.StatusForbidden {
			t.Fatalf("%s: %d %s", key, status, body)
		}
	}
	l.mu.Lock()
	if l.lists != listsBefore {
		t.Fatalf("probed the relay %d times for keys that may not change the tool", l.lists-listsBefore)
	}
	l.mu.Unlock()
	// In neither the stored schema nor the listing.
	refused("listed nowhere", http.StatusBadRequest)
	// Listed, but not as KIFF can fix it: no type (a bare const), another
	// type, another value, or several values.
	for what, prop := range map[string]string{
		"a const with no type":      `{"const":"GetInvoices"}`,
		"an integer":                `{"type":"integer"}`,
		"another const":             `{"type":"string","const":"PostRefunds"}`,
		"an enum of several values": `{"type":"string","enum":["GetInvoices","PostRefunds"]}`,
		"an enum of another value":  `{"type":"string","enum":["PostRefunds"]}`,
	} {
		l.set(listed(prop), false)
		refused(what, http.StatusBadRequest)
	}
	// The probe fails, or the server no longer lists the tool: refused,
	// never checked against the stored schema instead. KIFF couldn't read
	// the listing is a 502, so the relay may try again; a listing without
	// the tool is a 422, final for the tool as it's registered.
	l.set(listed(`{"type":"string","const":"GetInvoices"}`), true)
	refused("the probe fails", http.StatusBadGateway)
	l.set(listed(`{"type":"string","const":"GetInvoices"}`), false)
	l.mu.Lock()
	l.name = "read_all"
	l.mu.Unlock()
	refused("the tool isn't listed", http.StatusUnprocessableEntity)
	if status, body := patch(op); status != http.StatusUnprocessableEntity || !strings.Contains(body, "has no tool named read; it lists: read_all") {
		t.Fatalf("the 422 names what's listed: %d %s", status, body)
	}
	l.mu.Lock()
	l.name = ""
	l.mu.Unlock()
	// A listing KIFF couldn't finish, as its client answers one: a timeout,
	// or more pages than it reads. Each is a 502, with the probe bounded by
	// a deadline, nothing kept and no row.
	real := r.h.Remote
	for what, err := range map[string]error{
		"the listing timed out":  fmt.Errorf("tools/list: %w", context.DeadlineExceeded),
		"too many listing pages": errors.New("the tool server lists more pages of tools than KIFF reads"),
	} {
		fake := &failingLister{err: err}
		r.h.Remote = fake
		refused(what, http.StatusBadGateway)
		if !fake.bounded {
			t.Fatalf("%s: the probe had no deadline", what)
		}
	}
	r.h.Remote = real
	// The tool changes between the probe and the change: its upstream tool,
	// its credential (the listing was another credential's view) or its
	// URL. Nothing is kept, and each is put back after.
	l.set(listed(`{"type":"string","const":"GetInvoices"}`), false)
	for what, change := range map[string][2]string{
		"upstream tool moved while probed": {`upstream_tool = 'read_all'`, `upstream_tool = 'read'`},
		"credential replaced while probed": {`credential = '\x0102'::bytea`, `credential = NULL`},
		"URL moved while probed":           {`upstream_url = upstream_url || '/moved'`, `upstream_url = '` + relay.URL + `'`},
	} {
		l.mu.Lock()
		l.onList = func() {
			if _, err := r.store.Pool.Exec(ctx, `UPDATE gateway.tools SET `+change[0]+` WHERE tenant_id = 'tenant-a' AND name = 'list_invoices'`); err != nil {
				t.Error(err)
			}
		}
		l.mu.Unlock()
		refused(what, http.StatusConflict)
		l.mu.Lock()
		l.onList = nil
		l.mu.Unlock()
		if _, err := r.store.Pool.Exec(ctx, `UPDATE gateway.tools SET `+change[1]+` WHERE tenant_id = 'tenant-a' AND name = 'list_invoices'`); err != nil {
			t.Fatal(err)
		}
	}
	// Where KIFF reads or sets a governed value stays refused, listed or not.
	if status, body := patch(map[string]any{"idem": "k"}); status != http.StatusBadRequest {
		t.Fatalf("the idempotency argument: %d %s", status, body)
	}

	// Listed now as a string at the one value pinned: kept.
	probed := listed(`{"type":"string","const":"GetInvoices"}`)
	l.set(probed, false)
	if status, body := patch(op); status != http.StatusNoContent {
		t.Fatalf("listed now: %d %s", status, body)
	}
	schemaAfter, fixed := stored()
	if fixed != `{"op": "GetInvoices"}` {
		t.Fatalf("kept %q", fixed)
	}
	if schemaAfter != schemaBefore {
		t.Fatalf("the stored schema changed: %s, was %s", schemaAfter, schemaBefore)
	}
	var old, next map[string]any
	if err := r.store.Pool.QueryRow(ctx, `SELECT old, new FROM gateway.tool_patches WHERE tenant_id = 'tenant-a' AND name = 'list_invoices'`).Scan(&old, &next); err != nil {
		t.Fatal(err)
	}
	// The hash of the schema the probe listed, not of the one stored.
	sum := sha256.Sum256([]byte(schemaBefore))
	got, _ := next["schema_checked"].(string)
	if len(got) != 64 || got == hex.EncodeToString(sum[:]) || old["schema_checked"] != nil {
		t.Fatalf("recorded old %v, new %v", old, next)
	}
	// Once kept, the same again changes nothing and isn't probed: the relay
	// may stop listing the tool without the kept arguments being refused.
	l.set(probed, true)
	if status, body := patch(op); status != http.StatusNoContent || records() != 1 {
		t.Fatalf("again: %d %s, %d records", status, body, records())
	}
	if status, body := patch(map[string]any{"op": "PostRefunds"}); status != http.StatusConflict || !strings.Contains(body, "kept") {
		t.Fatalf("changed: %d %s", status, body)
	}
}

// A tool that isn't a relay's is never probed for fixed arguments: what
// KIFF keeps of it changes only in KIFF.
func TestFixedArgumentsSendNoProbeToAToolOffARelay(t *testing.T) {
	r := newRig(t, dev)
	l := &listing{}
	l.set(`{"type":"object","properties":{"op":{"type":"string","const":"GetInvoices"},"idem":{"type":"string"}}}`, false)
	direct := httptest.NewServer(&mcp.Server{Name: "direct", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return l, nil }})
	t.Cleanup(direct.Close)
	r.h.RelayURLs = []string{"https://relay.example/v1/relay"}
	conn := map[string]any{"name": "direct_read", "url": direct.URL, "tool": "read", "mode": "verify",
		"audience": "https://direct.example/mcp", "idempotency_argument": "idem"}
	if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", conn); status != http.StatusCreated {
		t.Fatalf("connect: %d %s", status, body)
	}
	l.mu.Lock()
	before := l.lists
	l.mu.Unlock()
	if status, body := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/direct_read",
		map[string]any{"app": "", "destructive_hint": false, "vendor_pins": []any{}, "fixed_arguments": map[string]any{"op": "GetInvoices"}}); status != http.StatusConflict {
		t.Fatalf("a tool off a relay: %d %s", status, body)
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.lists != before {
		t.Fatalf("probed a tool off a relay %d times", l.lists-before)
	}
}

// An enum of the one value pinned is that value: kept.
func TestARelayFixesAnArgumentListedWithOneValue(t *testing.T) {
	r := newRig(t, dev)
	l := &listing{}
	l.set(`{"type":"object","properties":{"op":{"type":"string","enum":["GetInvoices"]},"idem":{"type":"string"}}}`, false)
	relay := httptest.NewServer(&mcp.Server{Name: "relay", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return l, nil }})
	t.Cleanup(relay.Close)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	conn := map[string]any{"name": "list_invoices", "url": relay.URL, "tool": "read", "vendor_tool": "read", "mode": "verify",
		"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem"}
	if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", conn); status != http.StatusCreated {
		t.Fatalf("connect: %d %s", status, body)
	}
	if status, body := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/list_invoices",
		map[string]any{"app": "", "destructive_hint": false, "vendor_pins": []any{}, "fixed_arguments": map[string]any{"op": "GetInvoices"}}); status != http.StatusNoContent {
		t.Fatalf("an enum of one value: %d %s", status, body)
	}
}

// Registration reads a fixed argument's listed value the same way: at the
// one value the tool lists, never another.
func TestARegistrationFixesAnArgumentOnlyAtItsListedValue(t *testing.T) {
	r := newRig(t, dev)
	l := &listing{}
	l.set(`{"type":"object","properties":{"op":{"type":"string","const":"GetInvoices"},"idem":{"type":"string"}}}`, false)
	relay := httptest.NewServer(&mcp.Server{Name: "relay", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return l, nil }})
	t.Cleanup(relay.Close)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	conn := func(name, op string) map[string]any {
		return map[string]any{"name": name, "url": relay.URL, "tool": "read", "vendor_tool": "read", "mode": "verify",
			"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem", "fixed_arguments": map[string]any{"op": op}}
	}
	if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", conn("wrong", "PostRefunds")); status != http.StatusBadRequest {
		t.Fatalf("another value: %d %s", status, body)
	}
	if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", conn("right", "GetInvoices")); status != http.StatusCreated {
		t.Fatalf("the listed value: %d %s", status, body)
	}
}

// Invariant: a tool that keeps fixed arguments takes one more only where KIFF's own row says that it does no harm at that value
// Category: authority
// Attack: its relay's key fixes the guests, or a room, on a calendar whose Card is signed; or changes or drops what's kept beside a
// harmless one; or gives a harmless one that its server doesn't list
// Refused: each, and what's kept stays; the harmless one is kept beside the others, and the tool's calls can then be told as plain
func TestOneMoreFixedArgumentIsTakenOnlyWhereItDoesNoHarm(t *testing.T) {
	r := newRig(t, dev)
	ctx := context.Background()
	const listed = `{"type":"object","additionalProperties":false,"properties":{"summary":{"type":"string"},"idem":{"type":"string"},"attendees":{"type":"string"},"calendar_id":{"type":"string"},"send_updates":{"type":"string"}`
	l := &listing{}
	l.set(listed+`}}`, false)
	relay := httptest.NewServer(&mcp.Server{Name: "relay", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return l, nil }})
	t.Cleanup(relay.Close)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", map[string]any{"name": "add_event", "url": relay.URL, "tool": "read", "vendor_tool": "GOOGLECALENDAR_CREATE_EVENT",
		"app": "googlecalendar", "mode": "verify", "audience": "https://planque.example/v1/relay", "idempotency_argument": "idem",
		"fixed_arguments": map[string]any{"calendar_id": "primary", "send_updates": "none"}}); status != http.StatusCreated {
		t.Fatalf("connect: %d %s", status, body)
	}
	kept := func() string {
		var f []byte
		if err := r.store.Pool.QueryRow(ctx, `SELECT fixed_args FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'add_event'`).Scan(&f); err != nil {
			t.Fatal(err)
		}
		return string(f)
	}
	patch := func(more map[string]any) (int, string) {
		fixed := map[string]any{"calendar_id": "primary", "send_updates": "none"}
		for k, v := range more {
			if fixed[k] = v; v == nil {
				delete(fixed, k)
			}
		}
		return r.do(t, "connector-a", http.MethodPatch, "/v1/connections/add_event",
			map[string]any{"app": "googlecalendar", "destructive_hint": false, "vendor_pins": []any{}, "vendor_args": true, "fixed_arguments": fixed})
	}
	was := kept()
	if status, _ := patch(map[string]any{"create_meeting_room": false}); status == http.StatusNoContent || kept() != was {
		t.Fatalf("one that its server doesn't list: %d, kept %s", status, kept())
	}
	l.set(listed+`,"create_meeting_room":{"type":"boolean","const":false}}}`, false)
	for name, more := range map[string]map[string]any{
		"the guests":                  {"attendees": "ana@customer.example"},
		"a room":                      {"create_meeting_room": true},
		"harmless, said as a text":    {"create_meeting_room": "false"},
		"harmless, and the guests":    {"create_meeting_room": false, "attendees": "ana@customer.example"},
		"harmless, another calendar":  {"create_meeting_room": false, "calendar_id": "team"},
		"harmless, in place of a one": {"create_meeting_room": false, "send_updates": nil},
	} {
		if status, body := patch(more); status != http.StatusConflict || kept() != was {
			t.Errorf("%s: %d %s, kept %s", name, status, body, kept())
		}
	}
	// Its class record fails to be written after the change: the tool can be told as plain, with no date in its record, so it's told as
	// of now, until the record is written.
	undated := func() bool {
		tools, err := gateway.PostgresCatalog{Pool: r.store.Pool}.Tools(ctx, "tenant-a")
		if err != nil || len(tools) != 1 {
			t.Fatalf("%d tools: %v", len(tools), err)
		}
		return tools[0].PlainUndated
	}
	r.h.RecordClasses = func(context.Context, string) error { return errors.New("the record isn't written") }
	if status, body := patch(map[string]any{"create_meeting_room": false}); status != http.StatusNoContent {
		t.Fatalf("the harmless one: %d %s", status, body)
	}
	if !undated() {
		t.Error("a plain tool whose record wasn't written has no date, and nothing says so")
	}
	r.h.RecordClasses = nil
	if status, body := patch(map[string]any{"create_meeting_room": false}); status != http.StatusNoContent {
		t.Fatalf("the harmless one again: %d %s", status, body)
	}
	if undated() {
		t.Error("its record is written, and it's still told as of now")
	}
	if got := kept(); got != `{"calendar_id": "primary", "send_updates": "none", "create_meeting_room": false}` {
		t.Errorf("kept %s", got)
	}
}
