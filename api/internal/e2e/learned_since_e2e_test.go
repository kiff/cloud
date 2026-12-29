package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Invariant: a tool that KIFF knows better since its Card was signed asks on that Card, once for each call, and one that KIFF knew when
// it was signed stays closed
// Category: authority
// Attack: the call runs within the Card's count, one yes lets the next go, or the agent says itself what its tool was
// Refused: each is held or refused, on planque's grant (permit mode) and on a verified call to the relay, and reaches no tool
func TestAToolKnownBetterSinceItsCardAsks(t *testing.T) {
	const id = `"idCard":{"type":"string"}`
	const del = "TRELLO_DELETE_CARDS_BY_ID_CARD"
	rig := newSignedRig(t, []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}, false,
		func(_ look, _, grant map[string]any) { grant["opens"] = []map[string]any{{"class": "irreversible"}} },
		func(*pgxpool.Pool, string, map[string]any) {}, look{del, "since", id}, look{del, "known", id})
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, rig.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// As the gateway keeps it: one was something else until now, the other until long before the Card.
	if _, err := pool.Exec(ctx, `UPDATE gateway.tools SET class_was = jsonb_build_array(jsonb_build_object('class', 'irreversible', 'until',
		CASE WHEN name LIKE 'since%' THEN now() ELSE now() - interval '30 days' END)) WHERE tenant_id = $1`, rig.tenant); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"since", "since_verify"} {
		for range 2 {
			if sent, answer := rig.call(name, map[string]any{"idCard": "1"}); sent || strings.Contains(answer, "mandate_category_closed") || !strings.Contains(answer, "exception_id") {
				t.Errorf("%s should wait for its owner: %v %s", name, sent, answer)
			}
		}
	}
	for _, name := range []string{"known", "known_verify"} {
		if sent, answer := rig.call(name, map[string]any{"idCard": "1"}); sent || !strings.Contains(answer, "mandate_category_closed") {
			t.Errorf("%s was closed when it was signed: %v %s", name, sent, answer)
		}
	}
	if rig.onGrant() != 0 || rig.onRelay() != 0 {
		t.Fatalf("a call reached its tool: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
	// Whoever is asked reads what KIFF has learned.
	code, out := call(t, http.MethodGet, rig.api+"/v1/me/card-exceptions", rig.owner, nil)
	holds, _ := out["exceptions"].([]any)
	if code != http.StatusOK || len(holds) == 0 {
		t.Fatalf("what waits: %d %v", code, out)
	}
	for _, h := range holds {
		if said, _ := h.(map[string]any)["reason_text"].(string); !strings.HasPrefix(said, "This deletes something.") {
			t.Errorf("it's asked as %q", said)
		}
	}
}
