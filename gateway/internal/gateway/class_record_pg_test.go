package gateway_test

import (
	"context"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// The gateway's start writes each tool's class to the rows connected before
// it, and leaves rows that already say it.
func TestRecordClassesWritesEachToolsClass(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.pool.Exec(ctx, `DELETE FROM gateway.tools WHERE tenant_id = 'tenant-c';
		INSERT INTO gateway.tools (tenant_id, name, input_schema, upstream_url, upstream_tool, app, vendor_tool) VALUES
		('tenant-c', 'status', '{}', 'http://t/mcp', 'change_client_invoice_status', 'qonto', 'change_client_invoice_status'),
		('tenant-c', 'notes', '{}', 'http://t/mcp', 'update_note', '', ''),
		('tenant-c', 'invoice', '{}', 'http://t/mcp', 'create_client_invoice', 'qonto', 'create_client_invoice'),
		('tenant-c', 'execute', '{}', 'http://t/mcp', 'execute_order', '', '')`); err != nil {
		t.Fatal(err)
	}
	c := gateway.PostgresCatalog{Pool: r.pool}
	if _, err := c.RecordClasses(ctx); err != nil {
		t.Fatal(err)
	}
	got := map[string][5]string{}
	rows, err := r.pool.Query(ctx, `SELECT name, class, COALESCE(class_opens::text, ''), class_conditioned::text, class_unknown::text, class_floor FROM gateway.tools WHERE tenant_id = 'tenant-c'`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var n, cl, op, cond, unknown, floor string
		if err := rows.Scan(&n, &cl, &op, &cond, &unknown, &floor); err != nil {
			t.Fatal(err)
		}
		got[n] = [5]string{cl, op, cond, unknown, floor}
	}
	// execute_order: irreversible by "unknown is closed" alone, on no reviewed
	// route, so a draft opens nothing for it (class_unknown). update_note: a
	// write no review proves, irreversible (unproved), which a draft opens for
	// its owner to sign once: not unknown. The floor: a Card may sign update_note
	// one step down, as a write, since only its name says what it does; the
	// others keep their class (a table row, or unknown).
	if got["status"] != [5]string{"irreversible", `[{"value": "finalize", "argument": "operation", "category": "send_invoices"}]`, "false", "false", "irreversible"} || got["notes"] != [5]string{"irreversible", "", "false", "false", "write"} ||
		got["invoice"] != [5]string{"irreversible", "", "true", "false", "irreversible"} || got["execute"] != [5]string{"irreversible", "", "false", "true", "irreversible"} {
		t.Fatalf("recorded %v", got)
	}
	n, err := c.RecordClasses(ctx)
	if err != nil || n != 0 {
		t.Fatalf("again: wrote %d, %v", n, err)
	}
}
