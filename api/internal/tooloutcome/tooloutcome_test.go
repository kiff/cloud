package tooloutcome_test

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/testdb"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

func TestFromRecord(t *testing.T) {
	at := time.Date(2026, 10, 8, 9, 36, 0, 0, time.UTC)
	rec := func(r tooloutcome.Record) tooloutcome.Record { r.At = at; return r }
	for name, c := range map[string]struct {
		r    tooloutcome.Record
		want tooloutcome.Outcome
		ok   bool
	}{
		"recorded done": {rec(tooloutcome.Record{State: "forwarded", ToolOutcome: "done", HasResult: true}), tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, true},
		// Found at the vendor by the gateway's status read (kiff/tafs#498).
		"found at the vendor": {rec(tooloutcome.Record{State: "forwarded", ToolOutcome: "done", Found: true}), tooloutcome.Outcome{Status: tooloutcome.Done, Found: true, At: at}, true},
		"recorded refusal":    {rec(tooloutcome.Record{State: "forwarded", ToolOutcome: "error", ToolError: "card declined"}), tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, Message: "card declined", At: at}, true},
		"stopped by the connection": {rec(tooloutcome.Record{State: "forwarded", ToolOutcome: "error", ToolError: "Refused by planque: no.", ConnectionStopped: "may_place_an_order"}),
			tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, Message: "Refused by planque: no.", StoppedBy: "connection", Code: "may_place_an_order", At: at}, true},
		"refused by the connection": {rec(tooloutcome.Record{State: "forwarded", ToolOutcome: "error", ToolError: "Refused by planque: no.", ConnectionRefusal: "halt_unknown"}),
			tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, Message: "Refused by planque: no.", RefusedBy: "connection", Code: "halt_unknown", At: at}, true},
		// A send the connection handed to the person: neither refused nor
		// not sent, whatever else the record says.
		"handed to the person": {rec(tooloutcome.Record{State: "forwarded", ToolOutcome: "error", ToolError: "Refused by planque: held.", ConnectionHeld: "held_send"}),
			tooloutcome.Outcome{Status: tooloutcome.HeldForPerson, Message: "Refused by planque: held.", Code: "held_send", At: at}, true},
		"handed, then sent": {rec(tooloutcome.Record{State: "forwarded", ToolOutcome: "error", ConnectionHeld: "held_send", HeldEnd: "sent"}),
			tooloutcome.Outcome{Status: tooloutcome.HeldForPerson, Code: "held_send", Ended: "sent", At: at}, true},
		// Rows from before tool_outcome, or from an older
		// gateway during a rollout, are read from their result while it is
		// kept, and as not recorded once it is purged, never as done.
		"legacy refusal, result kept": {rec(tooloutcome.Record{State: "forwarded", HasResult: true, ResultError: true, ResultText: " Refund  declined "}),
			tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, Message: "Refund declined", At: at}, true},
		"legacy success, result kept": {rec(tooloutcome.Record{State: "forwarded", HasResult: true}), tooloutcome.Outcome{Status: tooloutcome.Done, At: at}, true},
		"legacy, result purged":       {rec(tooloutcome.Record{State: "forwarded"}), tooloutcome.Outcome{Status: tooloutcome.NotRecorded, At: at}, true},
		"unknown":                     {rec(tooloutcome.Record{State: "unknown", Message: "response lost"}), tooloutcome.Outcome{Status: tooloutcome.Unknown, Message: "response lost", At: at}, true},
		"failed":                      {rec(tooloutcome.Record{State: "failed", Message: "credential unreadable"}), tooloutcome.Outcome{Status: tooloutcome.NotSent, Message: "credential unreadable", At: at}, true},
		"forwarding":                  {rec(tooloutcome.Record{State: "forwarding"}), tooloutcome.Outcome{Status: tooloutcome.Sending, At: at}, true},
		"held":                        {rec(tooloutcome.Record{State: "held"}), tooloutcome.Outcome{}, false},
		"refused":                     {rec(tooloutcome.Record{State: "refused"}), tooloutcome.Outcome{}, false},
	} {
		got, ok := tooloutcome.FromRecord(c.r)
		if ok != c.ok || got != c.want {
			t.Errorf("%s: %+v %v, want %+v %v", name, got, ok, c.want, c.ok)
		}
	}
}

// postgresURL is this package's test database; without
// KIFF_TEST_POSTGRES_URL the Postgres-backed tests skip.
func postgresURL(t *testing.T) string {
	t.Helper()
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set; skipping Postgres-backed test")
	}
	return url
}

// The API reads the gateway's own records in the shared database, scoped
// to the tenant, and only by proposal id. Without the gateway's tables it
// reads nothing.
func TestPostgresReadsTheGatewayRecord(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	withoutGatewaySchema(t, pool)
	r := tooloutcome.NewPostgres(pool)
	if got, err := r.Outcomes(ctx, "t1", []string{"tc-1"}); err != nil || len(got) != 0 {
		t.Fatalf("without the gateway's tables: %v %v", got, err)
	}
	// The table as an older gateway left it: no tool_error or
	// tool_outcome. Delivered calls read from their result while it is
	// kept, and as not recorded once purged.
	if _, err := pool.Exec(ctx, `
		CREATE SCHEMA gateway;
		CREATE TABLE gateway.invocations (key text PRIMARY KEY, tenant_id text NOT NULL, state text NOT NULL,
			message text NOT NULL DEFAULT '', result jsonb, updated_at timestamptz NOT NULL);
		INSERT INTO gateway.invocations VALUES
			('tc-old-refused', 't1', 'forwarded', '', '{"content":[{"type":"text","text":"Refund declined"}],"isError":true}', now()),
			('tc-old-purged', 't1', 'forwarded', '', NULL, now()),
			('tc-bad-iserror', 't1', 'forwarded', '', '{"content":[{"type":"text","text":"ok"}],"isError":"maybe"}', now())`); err != nil {
		t.Fatal(err)
	}
	// A tool's result with a non-boolean isError does not
	// fail the read, so the refusal next to it still shows. The malformed
	// flag itself reads as a refusal, never as done.
	got, err := r.Outcomes(ctx, "t1", []string{"tc-old-refused", "tc-old-purged", "tc-bad-iserror"})
	if err != nil || got["tc-old-refused"].Status != tooloutcome.RefusedByTool || got["tc-old-refused"].Message != "Refund declined" ||
		got["tc-old-purged"].Status != tooloutcome.NotRecorded || got["tc-bad-iserror"].Status != tooloutcome.RefusedByTool {
		t.Fatalf("before the columns: %+v %v", got, err)
	}

	// Then as this gateway leaves it: the columns added with their
	// defaults, so old rows keep tool_outcome '' (not recorded).
	if _, err := pool.Exec(ctx, `
		ALTER TABLE gateway.invocations ADD COLUMN tool_error text NOT NULL DEFAULT '';
		ALTER TABLE gateway.invocations ADD COLUMN tool_outcome text NOT NULL DEFAULT '';
		INSERT INTO gateway.invocations (key, tenant_id, state, tool_error, tool_outcome, result, updated_at) VALUES
			('tc-done', 't1', 'forwarded', '', 'done', NULL, now()),
			('tc-refused', 't1', 'forwarded', 'Refund amount is greater than unrefunded amount', 'error', NULL, now()),
			('tc-other-tenant', 't2', 'forwarded', 'not yours', 'error', NULL, now()),
			('tc-held', 't1', 'held', '', '', NULL, now())`); err != nil {
		t.Fatal(err)
	}
	got, err = r.Outcomes(ctx, "t1", []string{"tc-done", "tc-refused", "tc-other-tenant", "tc-held", "tc-missing", "tc-old-refused", "tc-old-purged"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 4 || got["tc-done"].Status != tooloutcome.Done ||
		got["tc-refused"].Status != tooloutcome.RefusedByTool || got["tc-refused"].Message != "Refund amount is greater than unrefunded amount" ||
		got["tc-old-refused"].Status != tooloutcome.RefusedByTool || got["tc-old-purged"].Status != tooloutcome.NotRecorded {
		t.Errorf("outcomes: %+v", got)
	}

	// And with connection_refusal: a call the connection refused before
	// sending carries its code; a vendor's error next to it doesn't.
	if _, err := pool.Exec(ctx, `
		ALTER TABLE gateway.invocations ADD COLUMN connection_refusal text NOT NULL DEFAULT '';
		INSERT INTO gateway.invocations (key, tenant_id, state, tool_error, tool_outcome, connection_refusal, result, updated_at) VALUES
			('tc-conn', 't1', 'forwarded', 'Refused by planque: no.', 'error', 'halt_unknown', NULL, now())`); err != nil {
		t.Fatal(err)
	}
	got, err = r.Outcomes(ctx, "t1", []string{"tc-conn", "tc-refused"})
	if err != nil || got["tc-conn"].Status != tooloutcome.RefusedByTool || got["tc-conn"].RefusedBy != "connection" || got["tc-conn"].Code != "halt_unknown" ||
		got["tc-refused"].RefusedBy != "" || got["tc-refused"].Code != "" {
		t.Errorf("with connection_refusal: %+v %v", got, err)
	}

	// And with connection_stopped: one it stopped part of the way carries its code, and is never said to have been refused
	// before anything was sent.
	if _, err := pool.Exec(ctx, `
		ALTER TABLE gateway.invocations ADD COLUMN connection_stopped text NOT NULL DEFAULT '';
		INSERT INTO gateway.invocations (key, tenant_id, state, tool_error, tool_outcome, connection_stopped, result, updated_at) VALUES
			('tc-stopped', 't1', 'forwarded', 'Refused by planque: no. The steps before it ran.', 'error', 'may_place_an_order', NULL, now())`); err != nil {
		t.Fatal(err)
	}
	got, err = r.Outcomes(ctx, "t1", []string{"tc-stopped", "tc-conn"})
	if s := got["tc-stopped"]; err != nil || s.Status != tooloutcome.RefusedByTool || s.StoppedBy != "connection" || s.Code != "may_place_an_order" || s.RefusedBy != "" ||
		got["tc-conn"].StoppedBy != "" || got["tc-conn"].RefusedBy != "connection" {
		t.Errorf("with connection_stopped: %+v %v", got, err)
	}

	// And with status_evidence: a call the gateway's status read found at
	// the vendor reads as found; a done call next to it doesn't.
	if _, err := pool.Exec(ctx, `
		ALTER TABLE gateway.invocations ADD COLUMN status_evidence jsonb;
		INSERT INTO gateway.invocations (key, tenant_id, state, tool_error, tool_outcome, status_evidence, result, updated_at) VALUES
			('tc-found', 't1', 'forwarded', '', 'done', '{"read":"list_refunds","was":"unknown"}', NULL, now())`); err != nil {
		t.Fatal(err)
	}
	got, err = r.Outcomes(ctx, "t1", []string{"tc-found", "tc-done"})
	if err != nil || got["tc-found"].Status != tooloutcome.Done || !got["tc-found"].Found || got["tc-done"].Found {
		t.Errorf("with status_evidence: %+v %v", got, err)
	}

	// And with connection_held: a send the connection handed to the
	// person reads as held for them, never as refused; a connection's
	// refusal next to it is still one.
	if _, err := pool.Exec(ctx, `
		ALTER TABLE gateway.invocations ADD COLUMN connection_held text NOT NULL DEFAULT '';
		INSERT INTO gateway.invocations (key, tenant_id, state, tool_error, tool_outcome, connection_held, result, updated_at) VALUES
			('tc-handed', 't1', 'forwarded', 'Refused by planque: held.', 'error', 'held_send', NULL, now())`); err != nil {
		t.Fatal(err)
	}
	got, err = r.Outcomes(ctx, "t1", []string{"tc-handed", "tc-conn"})
	if err != nil || got["tc-handed"].Status != tooloutcome.HeldForPerson || got["tc-handed"].Code != "held_send" || got["tc-handed"].RefusedBy != "" ||
		got["tc-conn"].Status != tooloutcome.RefusedByTool || got["tc-conn"].RefusedBy != "connection" {
		t.Errorf("with connection_held: %+v %v", got, err)
	}

	// And with held_end: how the hand ended, once planque said.
	if _, err := pool.Exec(ctx, `
		ALTER TABLE gateway.invocations ADD COLUMN held_end text NOT NULL DEFAULT '';
		UPDATE gateway.invocations SET held_end = 'declined' WHERE key = 'tc-handed'`); err != nil {
		t.Fatal(err)
	}
	got, err = r.Outcomes(ctx, "t1", []string{"tc-handed"})
	if err != nil || got["tc-handed"].Status != tooloutcome.HeldForPerson || got["tc-handed"].Ended != "declined" {
		t.Errorf("with held_end: %+v %v", got, err)
	}
}

// The person answering a held call sees the arguments it will be sent
// with, read from the gateway's record for this tenant only, as
// raw JSON: a large integer keeps every digit. A call
// with no arguments reads as "{}", one with no record is absent.
func TestPostgresReadsAHeldCallsArguments(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	withoutGatewaySchema(t, pool)
	r := tooloutcome.NewPostgres(pool)
	if got, err := r.Arguments(ctx, "t1", []string{"tc-1"}); err != nil || len(got) != 0 {
		t.Fatalf("without the gateway's tables: %v %v", got, err)
	}
	if _, err := pool.Exec(ctx, `
		CREATE SCHEMA gateway;
		CREATE TABLE gateway.invocations (key text PRIMARY KEY, tenant_id text NOT NULL, state text NOT NULL,
			arguments jsonb NOT NULL, updated_at timestamptz NOT NULL);
		INSERT INTO gateway.invocations VALUES
			('tc-held', 't1', 'held', '{"order_id":"70349","account":9007199254740993,"nested":{"n":1.10}}', now()),
			('tc-noargs', 't1', 'held', '{}', now()),
			('tc-other-tenant', 't2', 'held', '{"order_id":"1"}', now())`); err != nil {
		t.Fatal(err)
	}
	got, err := r.Arguments(ctx, "t1", []string{"tc-held", "tc-noargs", "tc-other-tenant", "tc-missing"})
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 2 || string(got["tc-noargs"]) != "{}" {
		t.Fatalf("arguments: %q", got)
	}
	var held map[string]json.RawMessage
	if err := json.Unmarshal(got["tc-held"], &held); err != nil {
		t.Fatal(err)
	}
	if string(held["account"]) != "9007199254740993" || string(held["order_id"]) != `"70349"` || string(held["nested"]) != `{"n": 1.10}` {
		t.Errorf("held arguments: %q", held)
	}
}

// What a held call's connection fixes is read as KIFF bound it when it was
// asked, for this tenant only, with its numbers as written. A call asked
// without a value that its tool fixes now says so; one of a tool that fixes
// none, or that has no binding, says nothing.
func TestPostgresReadsWhatAHeldCallsConnectionFixes(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	withoutGatewaySchema(t, pool)
	if err := permit.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	clear := func() {
		if _, err := pool.Exec(context.Background(), `DELETE FROM cloud_meta.permit_bindings WHERE op LIKE 'tc-fix-%'`); err != nil {
			t.Error(err)
		}
	}
	clear()
	t.Cleanup(clear)
	r := tooloutcome.NewPostgres(pool)
	if _, err := pool.Exec(ctx, `INSERT INTO cloud_meta.permit_bindings (tenant_id, op, tool, args_sha256, audience, pins, created_at) VALUES
		('t1', 'tc-fix-held', 'coupon', 'a', 'x', '[{"path":"account","value":"acct_1"},{"path":"p.percent_off","value":0.50,"fixed":true}]', now()),
		('t1', 'tc-fix-late', 'coupon', 'a', 'x', '', now()),
		('t1', 'tc-fix-none', 'plain', 'a', 'x', '[{"path":"account","value":"acct_1"}]', now()),
		('t2', 'tc-fix-other', 'coupon', 'a', 'x', '[{"path":"p.percent_off","value":50,"fixed":true}]', now())`); err != nil {
		t.Fatal(err)
	}
	ids := []string{"tc-fix-held", "tc-fix-late", "tc-fix-none", "tc-fix-other", "tc-fix-unbound"}
	if got, err := r.Fixed(ctx, "t1", ids); err != nil || len(got) != 1 {
		t.Fatalf("without the gateway's tables: %v %v", got, err)
	}
	if _, err := pool.Exec(ctx, `
		CREATE SCHEMA gateway;
		CREATE TABLE gateway.invocations (key text PRIMARY KEY, tenant_id text NOT NULL, tool text NOT NULL);
		CREATE TABLE gateway.tools (tenant_id text NOT NULL, name text NOT NULL, vendor_pins jsonb);
		INSERT INTO gateway.invocations VALUES ('tc-fix-held', 't1', 'coupon'), ('tc-fix-late', 't1', 'coupon'), ('tc-fix-none', 't1', 'plain');
		INSERT INTO gateway.tools VALUES ('t1', 'coupon', '[{"path":"account","value":"acct_1"},{"path":"p.percent_off","value":50,"fixed":true}]'),
			('t1', 'plain', '[{"path":"account","value":"acct_1"}]')`); err != nil {
		t.Fatal(err)
	}
	got, err := r.Fixed(ctx, "t1", ids)
	if err != nil {
		t.Fatal(err)
	}
	held := got["tc-fix-held"]
	if len(got) != 2 || len(held.Pins) != 1 || held.Unsaid || held.Pins[0].Path != "p.percent_off" || held.Pins[0].Value != json.Number("0.50") {
		t.Errorf("held: %+v", got)
	}
	if late := got["tc-fix-late"]; len(late.Pins) != 0 || !late.Unsaid {
		t.Errorf("asked without: %+v", late)
	}
}

// withoutGatewaySchema starts the test with no gateway tables and drops
// what it created: the package's tests share one database.
func withoutGatewaySchema(t *testing.T, pool *pgxpool.Pool) {
	t.Helper()
	drop := func() error {
		_, err := pool.Exec(context.Background(), `DROP SCHEMA IF EXISTS gateway CASCADE`)
		return err
	}
	if err := drop(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = drop() })
}

// The API reads who connected each gateway tool, scoped to the
// tenant. Without the table, or with a gateway older than its created_by
// column, the read fails, so a connector key's writes fail closed.
func TestPostgresReadsToolOwners(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	withoutGatewaySchema(t, pool)
	r := tooloutcome.NewPostgres(pool)
	if _, err := r.ToolOwners(ctx, "t1"); err == nil {
		t.Fatal("read owners without the gateway's tables")
	}
	if _, err := pool.Exec(ctx, `CREATE SCHEMA gateway; CREATE TABLE gateway.tools (tenant_id text NOT NULL, name text NOT NULL)`); err != nil {
		t.Fatal(err)
	}
	if _, err := r.ToolOwners(ctx, "t1"); err == nil {
		t.Fatal("read owners from a gateway older than created_by")
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE gateway.tools ADD COLUMN created_by text NOT NULL DEFAULT '';
		INSERT INTO gateway.tools VALUES ('t1', 'owner_refund', ''), ('t1', 'planque_refund', 'key-c'), ('t2', 'other', 'key-x')`); err != nil {
		t.Fatal(err)
	}
	got, err := r.ToolOwners(ctx, "t1")
	if err != nil || len(got) != 2 || got["owner_refund"] != "" || got["planque_refund"] != "key-c" {
		t.Fatalf("owners: %v %v", got, err)
	}
}

// Each gateway tool's title for people, by its name; tools without one are
// left out.
func TestPostgresReadsToolTitles(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	withoutGatewaySchema(t, pool)
	r := tooloutcome.NewPostgres(pool)
	if _, err := r.ToolTitles(ctx, "t1"); err == nil {
		t.Fatal("read titles without the gateway's tables")
	}
	if _, err := pool.Exec(ctx, `CREATE SCHEMA gateway; CREATE TABLE gateway.tools (tenant_id text NOT NULL, name text NOT NULL, title text NOT NULL DEFAULT '');
		INSERT INTO gateway.tools VALUES ('t1', 'create_refund_k3f9', 'Refund a payment'), ('t1', 'untitled', ''), ('t2', 'other', 'Other')`); err != nil {
		t.Fatal(err)
	}
	got, err := r.ToolTitles(ctx, "t1")
	if err != nil || len(got) != 1 || got["create_refund_k3f9"] != "Refund a payment" {
		t.Fatalf("titles: %v %v", got, err)
	}
}

// The stored floor is read beside the class: a row with none yet (an empty one, or a
// table the gateway hasn't added the column to) floors at its own class, so
// a Card is never let sign below what the gateway would floor.
func TestPostgresReadsTheClassFloor(t *testing.T) {
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, postgresURL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	withoutGatewaySchema(t, pool)
	r := tooloutcome.NewPostgres(pool)
	if _, err := pool.Exec(ctx, `CREATE SCHEMA gateway; CREATE TABLE gateway.tools (tenant_id text NOT NULL, name text NOT NULL,
			class text NOT NULL DEFAULT '', class_opens jsonb, class_conditioned boolean NOT NULL DEFAULT false, class_unknown boolean NOT NULL DEFAULT false);
		INSERT INTO gateway.tools (tenant_id, name, class) VALUES ('t1', 'remove', 'delete')`); err != nil {
		t.Fatal(err)
	}
	got, err := r.ToolClasses(ctx, "t1")
	if err != nil || got["remove"].Floor != "delete" {
		t.Fatalf("before the column: %+v %v", got, err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE gateway.tools ADD COLUMN class_floor text NOT NULL DEFAULT '';
		INSERT INTO gateway.tools (tenant_id, name, class, class_floor) VALUES ('t1', 'guessed', 'irreversible', 'write'), ('t2', 'other', 'delete', 'irreversible')`); err != nil {
		t.Fatal(err)
	}
	got, err = r.ToolClasses(ctx, "t1")
	if err != nil || len(got) != 2 || got["remove"].Floor != "delete" || got["guessed"].Floor != "write" {
		t.Fatalf("after: %+v %v", got, err)
	}
	// Whether review knows the tool, and its app: not known and no app until
	// the gateway has added and written them, then as stored.
	if got["remove"].Known || got["remove"].App != "" {
		t.Fatalf("before class_known and app: %+v", got["remove"])
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE gateway.tools ADD COLUMN class_known boolean NOT NULL DEFAULT false, ADD COLUMN app text NOT NULL DEFAULT '';
		INSERT INTO gateway.tools (tenant_id, name, class, class_floor, class_known, app) VALUES ('t1', 'reviewed', 'read', 'read', true, 'stripe')`); err != nil {
		t.Fatal(err)
	}
	got, err = r.ToolClasses(ctx, "t1")
	if err != nil || !got["reviewed"].Known || got["reviewed"].App != "stripe" || got["guessed"].Known || got["guessed"].App != "" {
		t.Fatalf("after class_known and app: %+v %v", got, err)
	}
	// Which calls hand out access: not written (HandsOutRead false) before
	// the column, and where it's NULL or holds a value this API doesn't
	// know; then none, some or every as stored.
	if tc := got["reviewed"]; tc.HandsOut || tc.HandsOutEvery || tc.HandsOutRead {
		t.Fatalf("before class_hands_out: %+v", tc)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE gateway.tools ADD COLUMN class_hands_out text;
		INSERT INTO gateway.tools (tenant_id, name, class, class_hands_out) VALUES
		('t1', 'h_none', 'read', 'none'), ('t1', 'h_some', 'read', 'some'), ('t1', 'h_every', 'irreversible', 'every'), ('t1', 'h_other', 'read', 'true')`); err != nil {
		t.Fatal(err)
	}
	got, err = r.ToolClasses(ctx, "t1")
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string][3]bool{
		"reviewed": {false, false, false}, // NULL
		"h_none":   {false, false, true},
		"h_some":   {true, false, true},
		"h_every":  {true, true, true},
		"h_other":  {false, false, false},
	} {
		tc := got[name]
		if [3]bool{tc.HandsOut, tc.HandsOutEvery, tc.HandsOutRead} != want {
			t.Errorf("%s: HandsOut %v HandsOutEvery %v HandsOutRead %v, want %v", name, tc.HandsOut, tc.HandsOutEvery, tc.HandsOutRead, want)
		}
	}
	// A connection's currency is the calls' only where every call says it: none before the column, and none where one may not.
	if _, err := pool.Exec(ctx, `ALTER TABLE gateway.tools ADD COLUMN amount_unit text NOT NULL DEFAULT '';
		INSERT INTO gateway.tools (tenant_id, name, class, amount_unit) VALUES ('t1', 'pay_unsaid', 'money', 'EUR'), ('t1', 'pay_said', 'money', 'EUR')`); err != nil {
		t.Fatal(err)
	}
	if got, err = r.ToolClasses(ctx, "t1"); err != nil || got["pay_said"].AmountUnit != "" {
		t.Fatalf("before amount_unit_said: %+v %v", got["pay_said"], err)
	}
	if _, err := pool.Exec(ctx, `ALTER TABLE gateway.tools ADD COLUMN amount_unit_said boolean NOT NULL DEFAULT false;
		UPDATE gateway.tools SET amount_unit_said = true WHERE name = 'pay_said'`); err != nil {
		t.Fatal(err)
	}
	if got, err = r.ToolClasses(ctx, "t1"); err != nil || got["pay_said"].AmountUnit != "EUR" || got["pay_unsaid"].AmountUnit != "" {
		t.Fatalf("amount_unit_said: %+v %+v %v", got["pay_said"], got["pay_unsaid"], err)
	}
}

// ForReader leaves out the connection's and the gateway's English for a call
// never sent, one whose answer was lost and one the connection refused or stopped, and
// keeps an app's own refusal and everything else.
func TestForReaderKeepsOnlyAnAppsOwnWords(t *testing.T) {
	for _, c := range []struct {
		o    tooloutcome.Outcome
		kept bool
	}{
		{tooloutcome.Outcome{Status: tooloutcome.NotSent, Message: "x"}, false},
		{tooloutcome.Outcome{Status: tooloutcome.Unknown, Message: "x"}, false},
		{tooloutcome.Outcome{Status: tooloutcome.HeldForPerson, Code: "held_send", Message: "x"}, false},
		{tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, RefusedBy: "connection", Code: "app_closed", Message: "x"}, false},
		{tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, StoppedBy: "connection", Code: "page_changed", Message: "x"}, false},
		{tooloutcome.Outcome{Status: tooloutcome.RefusedByTool, Message: "x"}, true},
		{tooloutcome.Outcome{Status: tooloutcome.Done, Message: "x"}, true},
	} {
		got := c.o.ForReader()
		if (got.Message == "x") != c.kept || got.Status != c.o.Status || got.RefusedBy != c.o.RefusedBy || got.StoppedBy != c.o.StoppedBy || got.Code != c.o.Code {
			t.Errorf("%+v: %+v", c.o, got)
		}
	}
}
