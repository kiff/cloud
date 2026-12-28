package e2e

import (
	"context"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Invariant: an ordinary change on an app KIFF has never read goes by itself, with no number, once its owner said that it only changes
// something and that nobody else sees what it does
// Category: authority
// Attack: that word opens a tool of another verb or another kind of app than the one KIFF tried, a call that carries a sum, one tool more
// than it was said of, or the same tool once it takes something new
// Refused: each of those waits for its owner, on planque's grant (permit mode) and on a verified call, and nothing reaches the tool
func TestAnOrdinaryChangeOnAnyAppGoesOnItsOwnersWord(t *testing.T) {
	const note = `"note":{"type":"string"},"price":{"type":"number"}`
	log, room, kind, none := look{"ACMECRM_LOG_ACTIVITY", "log", note}, look{"STUDIOTIME_BOOK_ROOM", "room", `"room":{"type":"string"}`},
		look{"ACMECRM_ADD_LABEL", "label", note}, look{"STUDIOTIME_START_TIMER", "timer", note}
	var db *pgxpool.Pool
	rig := newSignedRig(t, []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}, false,
		func(look, map[string]any, map[string]any) {}, func(pool *pgxpool.Pool, tenant string, card map[string]any) {
			db = pool
			for _, g := range card["grants"].([]map[string]any) {
				action, _, _ := strings.Cut(g["action"].(string), "_")
				g["opens"] = []map[string]any{{"class": "irreversible"}} // as KIFF drafts a tool it doesn't know: opened, each call asks
				if action == none.action {
					continue
				}
				g["kind"], g["kind_from"] = "write", "person"
				if action == kind.action {
					continue // what it does, and nothing of who sees it
				}
				var of string
				if err := pool.QueryRow(context.Background(), `SELECT class_said_of FROM gateway.tools WHERE tenant_id = $1 AND name = $2`, tenant, g["action"]).Scan(&of); err != nil || of == "" {
					t.Fatalf("%v has no digest to sign: %q %v", g["action"], of, err)
				}
				g["said_of"] = of
			}
			card["kinds_said"] = kindsSaidOf(t, context.Background(), pool, tenant, "card-support", card)
		}, log, room, kind, none)
	reached := func() int { return rig.onGrant() + rig.onRelay() }
	try := func(what, name string, args map[string]any, goes bool) {
		t.Helper()
		for _, as := range []string{name, name + "_verify"} {
			sent := map[string]any{}
			for k, v := range args {
				sent[k] = v
			}
			before := reached()
			went, answer := rig.call(as, sent)
			if went != goes || (reached() > before) != goes || !goes && !strings.Contains(answer, `"state":"held"`) {
				t.Errorf("%s, %s: went %v, want %v: %s", what, as, went, goes, answer)
			}
		}
	}
	for range 2 {
		try("said of it", "log", map[string]any{"note": "rang them"}, true)
		try("said of it, on another app", "room", map[string]any{"room": "2"}, true)
	}
	try("a sum in a field", "log", map[string]any{"note": "rang them", "price": 50}, false)
	try("a sum in words", "log", map[string]any{"note": "€50"}, false)
	try("what it does alone", "label", map[string]any{"note": "vip"}, false)
	try("nothing said", "timer", map[string]any{"note": "work"}, false)
	if _, err := db.Exec(context.Background(), `UPDATE gateway.tools SET input_schema = jsonb_set(input_schema::jsonb, '{properties,public}', '{"type":"boolean"}') WHERE tenant_id = $1 AND name LIKE 'log%'`, rig.tenant); err != nil {
		t.Fatal(err)
	}
	try("the tool takes something new", "log", map[string]any{"note": "rang them"}, false)
	try("the other as it was", "room", map[string]any{"room": "2"}, true)
}
