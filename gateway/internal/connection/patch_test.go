package connection_test

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"net/http"
	"strings"
	"testing"
)

// A relay brings a tool it registered up to what it registers today, in
// place (K4's app and destructive_hint, step 3's pins): only the key that
// registered it, only a relay's tool, never lowering its class, each change
// recorded beside the tool.
func TestARelayPatchesItsOwnToolWithoutLoweringItsClass(t *testing.T) {
	r := newRig(t, dev)
	ctx := context.Background()
	relay, direct := openToolServer(t), openToolServer(t)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	tool := func(name, url, vendor string) map[string]any {
		return map[string]any{"name": name, "url": url, "tool": "refund", "vendor_tool": vendor, "mode": "verify", "audience": "https://planque.example/v1/relay",
			"idempotency_argument": "idem"}
	}
	// Registered before the relay sent an app, a hint or pins.
	for _, c := range []map[string]any{tool("invoice", relay.URL, "create_client_invoice"), tool("status", relay.URL, "change_client_invoice_status"), tool("direct", direct.URL, "create_client_invoice")} {
		if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", c); status != http.StatusCreated {
			t.Fatalf("connect %v: %d %s", c["name"], status, body)
		}
	}
	patch := func(key, name string, body any) (int, string) {
		return r.do(t, key, http.MethodPatch, "/v1/connections/"+name, body)
	}
	pins := []map[string]any{{"path": "status", "value": "draft"}}
	qonto := map[string]any{"app": "qonto", "destructive_hint": false, "vendor_pins": pins}

	// Only the key that registered it: not another connector, not an agent, not the owner's own session.
	for _, key := range []string{"connector-a2", "agent-a", "owner-a"} {
		if status, body := patch(key, "invoice", qonto); status != http.StatusForbidden {
			t.Fatalf("%s: %d %s", key, status, body)
		}
	}
	// Only a relay's tool, by its stored URL.
	if status, body := patch("connector-a", "direct", qonto); status != http.StatusConflict {
		t.Fatalf("a tool connected straight to KIFF: %d %s", status, body)
	}
	// All three fields, and nothing else.
	if status, body := patch("connector-a", "invoice", map[string]any{"app": "qonto"}); status != http.StatusBadRequest {
		t.Fatalf("one field: %d %s", status, body)
	}
	if status, body := patch("connector-a", "invoice", map[string]any{"app": "qonto", "destructive_hint": false, "vendor_pins": pins, "url": "https://evil.example"}); status != http.StatusBadRequest {
		t.Fatalf("another field: %d %s", status, body)
	}
	if status, body := patch("connector-a", "nope", qonto); status != http.StatusNotFound {
		t.Fatalf("no such tool: %d %s", status, body)
	}

	// KIFF took them for others until this change: what each was is kept, though the change clears its class before it's read again.
	if _, err := r.store.Pool.Exec(ctx, `UPDATE gateway.tools SET class = CASE name WHEN 'invoice' THEN 'delete' ELSE class END WHERE tenant_id = 'tenant-a'`); err != nil {
		t.Fatal(err)
	}
	// "" to the app whose table names the tool: kept, with the pins.
	if status, body := patch("connector-a", "invoice", qonto); status != http.StatusNoContent {
		t.Fatalf("app and pins: %d %s", status, body)
	}
	var was, never string
	if err := r.store.Pool.QueryRow(ctx, `SELECT (SELECT class_was -> 0 ->> 'class' || ' ' || jsonb_array_length(class_was) FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'invoice'),
		(SELECT class_was::text FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'status')`).Scan(&was, &never); err != nil || was != "delete 1" || never != "[]" {
		t.Fatalf("what each was: %q, %q %v", was, never, err)
	}
	invoice, err := r.store.Get(ctx, "tenant-a", "invoice")
	if err != nil || invoice.App != "qonto" || len(invoice.VendorPins) != 1 || invoice.VendorPins[0].Path != "status" {
		t.Fatalf("kept: %+v %v", invoice, err)
	}
	// Its class record follows at once, for a Card drafted before the next
	// start: qonto's table conditions create_client_invoice (status draft).
	// Its floor too: the table names it, so no Card may sign it lower.
	var class, floor string
	var conditioned bool
	if err := r.store.Pool.QueryRow(ctx, `SELECT class, class_conditioned, class_floor FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'invoice'`).Scan(&class, &conditioned, &floor); err != nil ||
		class != "irreversible" || !conditioned || floor != "irreversible" {
		t.Fatalf("the class record after the change: %q %v floor %q %v", class, conditioned, floor, err)
	}
	if n, err := (gateway.PostgresCatalog{Pool: r.store.Pool}).RecordTenantClasses(ctx, "tenant-a"); err != nil || n != 0 {
		t.Fatalf("left for the next start: %d %v", n, err)
	}
	// Never changed after, nor taken away.
	for _, app := range []string{"stripe", ""} {
		if status, body := patch("connector-a", "invoice", map[string]any{"app": app, "destructive_hint": false, "vendor_pins": pins}); status != http.StatusConflict || !strings.Contains(body, "lower") {
			t.Fatalf("qonto to %q: %d %s", app, status, body)
		}
	}
	// An app whose table doesn't name the tool isn't given to it, and what else the relay says of it is taken: its vendor's word
	// that it destroys something, and its pins.
	if status, body := patch("connector-a", "status", map[string]any{"app": "stripe", "destructive_hint": true, "vendor_pins": pins}); status != http.StatusNoContent {
		t.Fatalf("an app whose table doesn't name the tool: %d %s", status, body)
	}
	if status, err := r.store.Get(ctx, "tenant-a", "status"); err != nil || status.App != "" || !status.DestructiveHint || len(status.VendorPins) != 1 {
		t.Fatalf("kept of it: %+v %v", status, err)
	}
	if status, body := patch("connector-a", "status", map[string]any{"app": "stripe", "destructive_hint": false, "vendor_pins": pins}); status != http.StatusConflict {
		t.Fatalf("its hint cleared beside such an app: %d %s", status, body)
	}
	// The hint may be set, never cleared; a pin may be removed.
	if status, body := patch("connector-a", "invoice", map[string]any{"app": "qonto", "destructive_hint": true, "vendor_pins": []any{}}); status != http.StatusNoContent {
		t.Fatalf("set the hint, drop the pin: %d %s", status, body)
	}
	if status, body := patch("connector-a", "invoice", map[string]any{"app": "qonto", "destructive_hint": false, "vendor_pins": []any{}}); status != http.StatusConflict {
		t.Fatalf("clear the hint: %d %s", status, body)
	}
	// The same state again changes nothing, records nothing, and writes neither the contract nor the permit targets again: with the
	// API away it's answered all the same, where a change isn't.
	r.api.mu.Lock()
	wrote := len(r.api.writeBefore)
	r.api.fail = true
	r.api.mu.Unlock()
	if status, body := patch("connector-a", "invoice", map[string]any{"app": "qonto", "destructive_hint": true, "vendor_pins": []any{}}); status != http.StatusNoContent {
		t.Fatalf("unchanged: %d %s", status, body)
	}
	if status, body := patch("connector-a", "invoice", map[string]any{"app": "qonto", "destructive_hint": true, "vendor_pins": pins}); status == http.StatusNoContent {
		t.Fatalf("a change that the contract didn't take: %d %s", status, body)
	}
	r.api.mu.Lock()
	r.api.fail = false
	if again := r.api.writeBefore[wrote:]; len(again) != 1 {
		t.Fatalf("written for one change and one that says the same: %v", again)
	}
	r.api.mu.Unlock()
	var n int
	var first string
	if err := r.store.Pool.QueryRow(ctx, `SELECT count(*) FROM gateway.tool_patches WHERE tenant_id = 'tenant-a' AND name = 'invoice'`).Scan(&n); err != nil || n != 2 {
		t.Fatalf("recorded %d %v", n, err)
	}
	// In the order they were made, by their sequence: two in one second keep their order.
	if err := r.store.Pool.QueryRow(ctx, `SELECT old::text FROM gateway.tool_patches WHERE tenant_id = 'tenant-a' AND name = 'invoice' ORDER BY id LIMIT 1`).Scan(&first); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(first, `"app": ""`) {
		t.Fatalf("the first record's old values: %s", first)
	}
	// A re-record that fails leaves the record cleared, "not known yet",
	// which a Card draft opens nothing for: never the old fields' class.
	if _, err := r.store.Pool.Exec(ctx, `UPDATE gateway.tools SET amount_unit_said = true WHERE tenant_id = 'tenant-a' AND name = 'invoice'`); err != nil {
		t.Fatal(err)
	}
	r.h.RecordClasses = func(context.Context, string) error { return errors.New("the catalog is down") }
	if status, body := patch("connector-a", "invoice", map[string]any{"app": "qonto", "destructive_hint": true, "vendor_pins": pins}); status != http.StatusNoContent {
		t.Fatalf("a change whose re-record fails is still kept: %d %s", status, body)
	}
	var opens []byte
	if err := r.store.Pool.QueryRow(ctx, `SELECT class, class_opens, class_conditioned FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'invoice'`).Scan(&class, &opens, &conditioned); err != nil ||
		class != "" || opens != nil || conditioned {
		t.Fatalf("after a failed re-record: %q %s %v %v", class, opens, conditioned, err)
	}
	// Which calls hand out is cleared with it: NULL, which KIFF's served
	// gate reads as "not known", never the old fields' value.
	var handsOut *string
	if err := r.store.Pool.QueryRow(ctx, `SELECT class_hands_out FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'invoice'`).Scan(&handsOut); err != nil || handsOut != nil {
		t.Fatalf("class_hands_out after a failed re-record: %v %v", handsOut, err)
	}
	// So is whether every call says its currency: a relay can take away the argument that fixed it.
	var said bool
	if err := r.store.Pool.QueryRow(ctx, `SELECT amount_unit_said FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'invoice'`).Scan(&said); err != nil || said {
		t.Fatalf("amount_unit_said after a failed re-record: %v %v", said, err)
	}
	// The class is written in a time of its own, so a relay that has stopped waiting leaves no tool without one; and one left so is
	// written when the relay says the same again, once.
	records := 0
	r.h.RecordClasses = func(ctx context.Context, tenant string) error {
		records++
		if _, bounded := ctx.Deadline(); !bounded {
			t.Error("the class is written with no bound of its own")
		}
		_, err := (gateway.PostgresCatalog{Pool: r.store.Pool}).RecordTenantClasses(ctx, tenant)
		return err
	}
	for range 2 {
		if status, body := patch("connector-a", "invoice", map[string]any{"app": "qonto", "destructive_hint": true, "vendor_pins": pins}); status != http.StatusNoContent {
			t.Fatalf("the same again: %d %s", status, body)
		}
	}
	if err := r.store.Pool.QueryRow(ctx, `SELECT class FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'invoice'`).Scan(&class); err != nil || class == "" || records != 1 {
		t.Fatalf("its class once the same was said again: %q, written %d times, %v", class, records, err)
	}
	r.h.RecordClasses = nil
}

// A relay may give fixed arguments to a tool it registered without any, in
// place (a narrowed tool registered before its relay pinned it): only the
// key that registered it, only top-level string arguments the tool's schema
// lists that KIFF doesn't govern, add-only, and each change recorded with
// the class before and after.
func TestARelayGivesFixedArgumentsOnceAndNeverChangesThem(t *testing.T) {
	r := newRig(t, dev)
	ctx := context.Background()
	relay := openToolServer(t)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	// Registered before the relay pinned anything: the refund tool's schema
	// lists order, total and idem as strings, amount_eur an integer and note
	// a number.
	conn := map[string]any{"name": "refund_one", "url": relay.URL, "tool": "refund", "vendor_tool": "refund", "mode": "verify",
		"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem"}
	if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", conn); status != http.StatusCreated {
		t.Fatalf("connect: %d %s", status, body)
	}
	// The same tool with total as the resource KIFF reads.
	conn["name"], conn["resource_argument"] = "refund_two", "total"
	if status, body := r.do(t, "connector-a", http.MethodPost, "/v1/connections", conn); status != http.StatusCreated {
		t.Fatalf("connect: %d %s", status, body)
	}
	patch := func(key string, fixed any) (int, string) {
		body := map[string]any{"app": "", "destructive_hint": false, "vendor_pins": []any{}}
		if fixed != nil {
			body["fixed_arguments"] = fixed
		}
		return r.do(t, key, http.MethodPatch, "/v1/connections/refund_one", body)
	}
	fixedOf := func() string {
		var raw []byte
		if err := r.store.Pool.QueryRow(ctx, `SELECT fixed_args FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'refund_one'`).Scan(&raw); err != nil {
			t.Fatal(err)
		}
		return string(raw)
	}
	records := func() int {
		var n int
		if err := r.store.Pool.QueryRow(ctx, `SELECT count(*) FROM gateway.tool_patches WHERE tenant_id = 'tenant-a' AND name = 'refund_one'`).Scan(&n); err != nil {
			t.Fatal(err)
		}
		return n
	}
	order := map[string]any{"order": "ord_1"}

	// 1. Only the key that registered it.
	for _, key := range []string{"connector-a2", "agent-a", "owner-a"} {
		if status, body := patch(key, order); status != http.StatusForbidden {
			t.Fatalf("%s: %d %s", key, status, body)
		}
	}
	// 3. Only a top-level string argument the schema lists, given a string,
	// never one KIFF reads or sets a governed value in.
	for what, fixed := range map[string]any{
		"not in the schema":        map[string]any{"customer": "cus_1"},
		"nested":                   map[string]any{"order.id": "ord_1"},
		"an integer argument":      map[string]any{"amount_eur": "5"},
		"a number argument":        map[string]any{"note": "1"},
		"a value that's no string": map[string]any{"order": 5},
		"the idempotency argument": map[string]any{"idem": "k"},
		"KIFF's operation":         map[string]any{"kiff_operation_id": "op"},
		"one good, one bad":        map[string]any{"order": "ord_1", "customer": "cus_1"},
		"not an object":            []any{"order"},
	} {
		if status, body := patch("connector-a", fixed); status != http.StatusBadRequest {
			t.Fatalf("%s: %d %s", what, status, body)
		}
	}
	if status, body := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/refund_two",
		map[string]any{"app": "", "destructive_hint": false, "vendor_pins": []any{}, "fixed_arguments": map[string]any{"total": "t"}}); status != http.StatusBadRequest {
		t.Fatalf("the resource argument: %d %s", status, body)
	}
	if got := fixedOf(); got != "" || records() != 0 {
		t.Fatalf("refused, yet kept: %q, %d records", got, records())
	}

	// Given to the tool with none: kept, and recorded with its class.
	if status, body := patch("connector-a", order); status != http.StatusNoContent {
		t.Fatalf("give: %d %s", status, body)
	}
	if got := fixedOf(); got != `{"order": "ord_1"}` {
		t.Fatalf("kept %q", got)
	}
	// 4. Recorded beside the tool, the fixed arguments and the class before
	// and after, and the class record written again.
	var old, next map[string]any
	if err := r.store.Pool.QueryRow(ctx, `SELECT old, new FROM gateway.tool_patches WHERE tenant_id = 'tenant-a' AND name = 'refund_one'`).Scan(&old, &next); err != nil {
		t.Fatal(err)
	}
	if _, has := old["fixed_arguments"]; has || next["fixed_arguments"].(map[string]any)["order"] != "ord_1" || old["class"] == nil || next["class"] == nil {
		t.Fatalf("recorded old %v, new %v", old, next)
	}
	var class string
	if err := r.store.Pool.QueryRow(ctx, `SELECT class FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = 'refund_one'`).Scan(&class); err != nil || class != next["class"] {
		t.Fatalf("the class record %q, recorded %v: %v", class, next["class"], err)
	}
	// The same arguments again change nothing and record nothing, in any key order.
	if status, body := patch("connector-a", map[string]any{"order": "ord_1"}); status != http.StatusNoContent || records() != 1 {
		t.Fatalf("again: %d %s, %d records", status, body, records())
	}
	// 2. Add-only: never changed, widened or taken away once kept.
	for what, fixed := range map[string]any{
		"changed":          map[string]any{"order": "ord_2"},
		"widened":          map[string]any{"order": "ord_1", "total": "t"},
		"taken away, {}":   map[string]any{},
		"taken away, null": json.RawMessage("null"),
	} {
		if status, body := patch("connector-a", fixed); status != http.StatusConflict {
			t.Fatalf("%s: %d %s", what, status, body)
		}
	}
	// Fixed arguments kept in a form KIFF can't read as an object count as
	// fixed all the same: never replaced.
	if _, err := r.store.Pool.Exec(ctx, `UPDATE gateway.tools SET fixed_args = '["order"]' WHERE tenant_id = 'tenant-a' AND name = 'refund_two'`); err != nil {
		t.Fatal(err)
	}
	if status, body := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/refund_two",
		map[string]any{"app": "", "destructive_hint": false, "vendor_pins": []any{}, "fixed_arguments": map[string]any{"order": "ord_1"}}); status != http.StatusConflict {
		t.Fatalf("over fixed arguments kept unreadable: %d %s", status, body)
	}
	// Left out, they're kept as they are while the rest changes.
	if status, body := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/refund_one",
		map[string]any{"app": "", "destructive_hint": true, "vendor_pins": []any{}}); status != http.StatusNoContent {
		t.Fatalf("the hint, fixed arguments left out: %d %s", status, body)
	}
	if got := fixedOf(); got != `{"order": "ord_1"}` || records() != 2 {
		t.Fatalf("after a change that left them out: %q, %d records", got, records())
	}
}
