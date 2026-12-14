package gateway_test

import (
	"context"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Each tool's class_hands_out is NULL until the gateway writes it, then
// which calls of it hand out access: every call of a hands-out row; some
// where any hands_out_when rule of its app can make a call hand out, since a
// call may send an argument its schema doesn't list (closed or not: only
// browse tools are held to it); none otherwise. Written again over NULL and
// over a stale value, even where every other class field is unchanged. A row stored before the column (or by a gateway that doesn't write
// it) stays NULL, which KIFF's served gate reads as "not known".
func TestRecordClassesWritesWhetherAToolMayHandOut(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	if _, err := r.pool.Exec(ctx, `DELETE FROM gateway.tools WHERE tenant_id = 'tenant-h';
		INSERT INTO gateway.tools (tenant_id, name, input_schema, upstream_url, upstream_tool, app, vendor_tool) VALUES
		('tenant-h', 'share', '{}', 'http://t/mcp', 'SALESFORCE_CREATE_FILE_SHARE_LINK', 'salesforce', 'SALESFORCE_CREATE_FILE_SHARE_LINK'),
		('tenant-h', 'mail_open', '{"type":"object","properties":{"message_id":{"type":"string"}}}', 'http://t/mcp', 'OUTLOOK_GET_MESSAGE', 'outlook', 'OUTLOOK_GET_MESSAGE'),
		('tenant-h', 'mail_select', '{"type":"object","properties":{"select":{"type":"string"}},"additionalProperties":false}', 'http://t/mcp', 'OUTLOOK_GET_MESSAGE', 'outlook', 'OUTLOOK_GET_MESSAGE'),
		('tenant-h', 'mail_closed', '{"type":"object","properties":{"message_id":{"type":"string"}},"additionalProperties":false}', 'http://t/mcp', 'OUTLOOK_GET_MESSAGE', 'outlook', 'OUTLOOK_GET_MESSAGE'),
		('tenant-h', 'notes', '{}', 'http://t/mcp', 'update_note', '', '')`); err != nil {
		t.Fatal(err)
	}
	read := func() map[string]string {
		t.Helper()
		got := map[string]string{}
		rows, err := r.pool.Query(ctx, `SELECT name, COALESCE(class_hands_out::text, 'null') FROM gateway.tools WHERE tenant_id = 'tenant-h'`)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		for rows.Next() {
			var n, h string
			if err := rows.Scan(&n, &h); err != nil {
				t.Fatal(err)
			}
			got[n] = h
		}
		return got
	}
	for n, h := range read() {
		if h != "null" {
			t.Fatalf("%s stored before any record: %s, want null", n, h)
		}
	}
	c := gateway.PostgresCatalog{Pool: r.pool}
	if _, err := c.RecordClasses(ctx); err != nil {
		t.Fatal(err)
	}
	want := map[string]string{"share": "every", "mail_open": "some", "mail_select": "some", "mail_closed": "some", "notes": "none"}
	got := read()
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s: class_hands_out %s, want %s", n, got[n], w)
		}
	}
	if n, err := c.RecordClasses(ctx); err != nil || n != 0 {
		t.Fatalf("again: wrote %d, %v", n, err)
	}
	// A row whose other class fields are already as recorded (one stored
	// before the column, or a relay's change cleared only it) is written
	// again, and so is a stale value.
	if _, err := r.pool.Exec(ctx, `UPDATE gateway.tools SET class_hands_out = NULL WHERE tenant_id = 'tenant-h' AND name = 'share';
		UPDATE gateway.tools SET class_hands_out = 'none' WHERE tenant_id = 'tenant-h' AND name = 'mail_open'`); err != nil {
		t.Fatal(err)
	}
	if n, err := c.RecordTenantClasses(ctx, "tenant-h"); err != nil || n != 2 {
		t.Fatalf("over NULL and a stale value: wrote %d, %v", n, err)
	}
	if got := read(); got["share"] != "every" || got["mail_open"] != "some" {
		t.Fatalf("written again: %v", got)
	}
	// Only none, some or every is stored.
	if _, err := r.pool.Exec(ctx, `UPDATE gateway.tools SET class_hands_out = 'true' WHERE tenant_id = 'tenant-h' AND name = 'share'`); err == nil {
		t.Fatal("class_hands_out took 'true'")
	}
}
