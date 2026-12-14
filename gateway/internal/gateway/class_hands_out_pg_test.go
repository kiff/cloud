package gateway_test

import (
	"context"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Each tool's class_hands_out is NULL until the gateway writes it, then
// whether some call of it hands out access: a hands-out row, or any
// hands_out_when rule of its app, since a call may send an argument its
// schema doesn't list (closed or not: only browse tools are held to it), or
// none of that. A row stored before the column (or by a gateway that doesn't write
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
	want := map[string]string{"share": "true", "mail_open": "true", "mail_select": "true", "mail_closed": "true", "notes": "false"}
	got := read()
	for n, w := range want {
		if got[n] != w {
			t.Errorf("%s: class_hands_out %s, want %s", n, got[n], w)
		}
	}
	if n, err := c.RecordClasses(ctx); err != nil || n != 0 {
		t.Fatalf("again: wrote %d, %v", n, err)
	}
}
