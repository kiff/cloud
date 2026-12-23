package connection_test

import (
	"net/http"
	"testing"
)

// Invariant: a tool's calls are held for what they send only on its relay's own word that they send the vendor's arguments, given when it's connected or after, and taken back the same way
// Category: authority
// Attack: a tool connected straight to KIFF, or by a relay that renames what it takes, is said to send its vendor's arguments, so a folder called "title" goes without asking
// Refused: only a relay's tool keeps the word, and one the relay no longer gives it for is held on every call again
func TestOnlyARelaySaysWhoseArgumentsAToolTakes(t *testing.T) {
	r := newRig(t, dev)
	relay, direct := openToolServer(t), openToolServer(t)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	connect := func(name, url string, said bool) {
		t.Helper()
		body := map[string]any{"name": name, "url": url, "tool": "refund", "vendor_tool": "GOOGLESHEETS_CREATE_GOOGLE_SHEET1", "app": "googlesheets", "mode": "verify",
			"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem", "vendor_args": said}
		if status, answer := r.do(t, "connector-a", http.MethodPost, "/v1/connections", body); status != http.StatusCreated {
			t.Fatalf("connect %s: %d %s", name, status, answer)
		}
	}
	connect("said", relay.URL, true)
	connect("unsaid", relay.URL, false)
	connect("direct", direct.URL, true)
	holds := func(name string, args, sheds bool) {
		t.Helper()
		var kept, stored bool
		if err := r.store.Pool.QueryRow(t.Context(), `SELECT vendor_args, class_sheds FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = $1`, name).Scan(&kept, &stored); err != nil {
			t.Fatal(err)
		}
		if kept != args || stored != sheds {
			t.Errorf("%s: vendor_args %v, sheds %v; want %v, %v", name, kept, stored, args, sheds)
		}
	}
	holds("said", true, true)
	holds("unsaid", false, false)
	holds("direct", false, false)
	patch := func(name string, said bool) {
		t.Helper()
		body := map[string]any{"app": "googlesheets", "destructive_hint": false, "vendor_pins": []any{}}
		if said {
			body["vendor_args"] = true
		}
		if status, answer := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/"+name, body); status != http.StatusNoContent {
			t.Fatalf("patch %s: %d %s", name, status, answer)
		}
	}
	patch("unsaid", true)
	holds("unsaid", true, true)
	patch("said", false)
	holds("said", false, false)
}

// Invariant: a tool keeps its app's name for people only from its relay, on one line, and a relay that says none later keeps the one it gave
// Category: words
// Attack: a tool connected straight to KIFF calls itself "Google Calendar", or a name with a line break writes a line of its own on a Card
// Refused: no relay, no name; a name is one short line
func TestOnlyARelayNamesAToolsApp(t *testing.T) {
	r := newRig(t, dev)
	relay, direct := openToolServer(t), openToolServer(t)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	connect := func(name, url, app string) {
		t.Helper()
		body := map[string]any{"name": name, "url": url, "tool": "refund", "vendor_tool": "GOOGLECALENDAR_CREATE_EVENT", "app": "googlecalendar", "mode": "verify",
			"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem", "app_name": app}
		if status, answer := r.do(t, "connector-a", http.MethodPost, "/v1/connections", body); status != http.StatusCreated {
			t.Fatalf("connect %s: %d %s", name, status, answer)
		}
	}
	named := func(name, want string) {
		t.Helper()
		var got string
		if err := r.store.Pool.QueryRow(t.Context(), `SELECT app_name FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = $1`, name).Scan(&got); err != nil {
			t.Fatal(err)
		}
		if got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	patch := func(name string, more map[string]any) {
		t.Helper()
		body := map[string]any{"app": "googlecalendar", "destructive_hint": false, "vendor_pins": []any{}}
		for k, v := range more {
			body[k] = v
		}
		if status, answer := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/"+name, body); status != http.StatusNoContent {
			t.Fatalf("patch %s: %d %s", name, status, answer)
		}
	}
	connect("said", relay.URL, "Google Calendar")
	named("said", "Google Calendar")
	connect("direct", direct.URL, "Google Calendar")
	named("direct", "")
	connect("older", relay.URL, "")
	named("older", "")
	patch("older", map[string]any{"app_name": "Google\nCalendar"})
	named("older", "Google Calendar")
	patch("older", nil)
	named("older", "Google Calendar")
}
