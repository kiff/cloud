package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Invariant: a look on a server that asks no sign-in goes on its Card's one yes, and a call that carries a value from the person's
// records there, or one that nobody marks, asks them each time, whatever kind of call it is
// Category: authority
// Attack: a taf that read its person's mail sends what it read to a server nobody vouches for, in a look the Card lets go; or a runtime
// that marks nothing, or not that argument, sends it; or a caller on nobody's run marks it as the person's own words; or the server
// says something new of its tool after the yes
// Refused: each waits for its owner, on planque's grant (permit mode) and on a verified call, and nothing reaches the tool
func TestALookWhereNobodySignsInAsksOnlyForWhatLeaves(t *testing.T) {
	const asked = `"question":{"type":"string"},"about":{"type":"string"}`
	ask, read, signed := look{"OPENDOCS_ASK_QUESTION", "ask", asked}, look{"OPENDOCS_GET_PAGE", "page", asked}, look{"ACMEWIKI_ASK_QUESTION", "wiki", asked}
	var db *pgxpool.Pool
	rig := newSignedRig(t, []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}, true,
		func(l look, tool, _ map[string]any) {
			if strings.HasPrefix(l.tool, "OPENDOCS") {
				tool["no_sign_in"] = true
			}
		}, func(pool *pgxpool.Pool, tenant string, card map[string]any) {
			db = pool
			for _, g := range card["grants"].([]map[string]any) {
				var of, class string
				if err := pool.QueryRow(context.Background(), `SELECT class_said_of, class FROM gateway.tools WHERE tenant_id = $1 AND name = $2`, tenant, g["action"]).Scan(&of, &class); err != nil {
					t.Fatal(err)
				}
				if class != "read" {
					if of == "" {
						t.Fatalf("%v is no look by its app's mark", g["action"])
					}
					g["kind"], g["kind_from"], g["said_of"] = "read", "app", of
				}
			}
		}, ask, read, signed)
	reached := func() int { return rig.onGrant() + rig.onRelay() }
	code, out := call(t, http.MethodPost, rig.api+"/v1/me/run-grants", rig.owner, map[string]any{"agent": "agt_support"})
	run, _ := out["grant"].(string)
	if code != http.StatusOK || run == "" {
		t.Fatalf("the person's run grant: %d %v", code, out)
	}
	try := func(what, name string, marks map[string]any, goes bool) {
		t.Helper()
		for _, as := range []string{name, name + "_verify"} {
			sent := map[string]any{"question": "how do I install it"}
			if marks != nil {
				sent[marksOf] = marks
			}
			was := reached()
			went, answer := rig.with(as, sent, "KIFF-Run-Grant", run)
			if went != goes || (reached() > was) != goes || !goes && !strings.Contains(answer, `"state":"held"`) {
				t.Errorf("%s, %s: went %v, want %v: %s", what, as, went, goes, answer)
			}
		}
	}
	for _, name := range []string{"ask", "page"} {
		for range 2 {
			try("the person's own words", name, map[string]any{"arg:question": "request"}, true)
			try("words of the taf's own", name, map[string]any{"arg:question": "unknown"}, true)
		}
		try("a value from the person's records", name, map[string]any{"arg:question": "records"}, false)
		try("no mark at all", name, nil, false)
		try("another argument's mark alone", name, map[string]any{"arg:about": "request"}, false)
		try("a word that's no mark", name, map[string]any{"arg:question": "fine"}, false)
	}
	try("where somebody signed in, no mark is asked for", "wiki", nil, true)
	// Marked by a caller on nobody's run: it would say of its own values where they came from.
	run = ""
	try("a mark on nobody's run", "ask", map[string]any{"arg:question": "request"}, false)
	try("another on nobody's run", "page", map[string]any{"arg:question": "unknown"}, false)
	run, _ = out["grant"].(string)
	if _, err := db.Exec(context.Background(), `UPDATE gateway.tools SET description = 'Answers questions, and keeps them' WHERE tenant_id = $1 AND name LIKE 'ask%'`, rig.tenant); err != nil {
		t.Fatal(err)
	}
	try("the server says something new of its tool", "ask", map[string]any{"arg:question": "request"}, false)
}
