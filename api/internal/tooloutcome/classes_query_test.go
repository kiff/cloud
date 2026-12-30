package tooloutcome

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/kiff/cloud/api/internal/testdb"
)

// Each tool's row, its whole schema in it, is made JSON once for all the fields read from it. Made for each field, it was most of
// the time of a Card's words on an account with many tools. The planner may write a subquery back into each place that reads it,
// so it's the plan that's asked, and not our own text alone.
func TestAToolsRowIsMadeJSONOnce(t *testing.T) {
	if n := strings.Count(classesQuery, "to_jsonb("); n != 1 {
		t.Fatalf("the query makes a row JSON %d times", n)
	}
	url := testdb.URL(t)
	if url == "" {
		t.Skip("KIFF_TEST_POSTGRES_URL not set; skipping the plan")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = conn.Close(ctx) }()
	tx, err := conn.Begin(ctx)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DROP SCHEMA IF EXISTS gateway CASCADE; CREATE SCHEMA gateway; CREATE TABLE gateway.tools (tenant_id text NOT NULL, name text NOT NULL,
		input_schema jsonb, class text NOT NULL DEFAULT '', class_opens jsonb, class_conditioned boolean NOT NULL DEFAULT false, class_unknown boolean NOT NULL DEFAULT false)`); err != nil {
		t.Fatal(err)
	}
	rows, err := tx.Query(ctx, "EXPLAIN (VERBOSE, COSTS OFF) "+strings.ReplaceAll(classesQuery, "$1", "'t1'"))
	if err != nil {
		t.Fatal(err)
	}
	lines, err := pgx.CollectRows(rows, pgx.RowTo[string])
	if err != nil {
		t.Fatal(err)
	}
	// A field read from what was made once stands as (to_jsonb(t.*)) in the plan, and one that makes it again as to_jsonb(t.*).
	plan := strings.Join(lines, "\n")
	if n := strings.Count(plan, "to_jsonb(t.*)") - strings.Count(plan, "(to_jsonb(t.*))"); n != 1 {
		t.Fatalf("the plan makes a row JSON %d times:\n%s", n, plan)
	}
}
