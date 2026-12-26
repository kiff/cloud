package e2e

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/testdb"
)

// The owner's own refund rule, "€50 each, 5 a day", built and kept: a Stripe
// refund names its amount to KIFF (its connection's amount argument, unit and
// scale, and its reviewed operation's amount), so KIFF counts it. Through
// gateway → permitGate → decide: a €60 refund is held on the per-call cap, and
// one of 50 that names no currency is held whatever its figure; five €50 refunds go through; the sixth is held on the day's count. Neither
// held refund reaches the processor, and each hold names its own limit.
func TestARefundRuleOfFiftyEachAndFiveADayHoldsTheSixth(t *testing.T) {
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

	// The processor's refund, as Stripe's tool takes it: a charge, an amount
	// in cents, and the call's idempotency key.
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

	code, out := call(t, http.MethodPost, api+"/v1/keys", owner, map[string]any{"label": "agent", "agent_id": "agt_refunds", "roles": []string{"gateway_agent"}})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("mint the agent's key: %d %v", code, out)
	}
	agentKey := out["plaintext"].(string)

	// The refund names its amount: the argument, its unit and its scale.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", owner, map[string]any{"name": "create_refund", "url": "http://" + processor + "/",
		"tool": "create_refund", "mode": "verify", "audience": "http://" + processor + "/", "idempotency_argument": "op",
		"amount_argument": "amount", "amount_unit": "EUR", "amount_scale": 2, "resource_argument": "charge"}); code != http.StatusCreated {
		t.Fatalf("connect create_refund: %d %v", code, out)
	}
	// Its reviewed operation: a write that moves money, its amount the argument.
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

	// The owner's rule: up to €50 each, 5 a day, run within them on its own
	// (the money opened "within": the words the owner signs); past either,
	// it asks them. Both bounds are what let money run (BoundedMoney).
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-refunds", "subject": "agt_refunds", "domain": "gateway", "on_exceed": "owner",
		"grants": []map[string]any{{"action": "create_refund", "opens": []map[string]any{{"class": "money", "within": true}},
			"per_action_max": []map[string]any{{"quantity": "sum(amount)", "max": 5000}}}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 5, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	sent := func() int64 {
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
	currency := map[string]any{"currency": "eur"}
	refund := func(n int, cents int64) (map[string]any, string) {
		t.Helper()
		args := map[string]any{"charge": fmt.Sprintf("ch_%d", n), "amount": cents, "op": fmt.Sprintf("op-refund-%d", n)}
		maps.Copy(args, currency)
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
			"params": map[string]any{"name": "create_refund", "arguments": args}})
		if code != http.StatusOK {
			t.Fatalf("refund %d: %d %v", n, code, out)
		}
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		return kiff, string(raw)
	}
	// hold is the one held refund's outcome on the Card: what it broke, the
	// limit, what the window had used and what this refund carried.
	hold := func(charge string) (outcome string, limit, used, draw int64) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT b->>'Outcome', (b->>'Limit')::bigint, coalesce((b->>'Used')::bigint, 0), coalesce((b->>'Draw')::bigint, 0)
			FROM cloud_meta.mandate_exceptions e, jsonb_array_elements(e.breaches) b
			WHERE e.tenant_id = $1 AND e.status = 'held' AND e.action = 'create_refund' AND b->>'MandateID' = 'card-refunds' AND e.request->'Resources'->>'charge' = $2`,
			tenantID, charge).Scan(&outcome, &limit, &used, &draw); err != nil {
			t.Fatalf("the hold on %s's refund: %v", charge, err)
		}
		return
	}

	// €60 is over €50 each: held, never sent, on the per-call cap.
	before := sent()
	if kiff, raw := refund(0, 6000); kiff["state"] != "held" || kiff["sent"] != "no" {
		t.Fatalf("a €60 refund: not held: %s", raw)
	}
	if sent() != before {
		t.Fatal("the €60 refund reached the processor")
	}
	if o, limit, _, draw := hold("ch_0"); o != "per_action_exceeded" || limit != 5000 || draw != 6000 {
		t.Errorf("the €60 refund's hold: %s, limit %d, carried %d; want per_action_exceeded, 5000, 6000", o, limit, draw)
	}

	// One of 50 that names no currency isn't known to be in euros: held, never sent, though it's within both.
	before, currency = sent(), nil
	if kiff, raw := refund(100, 5000); kiff["state"] != "held" || kiff["sent"] != "no" || sent() != before {
		t.Fatalf("a refund of 50 in no known currency: not held: %s", raw)
	}
	currency = map[string]any{"currency": "eur"}

	// Five €50 refunds go through: within each, within the day.
	for n := 1; n <= 5; n++ {
		if kiff, raw := refund(n, 5000); kiff["state"] != "forwarded" || kiff["sent"] != "yes" {
			t.Fatalf("refund %d of €50: not forwarded: %s", n, raw)
		}
	}
	if got := sent() - before; got != 5 {
		t.Fatalf("the processor saw %d refunds, want 5", got)
	}

	// The sixth €50 is past 5 a day: held, never sent, on the day's count.
	if kiff, raw := refund(6, 5000); kiff["state"] != "held" || kiff["sent"] != "no" {
		t.Fatalf("the sixth €50 refund: not held: %s", raw)
	}
	if got := sent() - before; got != 5 {
		t.Fatalf("the sixth refund reached the processor: %d sent", got)
	}
	if o, limit, used, _ := hold("ch_6"); o != "limit_reached" || limit != 5 || used != 5 {
		t.Errorf("the sixth refund's hold: %s, limit %d, used %d; want limit_reached, 5, 5", o, limit, used)
	}
}
