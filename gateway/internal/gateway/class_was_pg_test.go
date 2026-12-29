package gateway_test

import (
	"context"
	"testing"
	"time"

	"github.com/kiff/cloud/contract"
	"github.com/kiff/cloud/gateway/internal/gateway"
)

// Invariant: each class a tool had is kept with when it had it, once, and a class that comes back as it was is no change
// Category: truth
// Attack: the gateway starts again, a change of the connection clears the class and it's written back, or a tool changes more often
// than is kept: a day is then told as one on which KIFF took the tool for something else
// Refused: nothing is added but a change, in order, and the oldest goes first
func TestEachClassAToolHadIsKept(t *testing.T) {
	r := newRig(t)
	ctx := context.Background()
	exec := func(sql string) {
		t.Helper()
		if _, err := r.pool.Exec(ctx, sql); err != nil {
			t.Fatal(err)
		}
	}
	exec(`DELETE FROM gateway.tools WHERE tenant_id = 'tenant-w';
		INSERT INTO gateway.tools (tenant_id, name, input_schema, upstream_url, upstream_tool, app, vendor_tool, class) VALUES
		('tenant-w', 'gone', '{}', 'http://t/mcp', 'TRELLO_DELETE_CARDS_BY_ID_CARD', 'trello', 'TRELLO_DELETE_CARDS_BY_ID_CARD', 'irreversible'),
		('tenant-w', 'new', '{}', 'http://t/mcp', 'TRELLO_DELETE_CARDS_BY_ID_CARD', 'trello', 'TRELLO_DELETE_CARDS_BY_ID_CARD', '')`)
	c := gateway.PostgresCatalog{Pool: r.pool}
	read := func() (gone, fresh []contract.ClassSpan) {
		t.Helper()
		if _, err := c.RecordTenantClasses(ctx, "tenant-w"); err != nil {
			t.Fatal(err)
		}
		tools, err := c.Tools(ctx, "tenant-w")
		if err != nil || len(tools) != 2 {
			t.Fatalf("%v %v", tools, err)
		}
		return tools[0].ClassWas, tools[1].ClassWas
	}
	was, fresh := read()
	if len(was) != 1 || was[0].Class != contract.ClassIrreversible || !was[0].From.IsZero() || time.Since(was[0].Until) > time.Minute || len(fresh) != 0 {
		t.Fatalf("known better now: %v; known from its first day: %v", was, fresh)
	}
	if again, _ := read(); len(again) != 1 {
		t.Errorf("read again: %v", again)
	}
	exec(`UPDATE gateway.tools SET class_last = COALESCE(NULLIF(class, ''), class_last), class = '' WHERE tenant_id = 'tenant-w'`) // as a change of the connection leaves it
	if back, none := read(); len(back) != 1 || len(none) != 0 {
		t.Errorf("back as it was: %v %v", back, none)
	}
	for range contract.ClassSpansMax + 3 {
		exec(`UPDATE gateway.tools SET class = 'irreversible' WHERE tenant_id = 'tenant-w' AND name = 'gone'`)
		read()
	}
	many, _ := read()
	if len(many) != contract.ClassSpansMax || many[0].From.IsZero() || contract.ReadClassSpans(many) == nil {
		t.Errorf("more than are kept: %d, the first from %v", len(many), many[0].From)
	}
}
