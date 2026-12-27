package connection_test

import (
	"net/http"
	"testing"
)

// Invariant: where a tool's calls go is said by its relay when it's made, as one address, and never after
// Category: authority
// Attack: a tool connected straight to KIFF says that it goes where a reviewed call goes, or a person's own key says it of one at the relay's address; a relay says it of a tool that a signed Card holds already; an address reads two ways
// Refused: no relay, no address; an update that says one isn't taken, and the tool stays as it was; nor is an address with an escape, a query or a step up
func TestWhereACallGoesIsSaidOnceByItsRelay(t *testing.T) {
	r := newRig(t, dev)
	relay, direct := openToolServer(t), openToolServer(t)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	connect := func(name, url, address string) int {
		t.Helper()
		body := map[string]any{"name": name, "url": url, "tool": "refund", "vendor_tool": "PostCustomers", "app": "stripe", "mode": "verify",
			"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem"}
		if address != "" {
			body["calls"] = map[string]any{"method": "POST", "address": address}
		}
		status, _ := r.do(t, "connector-a", http.MethodPost, "/v1/connections", body)
		return status
	}
	kept := func(name, class string, said bool) {
		t.Helper()
		var is string
		var at *string
		if err := r.store.Pool.QueryRow(t.Context(), `SELECT class, calls->>'address' FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = $1`, name).Scan(&is, &at); err != nil {
			t.Fatal(err)
		}
		if is != class || (at != nil) != said {
			t.Errorf("%s: %s, goes to %v; want %s, said %v", name, is, at, class, said)
		}
	}
	const customers = "api.stripe.com/v1/customers"
	for name, c := range map[string]struct {
		url, address, class string
		said                bool
	}{"said": {relay.URL, customers, "write", true}, "unsaid": {relay.URL, "", "irreversible", false}, "direct": {direct.URL, customers, "money", false}} {
		if status := connect(name, c.url, c.address); status != http.StatusCreated {
			t.Fatalf("connect %s: %d", name, status)
		}
		kept(name, c.class, c.said)
	}
	for _, bad := range []string{"api.stripe.com/v1/%63ustomers", customers + "?x=1", "api.stripe.com/v1/../v1/customers", "API.stripe.com/v1/customers"} {
		if status := connect("bad", relay.URL, bad); status != http.StatusBadRequest {
			t.Errorf("%s was taken: %d", bad, status)
		}
	}
	// Pointing a tool at the relay's address isn't being the relay.
	for what, said := range map[string]any{"calls": map[string]any{"method": "POST", "address": customers}, "vendor_pins": []any{map[string]any{"path": "a", "value": "b"}},
		"draft_fixed": map[string]any{"field": "status", "value": "draft"}, "vendor_args": true} {
		body := map[string]any{"name": "owners", "url": relay.URL, "tool": "refund", "vendor_tool": "PostCustomers", "app": "stripe", "mode": "verify",
			"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem", what: said}
		if status, answer := r.do(t, "owner-a", http.MethodPost, "/v1/connections", body); status != http.StatusForbidden {
			t.Errorf("%s from a person's own key: %d %s", what, status, answer)
		}
		var n int
		if err := r.store.Pool.QueryRow(t.Context(), `SELECT count(*) FROM gateway.tools WHERE name = 'owners'`).Scan(&n); err != nil || n != 0 {
			t.Fatalf("%s: %d kept, %v", what, n, err)
		}
	}
	late := map[string]any{"app": "stripe", "destructive_hint": false, "vendor_pins": []any{}, "calls": map[string]any{"method": "POST", "address": customers}}
	if status, _ := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/unsaid", late); status != http.StatusBadRequest {
		t.Errorf("said after it was made: %d", status)
	}
	kept("unsaid", "irreversible", false)
	delete(late, "calls")
	if status, answer := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/said", late); status != http.StatusNoContent {
		t.Fatalf("an update that says nothing of it: %d %s", status, answer)
	}
	kept("said", "write", true)
}

// Invariant: who a tool reaches alone is said by its relay when it's made, as plain addresses, and is on the tool's record for a Card's lines
// Category: authority
// Attack: a tool connected straight to KIFF, or a person's own key, says that a send goes to them alone; an address that reads as two
// Refused: no relay, no addresses, and the record says that it can reach anybody
func TestWhoAToolReachesAloneIsSaidByItsRelay(t *testing.T) {
	r := newRig(t, dev)
	relay, direct := openToolServer(t), openToolServer(t)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	connect := func(key, name, url string, only ...string) int {
		t.Helper()
		body := map[string]any{"name": name, "url": url, "tool": "refund", "vendor_tool": "OUTLOOK_SEND_EMAIL", "app": "outlook", "mode": "relay", "credential": "transport-secret-0123456789",
			"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem"}
		if len(only) > 0 {
			body["reaches_only"] = only
		}
		status, _ := r.do(t, key, http.MethodPost, "/v1/connections", body)
		return status
	}
	kept := func(name string, said bool) {
		t.Helper()
		var only, reaches *string
		if err := r.store.Pool.QueryRow(t.Context(), `SELECT reaches_only::text, class_reaches::text FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = $1`, name).Scan(&only, &reaches); err != nil {
			t.Fatal(err)
		}
		if (only != nil) != said || reaches == nil {
			t.Errorf("%s: kept %v, said %v, its record %v", name, only, said, reaches)
		}
	}
	const me = "me@shop.example"
	for name, c := range map[string]struct {
		url  string
		only []string
		said bool
	}{"said": {relay.URL, []string{me}, true}, "unsaid": {relay.URL, nil, false}, "direct": {direct.URL, []string{me}, false}} {
		if status := connect("connector-a", name, c.url, c.only...); status != http.StatusCreated {
			t.Fatalf("connect %s: %d", name, status)
		}
		kept(name, c.said)
	}
	for _, bad := range []string{"Me <" + me + ">", me + ", eve@else.example", ""} {
		if status := connect("connector-a", "bad", relay.URL, bad); status != http.StatusBadRequest {
			t.Errorf("%q was taken: %d", bad, status)
		}
	}
	if status := connect("owner-a", "owners", relay.URL, me); status != http.StatusForbidden {
		t.Errorf("from a person's own key: %d", status)
	}
}
