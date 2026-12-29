package connection_test

import (
	"net/http"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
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

// Invariant: only a tool's relay says that its server asks no sign-in, and it can't be taken back, since its calls would then ask less
// Category: authority
// Attack: a relay's later change leaves it out, or says false, so a value from the person's records goes unasked; or a person says it of
// a server of theirs
// Refused: the word stays once said; one from nobody's relay isn't kept, and a person's own is refused
func TestOnlyARelaySaysThatNobodySignsIn(t *testing.T) {
	r := newRig(t, dev)
	relay, direct := openToolServer(t), openToolServer(t)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	body := func(name, url string, said bool) map[string]any {
		return map[string]any{"name": name, "url": url, "tool": "refund", "vendor_tool": "ask_question", "mode": "verify",
			"audience": "https://planque.example/v1/relay", "idempotency_argument": "idem", "no_sign_in": said}
	}
	connect := func(key, name, url string, said bool, want int) {
		t.Helper()
		if status, answer := r.do(t, key, http.MethodPost, "/v1/connections", body(name, url, said)); status != want {
			t.Fatalf("connect %s: %d %s", name, status, answer)
		}
	}
	connect("connector-a", "open", relay.URL, true, http.StatusCreated)
	connect("connector-a", "later", relay.URL, false, http.StatusCreated)
	connect("connector-a", "direct", direct.URL, true, http.StatusCreated)
	connect("owner-a", "mine", direct.URL, true, http.StatusForbidden)
	holds := func(name string, said bool, handsOut string) {
		t.Helper()
		var kept bool
		var calls string
		if err := r.store.Pool.QueryRow(t.Context(), `SELECT no_sign_in, class_hands_out FROM gateway.tools WHERE tenant_id = 'tenant-a' AND name = $1`, name).Scan(&kept, &calls); err != nil {
			t.Fatal(err)
		}
		if kept != said || calls != handsOut {
			t.Errorf("%s: no sign-in %v, %s of its calls ask; want %v, %s", name, kept, calls, said, handsOut)
		}
		// And the tool a call is decided on says it, so an argument with no mark asks (gateway Tool.sendsUnmarked).
		tools, err := gateway.PostgresCatalog{Pool: r.store.Pool}.Tools(t.Context(), "tenant-a")
		if err != nil {
			t.Fatal(err)
		}
		for _, tool := range tools {
			if tool.Name == name && tool.NoSignIn != said {
				t.Errorf("%s: a call is decided on a tool that says no sign-in %v, want %v", name, tool.NoSignIn, said)
			}
		}
	}
	holds("open", true, "some")
	holds("later", false, "none")
	holds("direct", false, "none")
	patch := func(name string, more map[string]any) {
		t.Helper()
		b := map[string]any{"app": "", "destructive_hint": false, "vendor_pins": []any{}}
		for k, v := range more {
			b[k] = v
		}
		if status, answer := r.do(t, "connector-a", http.MethodPatch, "/v1/connections/"+name, b); status != http.StatusNoContent {
			t.Fatalf("patch %s: %d %s", name, status, answer)
		}
	}
	patch("open", map[string]any{"vendor_args": true}) // left out
	holds("open", true, "some")
	patch("open", map[string]any{"no_sign_in": false})
	holds("open", true, "some")
	patch("later", map[string]any{"no_sign_in": true})
	holds("later", true, "some")
}
