// Package e2e runs KIFF's API and gateway as the binaries they ship as, on
// one Postgres, and sends real calls through them: the gateway, then the
// API's permit gate, then its decision. It's the end-to-end test every
// change to the gateway, proposals, permits or decide/evaluate carries.
// It runs with KIFF_E2E=1 and KIFF_TEST_POSTGRES_URL set (it builds both
// binaries with the Go toolchain); otherwise it's skipped.
package e2e

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

func freeAddr(t *testing.T) string {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer l.Close()
	return l.Addr().String()
}

// build builds one of the repository's commands into dir.
func build(t *testing.T, dir, module, cmd string, flags ...string) string {
	t.Helper()
	out := filepath.Join(dir, filepath.Base(cmd))
	c := exec.Command("go", append(append([]string{"build"}, flags...), "-o", out, "./"+cmd)...)
	c.Dir = module
	if b, err := c.CombinedOutput(); err != nil {
		t.Fatalf("build %s: %v\n%s", cmd, err, b)
	}
	return out
}

// start runs a binary until the test ends, and waits for its health check.
func start(t *testing.T, bin string, env []string, health string, args ...string) {
	t.Helper()
	logf, _ := os.Create(filepath.Join(t.TempDir(), filepath.Base(bin)+".log"))
	c := exec.Command(bin, args...)
	c.Env = append(os.Environ(), env...)
	c.Stdout, c.Stderr = logf, logf
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = c.Process.Kill()
		_, _ = c.Process.Wait()
		if t.Failed() {
			b, _ := os.ReadFile(logf.Name())
			if len(b) > 6000 {
				b = b[len(b)-6000:]
			}
			t.Logf("%s's log:\n%s", filepath.Base(bin), b)
		}
	})
	if health == "" {
		time.Sleep(300 * time.Millisecond)
		return
	}
	for i := 0; i < 100; i++ {
		if resp, err := http.Get(health); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s didn't come up at %s", filepath.Base(bin), health)
}

// call sends one JSON request and decodes the answer.
func call(t *testing.T, method, url, bearer string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, url, &buf)
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	b, _ := io.ReadAll(resp.Body)
	var out map[string]any
	_ = json.Unmarshal(b, &out)
	if out == nil {
		out = map[string]any{"raw": string(b)}
	}
	return resp.StatusCode, out
}

func seed() string {
	b := make([]byte, 32)
	_, _ = rand.Read(b)
	return base64.RawURLEncoding.EncodeToString(b)
}

// newTenant provisions an account as a first sign-in provisions it.
func newTenant(t *testing.T, ctx context.Context, dbURL string) (*pgxpool.Pool, string) {
	t.Helper()
	pool, err := pgxpool.New(ctx, dbURL)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(pool.Close)
	if err := tenant.ApplyCloudMeta(ctx, pool); err != nil {
		t.Fatal(err)
	}
	store := tenant.NewPostgresStore(pool)
	tenantID := tenant.NewID()
	if err := store.Create(ctx, tenant.Tenant{ID: tenantID, Slug: "e2e-" + strings.ToLower(tenantID[len(tenantID)-6:]), DisplayName: "E2E", Status: tenant.StatusProvisioning,
		Metadata: map[string]any{tenant.MetadataKeyPlan: string(tenant.PlanInternal)}}); err != nil {
		t.Fatal(err)
	}
	if err := tenant.NewProvisioner(pool, store).Provision(ctx, tenantID); err != nil {
		t.Fatal(err)
	}
	return pool, tenantID
}

// A relay's (verify-mode, permit) call and a sealed tool's call go through
// the gateway, the API's permit gate and its decision on this code, and
// both reach their tool: the relay's with a permit. The gateway's class
// parameters ride along on both, as in production.
func TestARelayCallAndASealedCallReachTheirTools(t *testing.T) {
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
	// Each test signs in as its own owner, so each finds its own account.
	owner := "e2e-owner-" + strings.ToLower(tenantID)

	direct, relay := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay)
	relayURL := "http://" + relay + "/v1/relay"

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_SIGN_PINS=" + tenantID, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	// Keys: the owner's, a connector's (the relay registers its tools with
	// one), and the agent's.
	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	ownerKey := key(map[string]any{"label": "owner", "roles": []string{"admin"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_e2e", "roles": []string{"gateway_agent"}})

	// The tools: one the owner connects straight to KIFF (sealed), one the
	// relay registers on its own host (verify mode, so its calls carry a
	// permit).
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, map[string]any{"name": "quote_direct", "url": "http://" + direct + "/", "tool": "quote"}); code != http.StatusCreated {
		t.Fatalf("connect the sealed tool: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "refund_relay", "url": relayURL, "tool": "refund",
		"mode": "verify", "audience": relayURL, "idempotency_argument": "idempotency_key", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's tool: %d %v", code, out)
	}
	// A relay's tool registered with today's pins, beside the one above registered before them.
	pins := []map[string]any{{"path": "currency", "value": "eur"}, {"path": "metadata.kiff_op", "marker": true}}
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "refund_fresh", "url": relayURL, "tool": "refund",
		"mode": "verify", "audience": relayURL, "idempotency_argument": "idempotency_key", "vendor_pins": pins}); code != http.StatusCreated {
		t.Fatalf("connect the relay's fresh tool: %d %v", code, out)
	}
	// A Card for the agent granting them.
	card := map[string]any{"id": "card-e2e", "subject": "agt_e2e", "domain": "gateway",
		"grants":     []map[string]any{{"action": "quote_direct"}, {"action": "refund_relay"}, {"action": "refund_fresh"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	callTool := func(name string, args map[string]any) (bool, string) {
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		var texts []string
		for _, c := range res["content"].([]any) {
			texts = append(texts, fmt.Sprint(c.(map[string]any)["text"]))
		}
		isErr, _ := res["isError"].(bool)
		return !isErr, strings.Join(texts, " | ")
	}
	if ok, text := callTool("quote_direct", map[string]any{"order": "o-1", "amount_eur": 5}); !ok || !strings.Contains(text, "Quote #") {
		t.Fatalf("the sealed call: %v %s", ok, text)
	}
	if ok, text := callTool("refund_relay", map[string]any{"order": "o-2", "amount_eur": 5, "idempotency_key": "op-e2e-1"}); !ok || !strings.Contains(text, "Refund #") {
		t.Fatalf("the relay's call: %v %s", ok, text)
	}
	// The relay's call went through the permit gate: one permit minted, for
	// its tool and audience; the sealed call needed none.
	var tool, audience string
	var minted bool
	if err := pool.QueryRow(ctx, `SELECT tool, audience, permit_jti IS NOT NULL FROM cloud_meta.permit_bindings WHERE tenant_id = $1 ORDER BY created_at LIMIT 1`, tenantID).Scan(&tool, &audience, &minted); err != nil {
		t.Fatalf("the relay's permit: %v", err)
	}
	if tool != "refund" || audience != relayURL || !minted {
		t.Fatalf("the relay's permit: %s %s %v", tool, audience, minted)
	}
	var calls struct{ Calls int }
	for _, addr := range []string{direct, relay} {
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		_ = json.NewDecoder(resp.Body).Decode(&calls)
		resp.Body.Close()
		if calls.Calls != 1 {
			t.Fatalf("%s's tool received %d calls, want 1", addr, calls.Calls)
		}
	}

	// The relay brings its older tool up to today's registration in place
	// (PATCH): its next call's permit carries exactly the pins a tool
	// registered with them does, and the sealed tool's call is unchanged.
	if code, out := call(t, http.MethodPatch, gw+"/v1/connections/refund_relay", connector, map[string]any{"app": "e2e", "destructive_hint": false, "vendor_pins": pins}); code != http.StatusNoContent {
		t.Fatalf("patch the relay's tool: %d %v", code, out)
	}
	if code, out := call(t, http.MethodPatch, gw+"/v1/connections/quote_direct", connector, map[string]any{"app": "", "destructive_hint": false, "vendor_pins": []any{}}); code != http.StatusForbidden {
		t.Fatalf("the relay patching the owner's tool: %d %v", code, out)
	}
	if ok, text := callTool("refund_relay", map[string]any{"order": "o-3", "amount_eur": 5, "idempotency_key": "op-e2e-patched"}); !ok || !strings.Contains(text, "Refund #") {
		t.Fatalf("the patched tool's call: %v %s", ok, text)
	}
	if ok, text := callTool("refund_fresh", map[string]any{"order": "o-4", "amount_eur": 5, "idempotency_key": "op-e2e-fresh"}); !ok || !strings.Contains(text, "Refund #") {
		t.Fatalf("the fresh tool's call: %v %s", ok, text)
	}
	if ok, text := callTool("quote_direct", map[string]any{"order": "o-5", "amount_eur": 5}); !ok || !strings.Contains(text, "Quote #") {
		t.Fatalf("the sealed call after the patch: %v %s", ok, text)
	}
	// The relay calls' bindings, in the order the calls were made: before the patch, patched, fresh.
	rows, err := pool.Query(ctx, `SELECT pins FROM cloud_meta.permit_bindings WHERE tenant_id = $1 ORDER BY created_at`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	var bound []string
	for rows.Next() {
		var p string
		if err := rows.Scan(&p); err != nil {
			t.Fatal(err)
		}
		bound = append(bound, p)
	}
	rows.Close()
	if len(bound) != 3 {
		t.Fatalf("%d relay bindings, want 3", len(bound))
	}
	before, patched, fresh := bound[0], bound[1], bound[2]
	if patched == "" || patched != fresh || before != "" {
		t.Fatalf("pins: patched %q, fresh %q, before the patch %q", patched, fresh, before)
	}
}

// K4 (kiff/cloud#228): on an account whose calls are decided by their class,
// a Card that covers a relay's money tool without opening its class refuses
// the call as closed, never as not covered. The agent hears the closed next
// step, the Record says it's closed until the owner opens it (in the
// reader's language), and the relay's upstream gets no request.
func TestAClosedCategoryIsRefusedAsClosedAndNothingIsSent(t *testing.T) {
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

	_, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)
	relay := freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay)
	relayURL := "http://" + relay + "/v1/relay"

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_K4_TENANTS=" + tenantID, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_k4", "roles": []string{"gateway_agent"}})

	// A relay's refund tool: money by its name, so K4 gates it.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": "refund_closed", "url": relayURL, "tool": "refund",
		"mode": "verify", "audience": relayURL, "idempotency_argument": "idempotency_key", "app": "e2e"}); code != http.StatusCreated {
		t.Fatalf("connect the relay's tool: %d %v", code, out)
	}
	// A Card that covers it, opening no class.
	card := map[string]any{"id": "card-k4", "subject": "agt_k4", "domain": "gateway",
		"grants":     []map[string]any{{"action": "refund_closed"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
		"params": map[string]any{"name": "refund_closed", "arguments": map[string]any{"order": "o-k4", "amount_eur": 5, "idempotency_key": "op-k4-1"}}})
	res, _ := out["result"].(map[string]any)
	if code != http.StatusOK || res == nil {
		t.Fatalf("the call: %d %v", code, out)
	}
	raw, _ := json.Marshal(res)
	text := string(raw)
	if isErr, _ := res["isError"].(bool); !isErr {
		t.Fatalf("a closed category's call went through: %s", text)
	}
	// The agent's words: closed until the owner opens it, the Card does cover the tool, never "does not cover".
	if !strings.Contains(text, "mandate_category_closed") || !strings.Contains(text, "closed on the agent's Card until the account owner opens it") || strings.Contains(text, "does not cover") {
		t.Fatalf("the agent's words: %s", text)
	}

	// The relay's upstream got no request.
	resp, err := http.Get("http://" + relay + "/calls")
	if err != nil {
		t.Fatal(err)
	}
	var calls struct{ Calls int }
	_ = json.NewDecoder(resp.Body).Decode(&calls)
	resp.Body.Close()
	if calls.Calls != 0 {
		t.Fatalf("the relay's tool received %d calls, want 0", calls.Calls)
	}

	// The Record line, in the reader's language: closed until opened, never "not covered".
	for lang, want := range map[string]string{"en": "It's closed on your Card until you open it.", "fr": "Il est fermé sur votre Card tant que vous ne l'ouvrez pas."} {
		req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/activity?show=refused", nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		req.Header.Set("Accept-Language", lang)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Calls []struct {
				ActionName string `json:"action_name"`
				Outcome    string `json:"outcome"`
				Reason     string `json:"reason"`
			} `json:"calls"`
		}
		_ = json.NewDecoder(r.Body).Decode(&page)
		r.Body.Close()
		found := false
		for _, c := range page.Calls {
			if c.Reason == want {
				found = true
			}
			if strings.Contains(c.Reason, "No Card covers") || strings.Contains(c.Reason, "Aucune Card") {
				t.Fatalf("%s: a Record line says not covered: %+v", lang, c)
			}
		}
		if !found {
			t.Fatalf("%s: no Record line %q in %+v", lang, want, page.Calls)
		}
	}
}

// K4's universal classes (the universal classes contract): on an account on
// KIFF_K4_UNIVERSAL, a tool no rule classes is irreversible and closed,
// except on a Card signed before the account's switch that grants it (the
// one carry-over), through the gateway, permitGate and decide: a relay's
// call (permit mode) and a sealed one. A money noun is never carried over,
// and a Card revised after the switch carries nothing.
func TestTheUniversalClassesCarryOverOnlyUnknownToolsOnCardsSignedBefore(t *testing.T) {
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

	_, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)
	direct, relay := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay)
	relayURL := "http://" + relay + "/v1/relay"

	// The account's switch is a little after now: the Card issued below is
	// signed before it, and the same Card revised once it's passed is not.
	switchAt := time.Now().Add(20 * time.Second).UTC()
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_K4_TENANTS=" + tenantID,
		"KIFF_K4_UNIVERSAL=" + tenantID + "@" + switchAt.Format(time.RFC3339), "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_K4_UNIVERSAL=" + tenantID + "@" + switchAt.Format(time.RFC3339),
		"KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	ownerKey := key(map[string]any{"label": "owner", "roles": []string{"admin"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_u", "roles": []string{"gateway_agent"}})

	// A sealed tool whose name no rule knows ("quote"), a relay's tool whose
	// vendor name no rule knows, and a relay's tool with a money noun.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, map[string]any{"name": "quote_direct", "url": "http://" + direct + "/", "tool": "quote"}); code != http.StatusCreated {
		t.Fatalf("connect the sealed tool: %d %v", code, out)
	}
	for name, vendor := range map[string]string{"reconcile_relay": "reconcile_ledger", "beneficiary_relay": "add_beneficiary"} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": name, "url": relayURL, "tool": "refund", "vendor_tool": vendor,
			"mode": "verify", "audience": relayURL, "idempotency_argument": "idempotency_key", "app": "e2e"}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	card := map[string]any{"id": "card-u", "subject": "agt_u", "domain": "gateway",
		"grants":     []map[string]any{{"action": "quote_direct"}, {"action": "reconcile_relay"}, {"action": "beneficiary_relay"}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	issue := func() {
		if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, card); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue the Card: %d %v", code, out)
		}
	}
	issue()
	if !time.Now().Before(switchAt) {
		t.Fatal("the Card was issued after the switch: the test needs a later switch time")
	}

	op := 0
	callTool := func(name string, args map[string]any) (bool, string) {
		op++
		if strings.HasSuffix(name, "_relay") {
			args["idempotency_key"] = fmt.Sprintf("op-u-%d", op)
		}
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": op, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		raw, _ := json.Marshal(res)
		isErr, _ := res["isError"].(bool)
		return !isErr, string(raw)
	}
	received := func(addr string) int {
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var calls struct{ Calls int }
		_ = json.NewDecoder(resp.Body).Decode(&calls)
		return calls.Calls
	}

	// Signed before the switch: the unknown tools are carried over, sealed and relayed. They're irreversible now, so
	// each call is held for the owner (asked each time), never refused as closed and never run unasked.
	for _, name := range []string{"quote_direct", "reconcile_relay"} {
		if ok, text := callTool(name, map[string]any{"order": "o-1", "amount_eur": 5}); ok || !strings.Contains(text, "mandate_owner_required") || strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s, unknown, on a Card signed before the switch: %v %s", name, ok, text)
		}
	}
	// A money noun is never carried over: closed.
	if ok, text := callTool("beneficiary_relay", map[string]any{"order": "o-3", "amount_eur": 5}); ok || !strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("a money tool was carried over: %v %s", ok, text)
	}
	if received(direct) != 0 || received(relay) != 0 {
		t.Fatal("a held or closed call reached its tool")
	}

	// The same Card revised after the switch carries nothing: its unknown tools are closed until opened.
	time.Sleep(time.Until(switchAt) + time.Second)
	issue()
	for _, name := range []string{"quote_direct", "reconcile_relay"} {
		if ok, text := callTool(name, map[string]any{"order": "o-4", "amount_eur": 5}); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s on a Card revised after the switch: %v %s", name, ok, text)
		}
	}
	if received(direct) != 0 || received(relay) != 0 {
		t.Fatal("a closed call reached its tool")
	}
}

// The browser tools on the universal classes (the browse classes, named): opening a page, reading one and opening
// a checkout are classed by their exact vendor names, through the gateway, permitGate and decide, sealed and relayed: browse_open,
// browse_read and browse_checkout are writes, whatever planque marks, so none is unknown and closed, and each
// reaches its tool under a Card that grants it. browse_act, which no rule names, stays unknown and closed.
func TestTheBrowserToolsAreClassedByNameSealedAndRelayed(t *testing.T) {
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

	_, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)
	direct, relay := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay)
	relayURL := "http://" + relay + "/v1/relay"

	// On the universal classes since before the Card: nothing is carried over.
	switchAt := time.Now().Add(-time.Hour).UTC()
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_K4_TENANTS=" + tenantID,
		"KIFF_K4_UNIVERSAL=" + tenantID + "@" + switchAt.Format(time.RFC3339), "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_K4_UNIVERSAL=" + tenantID + "@" + switchAt.Format(time.RFC3339),
		"KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	ownerKey := key(map[string]any{"label": "owner", "roles": []string{"admin"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_b", "roles": []string{"gateway_agent"}})

	// Sealed: the tool's own name is classed. Relayed: the vendor's name planque sends as vendor_tool is, as it
	// registers a browser tool (the connection's own name may carry a suffix; the vendor's never does).
	for name, c := range map[string]struct {
		tool     string
		readOnly bool
	}{"open_direct": {"browse_open", false}, "read_direct": {"browse_read", true}, "checkout_direct": {"browse_checkout", false}} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, map[string]any{"name": name, "url": "http://" + direct + "/", "tool": c.tool, "read_only": c.readOnly}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	for name, c := range map[string]struct {
		vendor   string
		readOnly bool
	}{"open_relay": {"browse_open", false}, "read_relay": {"browse_read", true}, "act_relay": {"browse_act", true}} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": name, "url": relayURL, "tool": "refund", "vendor_tool": c.vendor,
			"read_only": c.readOnly, "mode": "verify", "audience": relayURL, "idempotency_argument": "idempotency_key", "app": "e2e"}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	names := []string{"open_direct", "read_direct", "checkout_direct", "open_relay", "read_relay", "act_relay"}
	grants := []map[string]any{}
	for _, n := range names {
		grants = append(grants, map[string]any{"action": n})
	}
	card := map[string]any{"id": "card-b", "subject": "agt_b", "domain": "gateway", "grants": grants,
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	op := 0
	callTool := func(name string) (bool, string) {
		op++
		args := map[string]any{"order": fmt.Sprintf("o-%d", op), "url": "https://shop.example/", "amount_eur": 1}
		if strings.HasSuffix(name, "_relay") {
			args["idempotency_key"] = fmt.Sprintf("op-b-%d", op)
		}
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": op, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		raw, _ := json.Marshal(res)
		isErr, _ := res["isError"].(bool)
		return !isErr, string(raw)
	}
	received := func(addr string) int {
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var calls struct{ Calls int }
		_ = json.NewDecoder(resp.Body).Decode(&calls)
		return calls.Calls
	}

	// Named, each runs on the Card that grants it, sealed and relayed: never unknown and closed.
	for _, name := range []string{"open_direct", "read_direct", "checkout_direct"} {
		if ok, text := callTool(name); !ok || strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s: %v %s", name, ok, text)
		}
	}
	if got := received(direct); got != 3 {
		t.Fatalf("the sealed browser tools reached their tool %d times, want 3", got)
	}
	for _, name := range []string{"open_relay", "read_relay"} {
		if ok, text := callTool(name); !ok || strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s: %v %s", name, ok, text)
		}
	}
	if got := received(relay); got != 2 {
		t.Fatalf("the relayed browser tools reached their tool %d times, want 2", got)
	}
	// browse_act, which no rule names, is unknown and closed on the universal classes, read-only mark or not.
	if ok, text := callTool("act_relay"); ok || !strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("browse_act wasn't closed: %v %s", ok, text)
	}
	if got := received(relay); got != 2 {
		t.Fatal("a closed browse_act reached its tool")
	}

	// The owner's words for these same tools, sealed and relayed: opening a page, or reading one (the hosted browser
	// opens its URL to read it), is a write that opens pages, never "changes nothing". Only a reviewed catalog entry
	// may say opens_pages.
	browser := func(source string) map[string]any {
		opens := func(tool, title string) map[string]any {
			return map[string]any{"tool": tool, "title": title, "kind": "write", "effect": "opens_pages", "shape": "single",
				"resource": map[string]any{"arg": "url", "noun": "page"}, "required_arguments": []string{"url"}}
		}
		p := map[string]any{"v": "kiff.profile.v1", "vendor": "otto.de", "transport": "mcp", "pin": map[string]any{"kind": "none"}, "source": source,
			"test_proven": false, "operations": []any{opens("open_direct", "Open a page"), opens("read_direct", "Read a page"),
				opens("open_relay", "Open a page"), opens("read_relay", "Read a page")}}
		if source == "catalog" {
			p["catalog_entry"] = "browser@1"
		}
		return p
	}
	for _, v := range []string{"1", "2"} {
		code, out := call(t, http.MethodPost, api+"/v1/profiles/words?v="+v, owner, browser("catalog"))
		if code != http.StatusOK {
			t.Fatalf("words v%s: %d %v", v, code, out)
		}
		said := map[string][]string{}
		for _, l := range out["words"].(map[string]any)["lines"].([]any) {
			line := l.(map[string]any)
			op, _ := line["op"].(string)
			said[op] = append(said[op], line["text"].(string))
		}
		for op, title := range map[string]string{"open_direct": "Open a page", "open_relay": "Open a page", "read_direct": "Read a page", "read_relay": "Read a page"} {
			if len(said[op]) == 0 || said[op][0] != title+": opens pages on otto.de." || strings.Contains(strings.Join(said[op], " "), "changes nothing") {
				t.Fatalf("words v%s for %s: %q", v, op, said[op])
			}
		}
	}
	if code, out := call(t, http.MethodPost, api+"/v1/profiles/words", owner, browser("drafted")); code != http.StatusUnprocessableEntity ||
		!strings.Contains(fmt.Sprint(out["detail"]), "opens_pages comes only from a catalog entry") {
		t.Fatalf("a drafted profile's opens_pages: %d %v", code, out)
	}
}

// A browser's pay is counted by the amount KIFF reads on its own checkout page, through browse_checkout: a write,
// since it opens the page at the pay's address, and the one lookup through a tool that isn't a read, by its exact
// vendor names. The lookup is a call like any other, decided on the Card: held, refused or off the listed sites, the
// pay has no amount and isn't sent. No other browser tool checks an amount, in the profile or at the gateway.
func TestABrowserPayIsCountedByItsCheckoutSealedAndRelayed(t *testing.T) {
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
	direct, relay := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay)
	relayURL := "http://" + relay + "/v1/relay"

	switchAt := time.Now().Add(-time.Hour).UTC()
	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_K4_TENANTS=" + tenantID,
		"KIFF_K4_UNIVERSAL=" + tenantID + "@" + switchAt.Format(time.RFC3339), "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_K4_UNIVERSAL=" + tenantID + "@" + switchAt.Format(time.RFC3339),
		"KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	// The profile a browser pay grant is asked with, its default tools: the checkout checks the pay's amount, and
	// no other browser tool may.
	browserPay := func(amountFrom string) map[string]any {
		opens := func(tool, title string) map[string]any {
			return map[string]any{"tool": tool, "title": title, "kind": "write", "effect": "opens_pages", "shape": "single",
				"resource": map[string]any{"arg": "url", "noun": "page"}, "required_arguments": []string{"url"}}
		}
		return map[string]any{"v": "kiff.profile.v1", "vendor": "shop.example", "transport": "mcp", "pin": map[string]any{"kind": "none"},
			"source": "catalog", "catalog_entry": "browser@1", "test_proven": false, "operations": []any{
				opens("browse_open_aaa1", "Open a page"), opens("browse_read_aaa1", "Read a page"), opens("browse_checkout_aaa1", "Read a checkout"),
				map[string]any{"tool": "browse_pay_aaa1", "title": "Pay a checkout", "kind": "write", "effect": "moves_money", "shape": "single",
					"resource": map[string]any{"arg": "url", "noun": "page"}, "required_arguments": []string{"url", "ref"}, "ask_each_call": true,
					"amount": map[string]any{"from": "read", "read": map[string]any{"tool": amountFrom, "args": map[string]string{"url": "$args.url"}, "path": "total"},
						"format": "decimal_string", "scale": 2, "unit": "EUR"}}}}
	}
	if code, out := call(t, http.MethodPost, api+"/v1/profiles/words", owner, browserPay("browse_checkout_aaa1")); code != http.StatusOK {
		t.Fatalf("a browser pay grant's profile: %d %v", code, out)
	}
	for _, from := range []string{"browse_read_aaa1", "browse_open_aaa1"} {
		if code, out := call(t, http.MethodPost, api+"/v1/profiles/words", owner, browserPay(from)); code != http.StatusUnprocessableEntity ||
			!strings.Contains(fmt.Sprint(out["detail"]), "only a read, or the browser's own checkout, can check a pay's amount") {
			t.Fatalf("a pay counted by %s: %d %v", from, code, out)
		}
	}

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	ownerKey := key(map[string]any{"label": "owner", "roles": []string{"admin"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_p", "roles": []string{"gateway_agent"}})

	connect := func(by string, body map[string]any) {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", by, body); code != http.StatusCreated {
			t.Fatalf("connect %v: %d %v", body["name"], code, out)
		}
	}
	pay := func(name, lookup string, extra map[string]any) map[string]any {
		// The lookup reads a whole number of cents, as KIFF counts one.
		body := map[string]any{"name": name, "tool": "browse_pay", "amount_argument": "amount_eur", "amount_unit": "EUR", "amount_scale": 2,
			"resource_argument": "url", "amount_lookup": map[string]any{"tool": lookup, "argument": "url", "path": "total_cents"}}
		for k, v := range extra {
			body[k] = v
		}
		return body
	}
	sealed := map[string]any{"url": "http://" + direct + "/"}
	relayed := func(vendor string) map[string]any {
		return map[string]any{"url": relayURL, "mode": "relay", "audience": relayURL, "credential": "planque-transport",
			"idempotency_argument": "planque_op", "vendor_tool": vendor, "app": "e2e"}
	}
	with := func(a, b map[string]any) map[string]any {
		out := map[string]any{}
		for k, v := range a {
			out[k] = v
		}
		for k, v := range b {
			out[k] = v
		}
		return out
	}
	// Sealed: each by its own tool name. Relayed: with the vendor's name planque sends, the checkout not read-only.
	connect(ownerKey, with(map[string]any{"name": "checkout_s", "tool": "browse_checkout"}, sealed))
	connect(ownerKey, with(map[string]any{"name": "checkout_held", "tool": "browse_checkout"}, sealed))
	connect(ownerKey, with(map[string]any{"name": "open_s", "tool": "browse_open"}, sealed))
	connect(ownerKey, with(pay("pay_s", "checkout_s", nil), sealed))
	connect(ownerKey, with(pay("pay_held", "checkout_held", nil), sealed))
	connect(ownerKey, with(pay("pay_by_open", "open_s", nil), sealed))
	connect(connector, with(map[string]any{"name": "checkout_r", "tool": "browse_checkout"}, relayed("browse_checkout")))
	connect(connector, pay("pay_r", "checkout_r", relayed("browse_pay")))

	limit := []map[string]any{{"quantity": "sum(amount_eur)", "max": 1000}}
	pays := []map[string]any{}
	for _, n := range []string{"pay_s", "pay_held", "pay_by_open", "pay_r"} {
		pays = append(pays, map[string]any{"action": n, "opens": []map[string]any{{"class": "money"}}, "per_action_max": limit})
	}
	cards := []map[string]any{
		{"id": "card-pay", "subject": "agt_p", "domain": "gateway", "grants": append(pays, map[string]any{"action": "checkout_s"},
			map[string]any{"action": "checkout_r"}, map[string]any{"action": "open_s"}),
			"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}},
		// The held checkout: every call of it waits for the owner.
		{"id": "card-held", "subject": "agt_p", "domain": "gateway", "grants": []map[string]any{{"action": "checkout_held"}}, "on_exceed": "owner",
			"aggregates": []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}},
	}
	for _, c := range cards {
		if code, out := call(t, http.MethodPost, api+"/v1/me/mandates", owner, c); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue %v: %d %v", c["id"], code, out)
		}
	}

	op := 0
	callPay := func(name, url string) (bool, string) {
		op++
		args := map[string]any{"url": url, "ref": fmt.Sprintf("r-%d", op)}
		if name == "pay_r" {
			args["planque_op"] = fmt.Sprintf("op-p-%d", op)
		}
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": op, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		raw, _ := json.Marshal(res)
		isErr, _ := res["isError"].(bool)
		return !isErr, string(raw)
	}

	// Sealed and relayed: each pay is decided on the amount KIFF read on its own checkout (every pay waits for the
	// owner, so it's held, never sent here): 500 cents at the cheap address, 1200 at the other.
	decided := func(action string) string {
		var req string
		_ = pool.QueryRow(ctx, `SELECT request::text FROM cloud_meta.mandate_exceptions WHERE tenant_id = $1 AND action = $2
			ORDER BY created_at DESC LIMIT 1`, tenantID, action).Scan(&req)
		return req
	}
	for _, name := range []string{"pay_s", "pay_r"} {
		for url, amount := range map[string]string{"https://shop.example/cheap/checkout": `"amount_eur": 500`, "https://shop.example/checkout": `"amount_eur": 1200`} {
			ok, text := callPay(name, url)
			if ok || !strings.Contains(text, `"state":"held"`) || strings.Contains(text, "amount_unverified") || strings.Contains(text, "Paid #") {
				t.Fatalf("%s at %s: %v %s", name, url, ok, text)
			}
			if req := decided(name); !strings.Contains(req, amount) {
				t.Fatalf("%s at %s was decided on %s, want %s", name, url, req, amount)
			}
		}
	}
	// No amount, nothing sent: the checkout refused off the listed sites, the checkout held for the owner, and an
	// open named as the check.
	for name, url := range map[string]string{"pay_s": "https://evil.example/checkout", "pay_held": "https://shop.example/cheap/checkout",
		"pay_by_open": "https://shop.example/cheap/checkout"} {
		if ok, text := callPay(name, url); ok || !strings.Contains(text, "amount_unverified") || strings.Contains(text, "Paid #") {
			t.Fatalf("%s at %s: %v %s", name, url, ok, text)
		}
	}
}
