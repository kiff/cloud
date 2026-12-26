package connection_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/gateway/internal/connection"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/testdb"
)

// A connected tool is stored with which of its calls hand out access, as
// the gateway records it: every call of a tool whose output schema can't be
// read, some of a tool its app's hands_out_when rules can reach, none of a
// plain one. Never a constant: KIFF's served gate reads it at once, before
// the next start writes the record again.
// Refused: Insert storing one value for every tool, or leaving the column NULL
func TestAConnectedToolIsStoredWithWhichCallsHandOut(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	if err := invocation.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE gateway.tools`); err != nil {
		t.Fatal(err)
	}
	store := &connection.Store{Pool: pool, Keys: ring(t, "v1")}
	schema := json.RawMessage(`{"type":"object"}`)
	conns := []connection.Connection{
		{Name: "shaped", URL: "https://mine.example/mcp", UpstreamTool: "get_doc", Mode: gateway.ModeVerify, Audience: "https://mine.example/mcp", InputSchema: schema, OutputSchema: json.RawMessage(`"unread"`)},
		{Name: "mail", URL: "https://mine.example/mcp", UpstreamTool: "OUTLOOK_GET_MESSAGE", VendorTool: "OUTLOOK_GET_MESSAGE", App: "outlook", Mode: gateway.ModeVerify, Audience: "https://mine.example/mcp", InputSchema: schema},
		{Name: "pay", URL: "https://mine.example/mcp", UpstreamTool: "pay", Mode: gateway.ModeVerify, Audience: "https://mine.example/mcp", AmountArg: "amount", AmountUnit: "EUR",
			InputSchema: json.RawMessage(`{"type":"object","properties":{"amount":{},"currency":{}},"required":["amount","currency"]}`)},
		{Name: "notes", URL: "https://mine.example/mcp", UpstreamTool: "update_note", Mode: gateway.ModeVerify, Audience: "https://mine.example/mcp", InputSchema: schema},
	}
	if err := store.Change(ctx, "tenant-o", func(tx *connection.Tx) error {
		for _, c := range conns {
			if err := tx.Insert(ctx, c, ""); err != nil {
				return err
			}
		}
		return nil
	}, func([]gateway.Tool) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"shaped": gateway.HandsOutEvery, "mail": gateway.HandsOutSome, "notes": gateway.HandsOutNone} {
		var stored *string
		if err := pool.QueryRow(ctx, `SELECT class_hands_out FROM gateway.tools WHERE tenant_id = 'tenant-o' AND name = $1`, name).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if stored == nil || *stored != want {
			t.Errorf("%s: class_hands_out %v, want %s", name, stored, want)
		}
	}
	for name, want := range map[string]bool{"pay": true, "notes": false} {
		var said bool
		if err := pool.QueryRow(ctx, `SELECT amount_unit_said FROM gateway.tools WHERE tenant_id = 'tenant-o' AND name = $1`, name).Scan(&said); err != nil || said != want {
			t.Errorf("%s: amount_unit_said %v %v, want %v", name, said, err, want)
		}
	}
	// Whose each is, from the moment it's connected: until it's written, no rule of its owner's writes a Card for it.
	var placed int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM gateway.tools WHERE tenant_id = 'tenant-o' AND class_platform IS FALSE`).Scan(&placed); err != nil || placed != 4 {
		t.Errorf("tools stored as their owner's: %d of 4, %v", placed, err)
	}
	// The next start finds nothing to write: the insert stored what the
	// record says.
	if n, err := (gateway.PostgresCatalog{Pool: pool}).RecordTenantClasses(ctx, "tenant-o"); err != nil || n != 0 {
		t.Fatalf("recorded again: %d %v", n, err)
	}
}
