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

// The class stored when a tool is connected is the class its calls get: a
// platform tool on the platform's own control host is stored as named (a
// write), and the same name on a person's own server marked control is
// stored as irreversible by unknown, as it's called. Drafts read the stored
// class to fill openings, so a mismatch would put a "can't be undone" line
// on every one of Coach's writes.
func TestAControlToolIsStoredWithTheClassItsCallsGet(t *testing.T) {
	pool := testdb.Pool(t)
	ctx := context.Background()
	if err := invocation.ApplySchema(ctx, pool); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `TRUNCATE gateway.tools`); err != nil {
		t.Fatal(err)
	}
	gateway.SetControlHosts([]string{"https://cloud.platform.example"})
	t.Cleanup(func() { gateway.SetControlHosts(nil) })
	store := &connection.Store{Pool: pool, Keys: ring(t, "v1")}
	conns := []connection.Connection{
		{Name: "taf_task", URL: "https://cloud.platform.example/mcp", UpstreamTool: "taf_task", Mode: gateway.ModeVerify, Audience: "https://cloud.platform.example/mcp", Control: true, InputSchema: json.RawMessage(`{"type":"object"}`)},
		{Name: "taf_task_mine", URL: "https://mine.example/mcp", UpstreamTool: "taf_task", Mode: gateway.ModeVerify, Audience: "https://mine.example/mcp", Control: true, InputSchema: json.RawMessage(`{"type":"object"}`)},
	}
	if err := store.Change(ctx, "tenant-c", func(tx *connection.Tx) error {
		for _, c := range conns {
			if err := tx.Insert(ctx, c, ""); err != nil {
				return err
			}
		}
		return nil
	}, func([]gateway.Tool) error { return nil }); err != nil {
		t.Fatal(err)
	}
	tools, err := gateway.PostgresCatalog{Pool: pool}.Tools(ctx, "tenant-c")
	if err != nil {
		t.Fatal(err)
	}
	called := map[string]gateway.Class{}
	for _, tl := range tools {
		called[tl.Name] = tl.Class()
	}
	for name, want := range map[string]gateway.Class{"taf_task": gateway.ClassWrite, "taf_task_mine": gateway.ClassIrreversible} {
		var stored string
		if err := pool.QueryRow(ctx, `SELECT class FROM gateway.tools WHERE tenant_id='tenant-c' AND name=$1`, name).Scan(&stored); err != nil {
			t.Fatal(err)
		}
		if gateway.Class(stored) != want || called[name] != want {
			t.Errorf("%s: stored %q, called %q, want %q", name, stored, called[name], want)
		}
	}
}
