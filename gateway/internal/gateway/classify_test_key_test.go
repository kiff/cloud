package gateway_test

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/http/httptest"
	"os"
	"regexp"
	"strconv"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// The test stack's classify-only key (KIFF_CLASSIFY_TEST_SECRET), as the
// connection service's own signature but with its own secret.
const (
	planqueEventSecret = "synthetic-event-secret"
	classifyTestKey    = "synthetic-classify-test-key"
)

// askClassifySigned posts body to the classify route, signed with secret
// as the connection service signs a classify request, and gives the status.
func askClassifySigned(t *testing.T, r *refundRig, mux *http.ServeMux, secret, id string, body []byte) int {
	t.Helper()
	ts := strconv.FormatInt(r.now.Unix(), 10)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte("classify:" + id + "." + ts + "."))
	mac.Write(body)
	req := httptest.NewRequest(http.MethodPost, gateway.ClassifyPath, bytes.NewReader(body))
	req.Header.Set("Planque-Request-Id", id)
	req.Header.Set("Planque-Request-Timestamp", ts)
	req.Header.Set("Planque-Request-Signature", "v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil)))
	rec := httptest.NewRecorder()
	mux.ServeHTTP(rec, req)
	return rec.Code
}

// planqueRoutes is what cmd/gateway serves for the connection service, with
// testKey as KIFF_CLASSIFY_TEST_SECRET.
func planqueRoutes(t *testing.T, testKey string) (*refundRig, *http.ServeMux) {
	t.Helper()
	r, _ := relayRefundRig(t)
	mux := http.NewServeMux()
	r.gw.RegisterPlanqueRoutes(mux, planqueEventSecret, testKey, "abc")
	return r, mux
}

var classifyAsk = []byte(`[{"vendor_tool":"stripe_api_read","read_only_hint":true},{"vendor_tool":"create_refund","money":true}]`)

// Invariant: the test stack's classify key signs the classify route and nothing else.
// Category: authority
// Attack: the test stack's key, held outside production, is used to post a refund event that frees a Card's room
// Refused: a request the test key signs is answered on /v1/classify alone; on the refund events route, the one other route the connection's signature guards, it is 401, whatever its id
func TestTheClassifyTestKeySignsTheClassifyRouteAlone(t *testing.T) {
	r, mux := planqueRoutes(t, classifyTestKey)
	// Row 1: the test key gets classes.
	if code := askClassifySigned(t, r, mux, classifyTestKey, "req-test-1", classifyAsk); code != http.StatusOK {
		t.Fatalf("classify, test key: %d, want 200", code)
	}
	// The connection's own secret still does.
	if code := askClassifySigned(t, r, mux, planqueEventSecret, "req-prod-1", classifyAsk); code != http.StatusOK {
		t.Fatalf("classify, the connection's secret: %d, want 200", code)
	}
	// Row 2: the same key on the refund events route is refused, as an
	// event's id or as a classify request's.
	refund := map[string]any{"id": "re_1", "amount": 200, "status": "failed", "charge": "ch_1"}
	for _, id := range []string{"evt-test-1", "classify:req-test-1"} {
		if code := postRefundEvent(t, r, mux, id, "grt_1", refund, classifyTestKey); code != http.StatusUnauthorized {
			t.Errorf("refund event %q, test key: %d, want 401", id, code)
		}
	}
	// The route is served: the connection's secret isn't refused there.
	if code := postRefundEvent(t, r, mux, "evt-prod-1", "grt_1", refund, planqueEventSecret); code == http.StatusUnauthorized || code == http.StatusNotFound {
		t.Errorf("refund event, the connection's secret: %d", code)
	}
	// Those two are every route the connection's signature guards: a new
	// one must be added here, and to this test, before it can take a key.
	called := regexp.MustCompile(`signedBy(Connection|One)\(`)
	files, _ := os.ReadDir(".")
	var guarded []string
	for _, f := range files {
		if !strings.HasSuffix(f.Name(), ".go") || strings.HasSuffix(f.Name(), "_test.go") {
			continue
		}
		src, err := os.ReadFile(f.Name())
		if err != nil {
			t.Fatal(err)
		}
		for _, line := range strings.Split(string(src), "\n") {
			if called.MatchString(line) && !strings.HasPrefix(strings.TrimSpace(line), "func ") && !strings.HasPrefix(strings.TrimSpace(line), "//") {
				guarded = append(guarded, f.Name())
			}
		}
	}
	if got := strings.Join(guarded, " "); got != "classify_route.go classify_route.go refund_events.go" {
		t.Errorf("the connection's signature is checked in: %s", got)
	}
}

// Invariant: with KIFF_CLASSIFY_TEST_SECRET unset, the classify route takes the connection's secret alone.
// Category: authority
// Attack: a test key left in a planque setting after KIFF unset it still gets classes
// Refused: unset (or equal to the connection's), the test key's signature is 401 on classify; with no connection secret there is no route, test key or not
func TestUnsettingTheClassifyTestKeyRevokesIt(t *testing.T) {
	// Row 3: unset.
	r, mux := planqueRoutes(t, "")
	if code := askClassifySigned(t, r, mux, classifyTestKey, "req-test-1", classifyAsk); code != http.StatusUnauthorized {
		t.Errorf("classify, test key unset: %d, want 401", code)
	}
	if code := askClassifySigned(t, r, mux, planqueEventSecret, "req-prod-1", classifyAsk); code != http.StatusOK {
		t.Errorf("classify, the connection's secret: %d, want 200", code)
	}
	// Taken only beside a different connection secret: what the gateway logs as on.
	for _, c := range []struct {
		secret, test string
		takes        bool
	}{{planqueEventSecret, classifyTestKey, true}, {planqueEventSecret, "", false}, {"", classifyTestKey, false}, {planqueEventSecret, planqueEventSecret, false}} {
		if got := gateway.ClassifyTakesTestKey(c.secret, c.test); got != c.takes {
			t.Errorf("ClassifyTakesTestKey(%q, %q) = %v", c.secret, c.test, got)
		}
	}
	// No connection secret: no route, whatever the test key.
	none := http.NewServeMux()
	r.gw.RegisterPlanqueRoutes(none, "", classifyTestKey, "abc")
	if code := askClassifySigned(t, r, none, classifyTestKey, "req-test-2", classifyAsk); code != http.StatusNotFound {
		t.Errorf("classify, no connection secret: %d, want 404 (no route)", code)
	}
}

// Invariant: a classify answer to the test key leaves KIFF as it found it.
// Category: authority
// Attack: the test stack's requests warm a cache or write a row that production calls then read
// Refused: after a test-key request, every table in the gateway's schema holds the same rows as before
func TestTheClassifyTestKeyLeavesNoState(t *testing.T) {
	r, mux := planqueRoutes(t, classifyTestKey)
	ctx := context.Background()
	snapshot := func() map[string]string {
		t.Helper()
		rows, err := r.pool.Query(ctx, `SELECT table_schema || '.' || table_name FROM information_schema.tables
			WHERE table_type = 'BASE TABLE' AND table_schema NOT IN ('pg_catalog', 'information_schema') ORDER BY 1`)
		if err != nil {
			t.Fatal(err)
		}
		var tables []string
		for rows.Next() {
			var n string
			if err := rows.Scan(&n); err != nil {
				t.Fatal(err)
			}
			tables = append(tables, n)
		}
		rows.Close()
		if len(tables) == 0 {
			t.Fatal("no tables to compare")
		}
		out := map[string]string{}
		for _, n := range tables {
			var digest string
			// Each table's rows, as text, in a fixed order: a row added, removed or changed changes it.
			q := `SELECT count(*)::text || ':' || coalesce(md5(string_agg(x::text, '|' ORDER BY x::text)), '') FROM ` + n + ` x`
			if err := r.pool.QueryRow(ctx, q).Scan(&digest); err != nil {
				t.Fatalf("%s: %v", n, err)
			}
			out[n] = digest
		}
		return out
	}
	before := snapshot()
	for i := range 3 {
		if code := askClassifySigned(t, r, mux, classifyTestKey, "req-test-"+strconv.Itoa(i), classifyAsk); code != http.StatusOK {
			t.Fatalf("classify, test key: %d", code)
		}
	}
	after := snapshot()
	for n, b := range before {
		if after[n] != b {
			t.Errorf("%s changed: %s → %s", n, b, after[n])
		}
	}
	if len(after) != len(before) {
		t.Errorf("tables: %d → %d", len(before), len(after))
	}
}
