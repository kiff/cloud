package e2e

import (
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/testdb"
)

// A domain that's enforced stays so when it's written again, as a connection's change writes one: a call that it refuses is
// refused before the write and after it, and an action that the write adds is held to it as well.
func TestAnEnforcedDomainStaysEnforcedWhenItsWrittenAgain(t *testing.T) {
	if os.Getenv("KIFF_E2E") != "1" {
		t.Skip("set KIFF_E2E=1 (and KIFF_TEST_POSTGRES_URL) to run the end-to-end test")
	}
	dbURL := testdb.URL(t)
	if dbURL == "" {
		t.Skip("set " + testdb.EnvVar)
	}
	ctx := context.Background()
	root, _ := filepath.Abs("../../..")
	apiBin := build(t, t.TempDir(), filepath.Join(root, "api"), "cmd/api")
	pool, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)
	apiAddr := freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	api := "http://" + apiAddr

	const before = `domain: shop-refunds
entity: Order
events:
  - ORDER_PLACED
  - ORDER_PAID
states:
  - CREATED
  - PAID
transitions:
  - on: ORDER_PLACED
    from: ""
    to: CREATED
  - on: ORDER_PAID
    from: CREATED
    to: PAID
actions:
  - name: AUTO_REFUND
    allowed_states: [PAID]
    required_parameters: [amount, reason]
    risk: medium
    approval: never
    executor: refund.auto_refund
`
	after := before + `  - name: BIG_REFUND
    allowed_states: [PAID]
    required_parameters: [amount, reason]
    risk: high
    approval: required
    executor: refund.issue_refund
`
	put := func(method, path, yaml string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(method, api+path, strings.NewReader(yaml))
		req.Header.Set("Authorization", "Bearer "+owner)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp.StatusCode, string(b)
	}
	// decide asks for action on an order that hasn't been paid, which the domain refuses, and says whether that binds.
	decide := func(when, action string) (outcome, mode string, advisory bool) {
		t.Helper()
		code, out := call(t, http.MethodPost, api+"/v1/proposals/decide", owner, map[string]any{"entity_id": "ord_" + strings.ReplaceAll(when, " ", "_"), "entity_type": "Order", "action_name": action,
			"actor_id": "agent-refunds", "parameters": map[string]any{"amount": 100, "reason": "late"}})
		if code >= 500 || out["mode"] == nil {
			t.Fatalf("%s: %s: %d %v", when, action, code, out)
		}
		outcome, _ = out["outcome"].(string)
		mode, _ = out["mode"].(string)
		advisory, _ = out["advisory"].(bool)
		return outcome, mode, advisory
	}
	refused := func(when, action string) {
		t.Helper()
		if outcome, mode, advisory := decide(when, action); outcome != "blocked" || mode != "enforce" || advisory {
			t.Fatalf("%s: %s is %q in %q, advisory %v; want it blocked, in enforce", when, action, outcome, mode, advisory)
		}
	}

	if code, b := put(http.MethodPost, "/v1/me/domains", before); code != http.StatusCreated {
		t.Fatalf("create: %d %s", code, b)
	}
	if code, b := put(http.MethodPut, "/v1/me/domains/shop-refunds/mode", `{"mode":"enforce"}`); code != http.StatusOK {
		t.Fatalf("enforce: %d %s", code, b)
	}
	refused("before", "AUTO_REFUND")
	if code, b := put(http.MethodPut, "/v1/me/domains/shop-refunds", after); code != http.StatusOK {
		t.Fatalf("write it again: %d %s", code, b)
	}
	refused("after", "AUTO_REFUND")
	refused("after with the new one", "BIG_REFUND")
	var active, all int
	if err := pool.QueryRow(ctx, `SELECT count(*) FILTER (WHERE status = 'active' AND mode = 'enforce'), count(*) FROM cloud_meta.tenant_controls WHERE tenant_id = $1 AND domain = 'shop-refunds'`, tenantID).Scan(&active, &all); err != nil || active != 1 || all != 2 {
		t.Fatalf("%d active in enforce of %d, %v; want 1 of 2", active, all, err)
	}
}
