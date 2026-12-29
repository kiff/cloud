package e2e

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Invariant: an event in its person's own calendar, with nobody told, goes without asking on a Card signed since KIFF can tell, and asks on
// each signed before; one with a guest asks on both
// Category: authority
// Attack: a booking runs on a Card that said each one asks; or a guest is invited as a plain booking
// Refused: each waits for its owner, on planque's grant (permit mode) and on a verified call to the relay, and reaches no tool
func TestAPlainEventGoesOnlyOnACardSignedSinceKIFFCanTell(t *testing.T) {
	const args = `"summary":{"type":"string"},"start_datetime":{"type":"string"},"attendees":{"type":"array","items":{"type":"string"}},"calendar_id":{"type":"string"},"send_updates":{"type":"string"}`
	const event = "GOOGLECALENDAR_CREATE_EVENT"
	rig := newSignedRig(t, []map[string]any{{"quantity": "count", "limit": 10000, "window": "calendar_day", "origin": "guard"}}, false,
		func(_ look, tool, grant map[string]any) {
			tool["vendor_args"], tool["fixed_arguments"] = true, map[string]any{"calendar_id": "primary", "send_updates": "none"}
			grant["opens"] = []map[string]any{{"class": "irreversible"}}
		},
		func(*pgxpool.Pool, string, map[string]any) {}, look{event, "older", args}, look{event, "newer", args})
	ctx := context.Background()
	pool, err := pgxpool.New(ctx, rig.dbURL)
	if err != nil {
		t.Fatal(err)
	}
	defer pool.Close()
	// As the gateway keeps it: of the one it could tell only after the Card, of the other long before.
	if tag, err := pool.Exec(ctx, `UPDATE gateway.tools SET class_plain_since = CASE WHEN name LIKE 'older%' THEN now() ELSE now() - interval '30 days' END
		WHERE tenant_id = $1 AND class_plain`, rig.tenant); err != nil || tag.RowsAffected() != 4 {
		t.Fatalf("the four are tools whose plain calls KIFF can tell: %v %v", tag, err)
	}
	plain := map[string]any{"summary": "Piano tuning", "start_datetime": "2027-01-06T10:00:00"}
	guest := map[string]any{"summary": "Piano tuning", "start_datetime": "2027-01-06T10:00:00", "attendees": []string{"ana@customer.example"}}
	for _, name := range []string{"older", "older_verify"} {
		if sent, answer := rig.call(name, plain); sent || !strings.Contains(answer, "exception_id") {
			t.Errorf("%s said that each asks: %v %s", name, sent, answer)
		}
	}
	for _, name := range []string{"older", "older_verify", "newer", "newer_verify"} {
		if sent, answer := rig.call(name, guest); sent || !strings.Contains(answer, "exception_id") {
			t.Errorf("a guest on %s: %v %s", name, sent, answer)
		}
	}
	if rig.onGrant() != 0 || rig.onRelay() != 0 {
		t.Fatalf("a call that asks reached its tool: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
	// Each Card's page says so of its own tool: that the others go, or that each asks.
	code, out := call(t, http.MethodGet, rig.api+"/v1/me/mandates", rig.owner, nil)
	cards, _ := out["mandates"].([]any)
	pages := map[string]any{}
	for _, c := range cards {
		grants, _ := c.(map[string]any)["grants"].([]any)
		for _, g := range grants {
			grant, _ := g.(map[string]any)
			if name, _ := grant["action"].(string); name != "" {
				pages[name] = grant["gate_else"]
			}
		}
	}
	if code != http.StatusOK || pages["newer"] != "none" || pages["older"] != nil || len(pages) != 4 {
		t.Errorf("what the pages say of the calls that aren't held: %d %v", code, pages)
	}
	for _, name := range []string{"newer", "newer_verify"} {
		if sent, answer := rig.call(name, plain); !sent {
			t.Errorf("%s: a plain booking asks: %s", name, answer)
		}
	}
	if rig.onGrant() != 1 || rig.onRelay() != 1 {
		t.Errorf("the bookings: grant %d, relay %d, want one each", rig.onGrant(), rig.onRelay())
	}
}
