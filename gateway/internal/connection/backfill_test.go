package connection_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"

	"github.com/kiff/cloud/gateway/internal/connection"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/mcp"
	"github.com/kiff/cloud/gateway/internal/testdb"
)

const relay = "https://planque.example"

// fakeRelay lists tools by URL and key, and records each list it's asked
// for: the URL and the key it was sent.
type fakeRelay struct {
	lists  map[string][]mcp.RemoteTool
	fail   map[string]bool
	calls  []string
	during func()
}

func (f *fakeRelay) ListTools(_ context.Context, url, bearer string) ([]mcp.RemoteTool, error) {
	f.calls = append(f.calls, url+" "+bearer)
	if f.during != nil {
		f.during()
	}
	if f.fail[url] {
		return nil, errors.New("relay down")
	}
	return f.lists[url+" "+bearer], nil
}

type backfillRig struct {
	store *connection.Store
	relay *fakeRelay
	b     *connection.Backfill
}

func newBackfillRig(t *testing.T) *backfillRig {
	t.Helper()
	pool := testdb.Pool(t)
	ctx := context.Background()
	if err := invocation.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE gateway.tools`); err != nil {
		t.Fatal(err)
	}
	r := &backfillRig{store: &connection.Store{Pool: pool, Keys: ring(t, "v1")}, relay: &fakeRelay{lists: map[string][]mcp.RemoteTool{}, fail: map[string]bool{}}}
	r.b = &connection.Backfill{Store: r.store, Remote: r.relay, RelayURLs: []string{relay}, Catalog: gateway.PostgresCatalog{Pool: pool}}
	return r
}

// row stores a relay tool for tenant under name, at url, with key cred.
func (r *backfillRig) row(t *testing.T, tenant, name, url, upstream, cred string, readOnly bool) {
	t.Helper()
	kid, sealed, err := r.store.Keys.Seal(tenant, name, cred)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := r.store.Pool.Exec(context.Background(), `INSERT INTO gateway.tools
		(tenant_id, name, input_schema, upstream_url, upstream_tool, credential_key_id, credential, read_only, vendor_tool, app)
		VALUES ($1, $2, '{"type":"object"}', $3, $4, $5, $6, $7, $4, 'acme')`, tenant, name, url, upstream, kid, sealed, readOnly); err != nil {
		t.Fatal(err)
	}
}

func (r *backfillRig) schema(t *testing.T, tenant, name string) string {
	t.Helper()
	var s *string
	if err := r.store.Pool.QueryRow(context.Background(), `SELECT output_schema::text FROM gateway.tools WHERE tenant_id = $1 AND name = $2`,
		tenant, name).Scan(&s); err != nil {
		t.Fatal(err)
	}
	if s == nil {
		return ""
	}
	return *s
}

var linkSchema = json.RawMessage(`{"type":"object","properties":{"download_url":{"type":"string"},"expires_at":{"type":"string"}}}`)

// Invariant: the backfill sends a stored key only to a relay's host over https on its default port with no user info, fills only the row the list names, and only where nothing is stored yet
// Category: authority
// Attack: a stored key sent to a row's URL on another host, over http, on another port or with user info; one tenant's list written to another's row; a schema stored since the select overwritten
// Refused: such a row is skipped and counted, never opened; a list is reused only for the same tenant, URL and key; the write is WHERE output_schema IS NULL
func TestTheBackfillSendsAKeyOnlyToARelayAndFillsOnlyItsOwnRow(t *testing.T) {
	r := newBackfillRig(t)
	ctx := context.Background()
	mine := relay + "/mcp/t1/g1"
	r.row(t, "t1", "get_file", mine, "ACME_GET_FILE", "key-1", true)
	r.row(t, "t1", "get_note", mine, "ACME_GET_NOTE", "key-1", true)
	r.row(t, "t2", "get_file", mine, "ACME_GET_FILE", "key-2", true)
	for i, u := range []string{"http://planque.example/mcp", "https://planque.example:8443/mcp", "https://user@planque.example/mcp", "https://other.example/mcp"} {
		r.row(t, "t1", "off_"+string(rune('a'+i)), u, "ACME_GET_FILE", "key-1", true)
	}
	r.relay.lists[mine+" key-1"] = []mcp.RemoteTool{{Name: "ACME_GET_FILE", OutputSchema: linkSchema}, {Name: "ACME_GET_NOTE", OutputSchema: json.RawMessage(`{"type":"object"}`)}}
	r.relay.lists[mine+" key-2"] = []mcp.RemoteTool{{Name: "ACME_GET_FILE", OutputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`)}}
	// Two tenants holding the same key at the same URL still list apart.
	shared := relay + "/mcp/shared"
	r.row(t, "t4", "get_file", shared, "ACME_GET_FILE", "same-key", true)
	r.row(t, "t5", "get_file", shared, "ACME_GET_FILE", "same-key", true)
	r.relay.lists[shared+" same-key"] = []mcp.RemoteTool{{Name: "ACME_GET_FILE", OutputSchema: json.RawMessage(`{"type":"object"}`)}}
	c, err := r.b.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if c.SkippedHost != 4 || c.Listed != 4 || c.Filled != 5 || len(r.relay.calls) != 4 {
		t.Errorf("counts %+v, lists %q", c, r.relay.calls)
	}
	for _, call := range r.relay.calls {
		if call != mine+" key-1" && call != mine+" key-2" && call != shared+" same-key" {
			t.Errorf("a key was sent to %q", call)
		}
	}
	if s := r.schema(t, "t2", "get_file"); s != `{"type": "object", "properties": {"id": {"type": "string"}}}` {
		t.Errorf("t2's row holds %s, not its own list's", s)
	}
	for _, n := range []string{"off_a", "off_b", "off_c", "off_d"} {
		if s := r.schema(t, "t1", n); s != "" {
			t.Errorf("%s was filled: %s", n, s)
		}
	}
}

// Invariant: the backfill opens only a live connection's key, writes nothing on a dry run, keeps what was stored since it read the row, keeps an unreadable schema as unread, and doesn't retry a failed list
// Category: authority
// Attack: a paused tool's key opened; a dry run that writes; a reconnect's schema overwritten; an unreadable schema stored as none; a relay hammered with retries
// Refused: each as stated, each counted
func TestTheBackfillIsLiveOnlyDryFirstAndOnce(t *testing.T) {
	r := newBackfillRig(t)
	ctx := context.Background()
	u := relay + "/mcp/t1/g1"
	r.row(t, "t1", "get_file", u, "ACME_GET_FILE", "key-1", true)
	r.row(t, "t1", "paused", u, "ACME_GET_PAUSED", "key-1", true)
	if _, err := r.store.Pool.Exec(ctx, `UPDATE gateway.tools SET paused_reason = 'verify' WHERE name = 'paused'`); err != nil {
		t.Fatal(err)
	}
	r.row(t, "t1", "too_big", u, "ACME_GET_BIG", "key-1", true)
	r.row(t, "t1", "reconnected", u, "ACME_GET_AGAIN", "key-1", true)
	r.relay.lists[u+" key-1"] = []mcp.RemoteTool{
		{Name: "ACME_GET_FILE", OutputSchema: linkSchema},
		{Name: "ACME_GET_PAUSED", OutputSchema: linkSchema},
		{Name: "ACME_GET_BIG", OutputSchema: json.RawMessage(`{"type":`)},
		{Name: "ACME_GET_AGAIN", OutputSchema: linkSchema},
	}

	r.b.DryRun = true
	dry, err := r.b.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if dry.Filled != 3 || dry.ClassRises == 0 || r.schema(t, "t1", "get_file") != "" {
		t.Errorf("dry run: %+v, get_file %q", dry, r.schema(t, "t1", "get_file"))
	}

	r.b.DryRun = false
	r.relay.calls = nil
	r.relay.during = func() {
		_, _ = r.store.Pool.Exec(ctx, `UPDATE gateway.tools SET output_schema = '{"type":"object","title":"since"}' WHERE name = 'reconnected'`)
	}
	c, err := r.b.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if s := r.schema(t, "t1", "paused"); s != "" {
		t.Errorf("a paused tool was filled: %s", s)
	}
	if s := r.schema(t, "t1", "too_big"); s != `"unread"` {
		t.Errorf("an unreadable schema was kept as %q", s)
	}
	if s := r.schema(t, "t1", "reconnected"); s != `{"type": "object", "title": "since"}` {
		t.Errorf("a schema stored since the select was overwritten: %s", s)
	}
	if c.Selected != 3 || c.Filled != 2 || len(r.relay.calls) != 1 {
		t.Errorf("counts %+v, lists %d", c, len(r.relay.calls))
	}

	// A list that fails stays failed: no retry, the rows stay empty.
	r.row(t, "t3", "get_file", relay+"/mcp/t3/g1", "ACME_GET_FILE", "key-3", true)
	r.row(t, "t3", "get_note", relay+"/mcp/t3/g1", "ACME_GET_NOTE", "key-3", true)
	r.relay.fail[relay+"/mcp/t3/g1"] = true
	r.relay.calls, r.relay.during = nil, nil
	c, err = r.b.Run(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if c.Failed != 2 || len(r.relay.calls) != 1 || r.schema(t, "t3", "get_file") != "" {
		t.Errorf("a failed list: %+v, lists %d", c, len(r.relay.calls))
	}
}

// Invariant: a relay read whose filled schema hands out a link asks at its next call
// Category: authority
// Attack: the backfill fills the schema but the call is still read as a read, so a link that lets anyone in goes out unasked
// Refused: once filled, the tool reads as calls read it (PostgresCatalog.Tools) as irreversible, by its shape, with its class record rewritten
func TestAFilledLinkSchemaAsksAtTheNextCall(t *testing.T) {
	r := newBackfillRig(t)
	ctx := context.Background()
	u := relay + "/mcp/t1/g1"
	r.row(t, "t1", "get_file", u, "ACME_GET_FILE", "key-1", true)
	r.relay.lists[u+" key-1"] = []mcp.RemoteTool{{Name: "ACME_GET_FILE", OutputSchema: linkSchema}}
	before, err := gateway.PostgresCatalog{Pool: r.store.Pool}.Tools(ctx, "t1")
	if err != nil || len(before) != 1 {
		t.Fatal(before, err)
	}
	if c, _ := before[0].ClassBy(); c != gateway.ClassRead {
		t.Fatalf("before: %s, want read", c)
	}
	c, err := r.b.Run(ctx)
	if err != nil || c.Filled != 1 || c.Recorded == 0 {
		t.Fatalf("%+v %v", c, err)
	}
	after, err := gateway.PostgresCatalog{Pool: r.store.Pool}.Tools(ctx, "t1")
	if err != nil || len(after) != 1 {
		t.Fatal(after, err)
	}
	if cl, _ := after[0].ClassBy(); cl != gateway.ClassIrreversible {
		t.Errorf("after the fill: %s, want irreversible (asks every call)", cl)
	}
	var stored string
	if err := r.store.Pool.QueryRow(ctx, `SELECT class FROM gateway.tools WHERE tenant_id = 't1' AND name = 'get_file'`).Scan(&stored); err != nil || stored != "irreversible" {
		t.Errorf("the class record says %q, %v", stored, err)
	}
}
