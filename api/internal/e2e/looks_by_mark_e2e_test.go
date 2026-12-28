package e2e

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Invariant: a look on an app KIFF has never read goes by itself once a Card that its owner signed names it by its app's own mark
// Category: authority
// Attack: that name lets go a look the Card doesn't name, one on a Card signed before, a call that carries a sum, or the same tool once
// it takes something new or its app takes the mark away
// Refused: each of those waits for its owner, on planque's grant (permit mode) and on a verified call, and nothing reaches the tool
func TestALookOnAnyAppGoesOnceItsCardNamesIt(t *testing.T) {
	const top = `"top":{"type":"string"}`
	books, rooms, before := look{"ACMENOTES_LIST_USER_NOTEBOOKS", "books", top}, look{"STUDIOTIME_PEEK_ROOMS", "rooms", top}, look{"ACMENOTES_LIST_TEAM_PAGES", "pages", top}
	var db *pgxpool.Pool
	rig := newSignedRig(t, []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}, true,
		func(look, map[string]any, map[string]any) {}, func(pool *pgxpool.Pool, tenant string, card map[string]any) {
			db = pool
			for _, g := range card["grants"].([]map[string]any) {
				if action, _, _ := strings.Cut(g["action"].(string), "_"); action == before.action {
					g["opens"] = []map[string]any{{"class": "irreversible"}} // as KIFF drafted it until now
					continue
				}
				var of string
				if err := pool.QueryRow(context.Background(), `SELECT class_said_of FROM gateway.tools WHERE tenant_id = $1 AND name = $2 AND class_floor = 'read'`, tenant, g["action"]).Scan(&of); err != nil || of == "" {
					t.Fatalf("%v is no look by its app's mark: %q %v", g["action"], of, err)
				}
				g["kind"], g["kind_from"], g["said_of"] = "read", "app", of
			}
		}, books, rooms, before)
	reached := func() int { return rig.onGrant() + rig.onRelay() }
	try := func(what, name string, args map[string]any, goes bool) {
		t.Helper()
		for _, as := range []string{name, name + "_verify"} {
			sent := map[string]any{}
			for k, v := range args {
				sent[k] = v
			}
			was := reached()
			went, answer := rig.call(as, sent)
			if went != goes || (reached() > was) != goes || !goes && !strings.Contains(answer, `"state":"held"`) {
				t.Errorf("%s, %s: went %v, want %v: %s", what, as, went, goes, answer)
			}
		}
	}
	for range 2 {
		try("named, with a noun in its name", "books", map[string]any{"top": "5"}, true)
		try("named, by a verb nobody knows", "rooms", map[string]any{"top": "5"}, true)
	}
	try("on a Card signed before", "pages", map[string]any{"top": "5"}, false)
	try("a sum in the call", "books", map[string]any{"top": "€50"}, false)
	try("a sum, by a verb nobody knows", "rooms", map[string]any{"top": "€50"}, false)
	for what, change := range map[string]string{
		"books": `UPDATE gateway.tools SET input_schema = jsonb_set(input_schema::jsonb, '{properties,share}', '{"type":"boolean"}') WHERE tenant_id = $1 AND name LIKE $2`,
		"rooms": `UPDATE gateway.tools SET read_only = false WHERE tenant_id = $1 AND name LIKE $2`,
	} {
		if _, err := db.Exec(context.Background(), change, rig.tenant, what+"%"); err != nil {
			t.Fatal(err)
		}
		try("changed after the yes", what, map[string]any{"top": "5"}, false)
	}
}
