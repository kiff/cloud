package connection_test

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
)

// The account's connections carry KIFF's class record for each tool as stored at
// connect: its class, the lowest kind a Card may sign for it, and whether no rule
// or reviewed row says what it does. A builder of the account's Cards reads the
// class KIFF holds there, never one it guesses from a tool's name.
func TestTheConnectionListServesEachToolsStoredClass(t *testing.T) {
	r := newRig(t, dev)
	if status, body := r.do(t, "owner-a", http.MethodPost, "/v1/connections", r.refund(toolSecret)); status != http.StatusCreated {
		t.Fatalf("create: %d %s", status, body)
	}
	var stored struct {
		class, floor string
		unknown      bool
	}
	if err := r.store.Pool.QueryRow(context.Background(), `SELECT class, class_floor, class_unknown FROM gateway.tools
		WHERE tenant_id = 'tenant-a' AND name = 'issue_refund'`).Scan(&stored.class, &stored.floor, &stored.unknown); err != nil {
		t.Fatal(err)
	}
	if stored.class != "money" || stored.floor != "money" {
		t.Fatalf("stored %+v: a refund with an amount is money", stored)
	}
	read := func(t *testing.T) map[string]any {
		t.Helper()
		status, body := r.do(t, "owner-a", http.MethodGet, "/v1/connections", nil)
		var out struct{ Connections []map[string]any }
		if status != http.StatusOK || json.Unmarshal([]byte(body), &out) != nil || len(out.Connections) != 1 {
			t.Fatalf("list: %d %s", status, body)
		}
		return out.Connections[0]
	}
	got := read(t)
	if got["class"] != stored.class || got["class_floor"] != stored.floor || got["class_unknown"] != stored.unknown {
		t.Fatalf("served class %v, floor %v, unknown %v; stored %+v", got["class"], got["class_floor"], got["class_unknown"], stored)
	}
	// What's served is the stored record, never one worked out again from the row's other fields: a row whose record
	// was written otherwise (a reviewed table's change, before the backfill) lists as stored.
	if _, err := r.store.Pool.Exec(context.Background(), `UPDATE gateway.tools SET class = 'irreversible', class_floor = 'write', class_unknown = true
		WHERE tenant_id = 'tenant-a' AND name = 'issue_refund'`); err != nil {
		t.Fatal(err)
	}
	if got := read(t); got["class"] != "irreversible" || got["class_floor"] != "write" || got["class_unknown"] != true {
		t.Fatalf("served %v %v %v, want the stored irreversible, write, unknown", got["class"], got["class_floor"], got["class_unknown"])
	}
	// A row stored before the class record was kept has the columns' defaults: no class, no floor, not unknown. It's
	// served unknown, never as a known tool with no floor, so a builder never drafts over it.
	if _, err := r.store.Pool.Exec(context.Background(), `UPDATE gateway.tools SET class = '', class_floor = '', class_unknown = false
		WHERE tenant_id = 'tenant-a' AND name = 'issue_refund'`); err != nil {
		t.Fatal(err)
	}
	if got := read(t); got["class"] != "" || got["class_floor"] != "" || got["class_unknown"] != true {
		t.Fatalf("served %v %v %v, want no class, no floor, unknown", got["class"], got["class_floor"], got["class_unknown"])
	}
}
