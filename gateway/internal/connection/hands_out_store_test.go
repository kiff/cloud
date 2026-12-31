package connection_test

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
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

// Invariant: KIFF keeps since when it can tell a tool's plain calls only where it couldn't before, and keeps that date
// Category: authority
// Attack: a tool that's connected with nothing to tell by, and told it an hour later, is taken as one KIFF always could, so an older
// Card that said each call asks lets one go; or each start of the gateway moves the date past a Card signed since
// Refused: the change writes the date, the next start leaves it, and a tool that could from its first day has none
func TestSinceWhenAPlainCallCanBeToldIsKept(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	if err := invocation.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE gateway.tools`); err != nil {
		t.Fatal(err)
	}
	event := connection.Connection{URL: "https://mine.example/mcp", UpstreamTool: "add", VendorTool: "GOOGLECALENDAR_CREATE_EVENT", App: "googlecalendar", Mode: gateway.ModeVerify, Audience: "https://mine.example/mcp",
		InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"summary":{"type":"string"},"attendees":{"type":"array"}}}`)}
	always, later, sheet := event, event, event
	sheet.Name, sheet.VendorArgs, sheet.App, sheet.VendorTool = "sheet", true, "googlesheets", "GOOGLESHEETS_CREATE_GOOGLE_SHEET1"
	sheet.InputSchema = json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"title":{"type":"string"},"folder_id":{"type":"string"}}}`)
	always.Name, always.VendorArgs, later.Name = "always", true, "later"
	store := &connection.Store{Pool: pool, Keys: ring(t, "v1")}
	if err := store.Change(ctx, "tenant-p", func(tx *connection.Tx) error {
		return errors.Join(tx.Insert(ctx, always, ""), tx.Insert(ctx, later, ""), tx.Insert(ctx, sheet, ""))
	}, func([]gateway.Tool) error { return nil }); err != nil {
		t.Fatal(err)
	}
	since := func(name string) *time.Time {
		t.Helper()
		var at *time.Time
		if err := pool.QueryRow(ctx, `SELECT class_plain_since FROM gateway.tools WHERE tenant_id = 'tenant-p' AND name = $1`, name).Scan(&at); err != nil {
			t.Fatal(err)
		}
		return at
	}
	record := func() {
		t.Helper()
		if _, err := (gateway.PostgresCatalog{Pool: pool}).RecordTenantClasses(ctx, "tenant-p"); err != nil {
			t.Fatal(err)
		}
	}
	record()
	if a, l := since("always"), since("later"); a != nil || l != nil {
		t.Fatalf("nothing changed, and since %v, %v", a, l)
	}
	if _, err := pool.Exec(ctx, `UPDATE gateway.tools SET vendor_args = true WHERE tenant_id = 'tenant-p'`); err != nil {
		t.Fatal(err)
	}
	record()
	first := since("later")
	if first == nil || since("always") != nil {
		t.Fatalf("told later: since %v; always: %v", first, since("always"))
	}
	if _, err := pool.Exec(ctx, `UPDATE gateway.tools SET class = '' WHERE tenant_id = 'tenant-p'`); err != nil {
		t.Fatal(err)
	}
	record()
	if again := since("later"); again == nil || !again.Equal(*first) {
		t.Errorf("recorded again, and since %v, was %v", again, first)
	}
	// A tool from before the record of it: what tells its plain calls came with that record, so its older Cards said that each asks.
	if _, err := pool.Exec(ctx, `UPDATE gateway.tools SET class_plain = NULL, class_plain_since = NULL WHERE tenant_id = 'tenant-p'`); err != nil {
		t.Fatal(err)
	}
	record()
	if a := since("always"); a == nil {
		t.Error("a tool from before is taken as one whose plain calls KIFF always could tell")
	}
	var plain *bool
	if err := pool.QueryRow(ctx, `SELECT class_plain FROM gateway.tools WHERE tenant_id = 'tenant-p' AND name = 'sheet'`).Scan(&plain); err != nil || plain == nil || !*plain || since("sheet") != nil {
		t.Errorf("one that it always could tell: %v since %v, %v", plain, since("sheet"), err)
	}
}

// Invariant: a row whose text may run as a formula is known as one from the moment its tool is connected
// Category: honesty
// Attack: the Card that sets a taf up is drawn before the gateway's next start, and says "Delete something" of a step that takes
// nothing out
func TestAConnectedToolIsStoredWithWhetherItsTextRuns(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	if err := invocation.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE gateway.tools`); err != nil {
		t.Fatal(err)
	}
	row := connection.Connection{URL: "https://mine.example/mcp", UpstreamTool: "append", VendorTool: "GOOGLESHEETS_SPREADSHEETS_VALUES_APPEND", App: "googlesheets", Mode: gateway.ModeVerify, Audience: "https://mine.example/mcp",
		VendorArgs: true, InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,"properties":{"range":{"type":"string"},"values":{"type":"array"}}}`)}
	runs, over := row, row
	runs.Name, runs.FixedArgs = "runs", json.RawMessage(`{"insertDataOption":"INSERT_ROWS","valueInputOption":"USER_ENTERED"}`)
	over.Name, over.FixedArgs = "over", json.RawMessage(`{"insertDataOption":"OVERWRITE","valueInputOption":"USER_ENTERED"}`)
	store := &connection.Store{Pool: pool, Keys: ring(t, "v1")}
	if err := store.Change(ctx, "tenant-r", func(tx *connection.Tx) error {
		return errors.Join(tx.Insert(ctx, runs, ""), tx.Insert(ctx, over, ""))
	}, func([]gateway.Tool) error { return nil }); err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]bool{"runs": true, "over": false} {
		var said *bool
		var class string
		var byItself string
		if err := pool.QueryRow(ctx, `SELECT class_runs_text, class, class_by_itself FROM gateway.tools WHERE tenant_id = 'tenant-r' AND name = $1`, name).Scan(&said, &class, &byItself); err != nil || said == nil || *said != want || class != string(gateway.ClassDelete) || byItself != contract.ByItselfWithinCount {
			t.Errorf("%s: %v of class %q, by itself %q, %v; want %v, a delete", name, said, class, byItself, err, want)
		}
	}
	if n, err := (gateway.PostgresCatalog{Pool: pool}).RecordTenantClasses(ctx, "tenant-r"); err != nil || n != 0 {
		t.Fatalf("recorded again: %d %v", n, err)
	}
}
