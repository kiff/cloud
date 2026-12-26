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

	"github.com/kiff/cloud/api/internal/testdb"
)

// Invariant: a yes to a payment past the total that asks takes it, while the total that refuses has room
// Category: money
// Attack: two Cards count one day, one asks past 135 and one refuses past 410; 120 goes, 90 waits, its owner says yes, and the
// same call sent again is held for a question they were never shown
// Refused: the 90 is taken on that yes, once; 305 more is past 410 and refused
func TestAYesPastTheFigureThatAsksIsTaken(t *testing.T) {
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

	code, out := call(t, http.MethodPost, api+"/v1/keys", owner, map[string]any{"label": "deposits", "agent_id": "agt_deposits", "roles": []string{"gateway_agent"}})
	if code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("mint the agent's key: %d %v", code, out)
	}
	agentKey := out["plaintext"].(string)
	for _, c := range []struct {
		id, onExceed string
		limit        int64
	}{{"card-asks", "owner", 13500}, {"card-stops", "refuse", 41000}} {
		if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": c.id, "subject": "agt_deposits", "domain": "gateway", "on_exceed": c.onExceed, "location": "UTC",
			"grants": []map[string]any{{"action": "create_refund", "opens": []map[string]any{{"class": "money", "within": true}},
				"per_action_max": []map[string]any{{"quantity": "sum(amount)", "max": 41000}}}},
			"aggregates": []map[string]any{{"quantity": "sum(amount)", "limit": c.limit, "window": "rolling_24h"}}}); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue %s: %d %v", c.id, code, out)
		}
	}
	n := 0
	take := func(op string, cents int) (string, string) {
		t.Helper()
		n++
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
			"params": map[string]any{"name": "create_refund", "arguments": map[string]any{"charge": "ch_" + op, "amount": cents, "currency": "eur", "op": op, "kiff_operation_id": op}}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", op, code, raw)
		}
		return fmt.Sprint(kiff["state"]), string(raw)
	}
	if got, raw := take("first-120", 12000); got != "forwarded" {
		t.Fatalf("120: %s %s", got, raw)
	}
	if got, raw := take("then-90", 9000); got != "held" {
		t.Fatalf("90 past 135: %s %s", got, raw)
	}
	var hold string
	if err := pool.QueryRow(ctx, `SELECT id FROM cloud_meta.mandate_exceptions WHERE tenant_id = $1 AND status = 'held'`, tenantID).Scan(&hold); err != nil {
		t.Fatal(err)
	}
	if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+hold+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
		t.Fatalf("the yes: %d %v", code, out)
	}
	if got, raw := take("then-90", 9000); got != "forwarded" {
		t.Fatalf("90 after the yes: %s %s", got, raw)
	}
	if got, raw := take("then-305", 30500); got != "refused" {
		t.Fatalf("305 past 410: %s %s", got, raw)
	}
}
