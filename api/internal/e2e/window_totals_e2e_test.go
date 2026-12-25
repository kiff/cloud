package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/testdb"
)

// Each window a person can put a total in, held by KIFF on real calls:
// gateway → permitGate → decide. Two €50 refunds fill the total, and the
// third is past it. A Card that asks holds it, a Card that stops refuses it,
// and neither sends it. The total has room again once its two refunds have
// left the window, and not a minute earlier; a lifetime total never does.
// Every window is shown on a count and on an amount.
//
// Time passes by moving the two refunds back in the usage ledger, since the
// API decides at its own clock.
func TestEveryWindowHoldsItsTotalUntilItsTimeHasPassed(t *testing.T) {
	if os.Getenv("KIFF_E2E") != "1" {
		t.Skip("set KIFF_E2E=1 (and KIFF_TEST_POSTGRES_URL) to run the end-to-end test")
	}
	dbURL := testdb.URL(t)
	if dbURL == "" {
		t.Skip("set " + testdb.EnvVar)
	}
	ctx := context.Background()
	root, _ := filepath.Abs("../../..")
	bins := t.TempDir()
	apiBin := build(t, bins, filepath.Join(root, "api"), "cmd/api")
	gwBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/gateway")
	toolBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/testtool")

	pool, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)

	tools := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(tools, []byte(`[{"name":"create_refund","inputSchema":{"type":"object","properties":{"charge":{"type":"string"},"amount":{"type":"integer"},"currency":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	processor := freeAddr(t)
	start(t, toolBin, nil, "http://"+processor+"/calls", "-addr", processor, "-tools", tools)

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	// The refund names its amount, and its reviewed operation moves money.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "create_refund", "url": "http://" + processor + "/",
		"tool": "create_refund", "mode": "verify", "audience": "http://" + processor + "/", "idempotency_argument": "op",
		"amount_argument": "amount", "amount_unit": "EUR", "amount_scale": 2, "resource_argument": "charge"}); code != http.StatusCreated {
		t.Fatalf("connect create_refund: %d %v", code, out)
	}
	profile, _ := json.Marshal(map[string]any{"v": "kiff.profile.v1", "vendor": "Stripe", "transport": "mcp", "source": "catalog", "operations": []map[string]any{{
		"tool": "create_refund", "kind": "write", "effect": "moves_money", "shape": "single",
		"resource": map[string]any{"arg": "charge", "noun": "charge"},
		"amount":   map[string]any{"from": "argument", "arg": "amount", "format": "integer_minor", "scale": 2, "unit": "EUR"}}}})
	if _, err := pool.Exec(ctx, `INSERT INTO gateway.profiles (tenant_id, revision, profile, profile_sha256, words_sha256, device_id, signed_at, created_by)
		SELECT $1, coalesce(max(revision), 0) + 1, $2, 'p', 'w', 'd', now(), 'owner' FROM gateway.profiles WHERE tenant_id = $1`, tenantID, profile); err != nil {
		t.Fatalf("the profile: %v", err)
	}
	if tag, err := pool.Exec(ctx, `UPDATE gateway.tools SET profile_revision = (SELECT max(revision) FROM gateway.profiles WHERE tenant_id = $1),
		amount_format = 'integer_minor' WHERE tenant_id = $1 AND name = 'create_refund'`, tenantID); err != nil || tag.RowsAffected() != 1 {
		t.Fatalf("point the refund at the profile: %v %v", tag, err)
	}

	sent := func(t *testing.T) int64 {
		t.Helper()
		resp, err := http.Get("http://" + processor + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var c struct{ Received, Calls int64 }
		if err := json.NewDecoder(resp.Body).Decode(&c); err != nil {
			t.Fatalf("the processor's count: %v", err)
		}
		return c.Received + c.Calls
	}

	// The Cards' zone is the one where it's about midday now, so no midnight
	// falls inside the test, and a day that began 12 hours ago can't be taken
	// for the last 24.
	zone := fmt.Sprintf("Etc/GMT%+d", time.Now().UTC().Hour()-12)
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	midnight := func(now time.Time) time.Time {
		n := now.In(loc)
		return time.Date(n.Year(), n.Month(), n.Day(), 0, 0, 0, 0, loc)
	}
	last := func(d time.Duration) (in, out func(time.Time) time.Time) {
		return func(now time.Time) time.Time { return now.Add(-d + time.Minute) }, func(now time.Time) time.Time { return now.Add(-d - time.Minute) }
	}
	hourIn, hourOut := last(time.Hour)
	dayIn, dayOut := last(24 * time.Hour)
	weekIn, weekOut := last(7 * 24 * time.Hour)
	windows := []struct {
		window string
		// in is the oldest moment that still counts, out one that no longer
		// does; a lifetime total has none.
		in, out func(time.Time) time.Time
	}{
		{"calendar_day", midnight, func(now time.Time) time.Time { return midnight(now).Add(-time.Minute) }},
		{"rolling_1h", hourIn, hourOut},
		{"rolling_24h", dayIn, dayOut},
		{"rolling_7d", weekIn, weekOut},
		{"lifetime", func(now time.Time) time.Time { return now.AddDate(-1, 0, 0) }, nil},
	}
	totals := []struct {
		name, quantity string
		limit          int64
	}{{"count", "count", 2}, {"amount", "sum(amount)", 10000}}
	policies := []struct{ onExceed, state string }{{"owner", "held"}, {"refuse", "refused"}}

	for _, w := range windows {
		for _, total := range totals {
			for _, p := range policies {
				t.Run(w.window+"/"+total.name+"/"+p.onExceed, func(t *testing.T) {
					id := strings.ReplaceAll(w.window+"_"+total.name+"_"+p.onExceed, "_", "-")
					agent, card := "agt_"+strings.ReplaceAll(id, "-", "_"), "card-"+id
					code, out := call(t, http.MethodPost, api+"/v1/keys", owner, map[string]any{"label": id, "agent_id": agent, "roles": []string{"gateway_agent"}})
					if code != http.StatusCreated && code != http.StatusOK {
						t.Fatalf("mint the agent's key: %d %v", code, out)
					}
					agentKey := out["plaintext"].(string)
					if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": card, "subject": agent, "domain": "gateway", "on_exceed": p.onExceed, "location": zone,
						"grants": []map[string]any{{"action": "create_refund", "opens": []map[string]any{{"class": "money", "within": true}},
							"per_action_max": []map[string]any{{"quantity": "sum(amount)", "max": 5000}}}},
						"aggregates": []map[string]any{{"quantity": total.quantity, "limit": total.limit, "window": w.window}}}); code != http.StatusCreated && code != http.StatusOK {
						t.Fatalf("issue the Card: %d %v", code, out)
					}

					n := 0
					refund := func(want string) {
						t.Helper()
						n++
						before := sent(t)
						code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
							"params": map[string]any{"name": "create_refund", "arguments": map[string]any{"charge": fmt.Sprintf("ch_%s_%d", id, n), "amount": 5000, "currency": "eur", "op": fmt.Sprintf("op-%s-%d", id, n)}}})
						raw, _ := json.Marshal(out)
						res, _ := out["result"].(map[string]any)
						meta, _ := res["_meta"].(map[string]any)
						kiff, _ := meta["dev.kiff/call"].(map[string]any)
						if code != http.StatusOK || kiff["state"] != want {
							t.Fatalf("€50 refund %d: want %s: %d %s", n, want, code, raw)
						}
						reached := int64(0)
						if want == "forwarded" {
							reached = 1
						}
						if got := sent(t) - before; got != reached {
							t.Fatalf("€50 refund %d, %s: the processor saw %d, want %d", n, want, got, reached)
						}
						if want == "refused" && !strings.Contains(string(raw), "mandate_limit_reached") {
							t.Fatalf("€50 refund %d: refused, but not on the total: %s", n, raw)
						}
						if want == "held" {
							var outcome string
							var limit int64
							if err := pool.QueryRow(ctx, `SELECT b->>'Outcome', (b->>'Limit')::bigint
								FROM cloud_meta.mandate_exceptions e, jsonb_array_elements(e.breaches) b
								WHERE e.tenant_id = $1 AND e.status = 'held' AND b->>'MandateID' = $2 AND e.request->'Resources'->>'charge' = $3`,
								tenantID, card, fmt.Sprintf("ch_%s_%d", id, n)).Scan(&outcome, &limit); err != nil {
								t.Fatalf("the hold on €50 refund %d: %v", n, err)
							}
							if outcome != "limit_reached" || limit != total.limit {
								t.Fatalf("€50 refund %d: held on %s, limit %d; want limit_reached, %d", n, outcome, limit, total.limit)
							}
						}
					}
					// happened moves the refunds that went through to that moment.
					happened := func(at time.Time) {
						t.Helper()
						if tag, err := pool.Exec(ctx, `UPDATE cloud_meta.mandate_draws SET drawn_at = $3 WHERE tenant_id = $1 AND mandate_id = $2`, tenantID, card, at); err != nil || tag.RowsAffected() != 2 {
							t.Fatalf("move the two refunds back: %v %v", tag, err)
						}
					}

					refund("forwarded")
					refund("forwarded")
					refund(p.state)

					happened(w.in(time.Now()))
					refund(p.state)

					if w.out == nil {
						return
					}
					happened(w.out(time.Now()))
					refund("forwarded")
				})
			}
		}
	}
}
