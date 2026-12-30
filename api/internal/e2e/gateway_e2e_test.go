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
	"slices"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/kiff/cloud/contract/gatewaysig"

	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// handedOut holds every address freeAddr has given in this test binary.
var (
	handedOutMu sync.Mutex
	handedOut   = map[string]bool{}
)

// freeAddr gives a local address nothing listens on yet, and never the same
// one twice in a run. The port is free when it's chosen, but it's closed again
// before the binary binds it, so the system can offer it once more: two calls
// in a row could otherwise give the API and the gateway one port.
func freeAddr(t *testing.T) string {
	t.Helper()
	handedOutMu.Lock()
	defer handedOutMu.Unlock()
	for range 100 {
		l, err := net.Listen("tcp", "127.0.0.1:0")
		if err != nil {
			t.Fatal(err)
		}
		addr := l.Addr().String()
		l.Close()
		if !handedOut[addr] {
			handedOut[addr] = true
			return addr
		}
	}
	t.Fatal("no new free port after 100 tries")
	return ""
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
func start(t *testing.T, bin string, env []string, health string, args ...string) *exec.Cmd {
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
		return c
	}
	for i := 0; i < 100; i++ {
		if resp, err := http.Get(health); err == nil {
			resp.Body.Close()
			if resp.StatusCode == http.StatusOK {
				return c
			}
		}
		time.Sleep(100 * time.Millisecond)
	}
	t.Fatalf("%s didn't come up at %s", filepath.Base(bin), health)
	return nil
}

// call sends one JSON request and decodes the answer.
func call(t *testing.T, method, url, bearer string, body any) (int, map[string]any) {
	t.Helper()
	return callInRun(t, method, url, bearer, "", body)
}

// callInRun is call, naming the run it's made in as an agent's runtime does ("" names none).
func callInRun(t *testing.T, method, url, bearer, run string, body any) (int, map[string]any) {
	t.Helper()
	var headers []string
	if run != "" {
		headers = []string{"KIFF-Run", run}
	}
	return callWithHeaders(t, method, url, bearer, headers, body)
}

// callWithHeaders is call with headers, each a name and its value.
func callWithHeaders(t *testing.T, method, url, bearer string, headers []string, body any) (int, map[string]any) {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req, _ := http.NewRequest(method, url, &buf)
	req.Header.Set("Authorization", "Bearer "+bearer)
	req.Header.Set("Content-Type", "application/json")
	for i := 0; i+1 < len(headers); i += 2 {
		req.Header.Set(headers[i], headers[i+1])
	}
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

// gatewayCallSeed is the gateway's call-signing key in these runs, and
// gatewayCallKey the same key as the API verifies with its public half
// (gatewaysig).
var gatewayCallSeed = "e2e-gw:" + seed()

var gatewayCallKey = func() gatewaysig.Key {
	k, err := gatewaysig.ParseKey(gatewayCallSeed)
	if err != nil {
		panic(err)
	}
	return k
}()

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
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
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
	// Money moved under a verb that isn't money's, on the owner's own route: irreversible by its verb (send_), and
	// reviewed by no one.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, map[string]any{"name": "send_funds", "url": "http://" + direct + "/", "tool": "send_funds"}); code != http.StatusCreated {
		t.Fatalf("connect send_funds: %d %v", code, out)
	}
	// A Card for the agent granting them. K4 decides every account's calls by
	// their class: the quote is irreversible (no verb any rule knows), send_funds
	// is irreversible by its verb, and the refunds move money, so the Card opens
	// each. A Card's count answers only an irreversible call whose class rests
	// on review (its app's reviewed table, or the platform's own control host):
	// the quote and send_funds were reviewed by no one, so each of their calls
	// asks its owner, whatever the Card counts, as a money call does.
	money := []map[string]any{{"class": "money"}}
	irreversible := []map[string]any{{"class": "irreversible"}}
	card := map[string]any{"id": "card-e2e", "subject": "agt_e2e", "domain": "gateway",
		"grants": []map[string]any{{"action": "quote_direct", "opens": irreversible}, {"action": "send_funds", "opens": irreversible},
			{"action": "refund_relay", "opens": money}, {"action": "refund_fresh", "opens": money}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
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
	// A refund is held for its owner, who approves it once; the same
	// operation is then sent. What the owner was shown of it is kept.
	var shownArgs map[string]json.RawMessage
	var shownDetails []string
	approved := func(name string, args map[string]any) (bool, string) {
		t.Helper()
		if ok, text := callTool(name, args); ok || !strings.HasPrefix(text, "HELD:") {
			t.Fatalf("%s, before its owner's approval: %v %s", name, ok, text)
		}
		req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/card-exceptions?status=held", nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Exceptions []struct {
				ID        string                     `json:"id"`
				Action    string                     `json:"action"`
				Arguments map[string]json.RawMessage `json:"arguments"`
				Details   []string                   `json:"details"`
			} `json:"exceptions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&page)
		r.Body.Close()
		if len(page.Exceptions) == 1 {
			shownArgs, shownDetails = page.Exceptions[0].Arguments, page.Exceptions[0].Details
		}
		if len(page.Exceptions) != 1 || page.Exceptions[0].Action != name {
			t.Fatalf("%s's hold: %+v", name, page.Exceptions)
		}
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+page.Exceptions[0].ID+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
			t.Fatalf("approve %s: %d %v", name, code, out)
		}
		return callTool(name, args)
	}
	if ok, text := approved("quote_direct", map[string]any{"order": "o-1", "amount_eur": 5}); !ok || !strings.Contains(text, "Quote #") {
		t.Fatalf("the sealed call: %v %s", ok, text)
	}
	if ok, text := approved("refund_relay", map[string]any{"order": "o-2", "amount_eur": 5, "idempotency_key": "op-e2e-1"}); !ok || !strings.Contains(text, "Refund #") {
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
	if ok, text := approved("refund_relay", map[string]any{"order": "o-3", "amount_eur": 5, "idempotency_key": "op-e2e-patched"}); !ok || !strings.Contains(text, "Refund #") {
		t.Fatalf("the patched tool's call: %v %s", ok, text)
	}
	if ok, text := approved("refund_fresh", map[string]any{"order": "o-4", "amount_eur": 5, "idempotency_key": "op-e2e-fresh"}); !ok || !strings.Contains(text, "Refund #") {
		t.Fatalf("the fresh tool's call: %v %s", ok, text)
	}
	if ok, text := approved("quote_direct", map[string]any{"order": "o-5", "amount_eur": 5}); !ok || !strings.Contains(text, "Quote #") {
		t.Fatalf("the sealed call after the patch: %v %s", ok, text)
	}
	// send_funds, opened and counted by the Card (100 a day): held for its owner on each call all the same, and
	// sent only once approved. Nothing reaches the tool before.
	for _, order := range []string{"o-6", "o-7"} {
		if ok, text := approved("send_funds", map[string]any{"order": order, "amount_eur": 5000}); !ok || !strings.Contains(text, "Sent #") {
			t.Fatalf("send_funds %s: %v %s", order, ok, text)
		}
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

	// What the relay's connection fixes is shown to whoever is asked, bound to
	// the call, and never the call's to set. Changed before the yes, that yes
	// sends nothing.
	fix := func(percent any) {
		t.Helper()
		with := append(append([]map[string]any{}, pins...), map[string]any{"path": "parameters.percent_off", "value": percent, "fixed": true},
			map[string]any{"path": "parameters.expand", "value": []string{"data"}, "fixed": true})
		if code, out := call(t, http.MethodPatch, gw+"/v1/connections/refund_fresh", connector, map[string]any{"app": "", "destructive_hint": false, "vendor_pins": with}); code != http.StatusNoContent {
			t.Fatalf("fix %v on the relay's tool: %d %v", percent, code, out)
		}
	}
	fix(50)
	if ok, text := approved("refund_fresh", map[string]any{"order": "o-8", "amount_eur": 5, "idempotency_key": "op-e2e-fixed"}); !ok || !strings.Contains(text, "Refund #") {
		t.Fatalf("a call whose connection fixes a value: %v %s", ok, text)
	}
	if string(shownArgs["percent_off"]) != "50" || string(shownArgs["order"]) != `"o-8"` || !slices.Contains(shownDetails, "  percent_off: 50") {
		t.Fatalf("what its owner was shown: %s %q", shownArgs, shownDetails)
	}
	var fixed, key2 string
	if err := pool.QueryRow(ctx, `SELECT pins, pins_key FROM cloud_meta.permit_bindings WHERE tenant_id = $1 ORDER BY created_at DESC LIMIT 1`, tenantID).Scan(&fixed, &key2); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(fixed, `{"path":"parameters.percent_off","value":50,"fixed":true}`) || len(key2) != 64 {
		t.Fatalf("bound to %s, its record's key of %d", fixed, len(key2))
	}
	var recorded int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM cloud_meta.permit_bindings WHERE tenant_id = $1 AND pins_key <> ''`, tenantID).Scan(&recorded); err != nil || recorded != 1 {
		t.Fatalf("%d bindings have a key, want the one that fixes a value: %v", recorded, err)
	}
	_, sets := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call", "params": map[string]any{"name": "refund_fresh",
		"arguments": map[string]any{"order": "o-9", "amount_eur": 5, "idempotency_key": "op-e2e-sets", "parameters": map[string]any{"percent_off": 90}}}})
	if refused, _ := sets["error"].(map[string]any); refused == nil || !strings.Contains(fmt.Sprint(refused["message"]), "parameters.percent_off is fixed") {
		t.Fatalf("a call that sets what its connection fixes: %v", sets)
	}
	if ok, text := callTool("refund_fresh", map[string]any{"order": "o-10", "amount_eur": 5, "idempotency_key": "op-e2e-moved"}); ok || !strings.HasPrefix(text, "HELD:") {
		t.Fatalf("held at 50: %v %s", ok, text)
	}
	fix(90)
	var held string
	if err := pool.QueryRow(ctx, `SELECT id FROM cloud_meta.mandate_exceptions WHERE tenant_id = $1 AND status = 'held'`, tenantID).Scan(&held); err != nil {
		t.Fatal(err)
	}
	if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+held+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
		t.Fatalf("approve what was shown at 50: %d %v", code, out)
	}
	if ok, text := callTool("refund_fresh", map[string]any{"order": "o-10", "amount_eur": 5, "idempotency_key": "op-e2e-moved"}); ok {
		t.Fatalf("a yes to 50 sent 90: %s", text)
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
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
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
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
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

	// The agent's own key, sent to KIFF directly as the gateway would send
	// it, with the class the agent likes: refused, and no permit for the
	// verify-mode tool, which checks the permit alone. A trial too.
	code, out = call(t, http.MethodPost, api+"/v1/proposals/decide", agentKey, map[string]any{"id": "op-k4-own", "entity_id": "op-k4-own",
		"entity_type": "ToolCall", "action_name": "refund_closed", "actor_id": "agt_k4", "domain": "gateway",
		"parameters": map[string]any{"order": "o-k4", "amount_eur": 5, "idempotency_key": "op-k4-own", "kiff_class": "write"},
		"permit":     map[string]any{"arguments": map[string]any{"order": "o-k4", "amount_eur": 5, "idempotency_key": "op-k4-own"}}})
	if reasons, _ := out["reasons"].([]any); code != http.StatusForbidden || out["outcome"] != "invalid" || len(reasons) != 1 || reasons[0] != "gateway_signature" || out["permit"] != nil {
		t.Fatalf("the agent's own decide: %d %v", code, out)
	}
	code, out = call(t, http.MethodPost, api+"/v1/gateway/trial", agentKey, map[string]any{"action_name": "refund_closed",
		"parameters": map[string]any{"amount_eur": 5, "kiff_class": "write"}, "draft": "live", "run": "run-own"})
	if code != http.StatusForbidden || out["error"] != "gateway_signature" {
		t.Fatalf("the agent's own trial: %d %v", code, out)
	}
}

// K4's universal classes (the universal classes contract), on every account:
// a tool no rule classes is irreversible and closed on a Card that grants it
// by name, through the gateway, permitGate and decide, a relay's call (permit
// mode) and a sealed one, however long ago the Card was signed. Signed again
// with an opening of irreversible for it, each call asks its owner; a money
// noun stays closed until money is opened.
func TestAnUnknownToolIsClosedUntilTheCardIsSignedWithItsOpening(t *testing.T) {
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

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL,
		"KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL,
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
		if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue the Card: %d %v", code, out)
		}
	}
	issue()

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

	// Granted by name, never opened: the unknown tools are closed, sealed and relayed, and so is the money noun.
	for _, name := range []string{"quote_direct", "reconcile_relay", "beneficiary_relay"} {
		if ok, text := callTool(name, map[string]any{"order": "o-1", "amount_eur": 5}); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s, granted by name only: %v %s", name, ok, text)
		}
	}
	if received(direct) != 0 || received(relay) != 0 {
		t.Fatal("a closed call reached its tool")
	}

	// Signed again with irreversible opened for the unknown tools: each call asks its owner, never runs unasked.
	// Money isn't opened, so the money noun stays closed.
	irreversible := []map[string]any{{"class": "irreversible"}}
	card["grants"] = []map[string]any{{"action": "quote_direct", "opens": irreversible}, {"action": "reconcile_relay", "opens": irreversible}, {"action": "beneficiary_relay", "opens": irreversible}}
	issue()
	for _, name := range []string{"quote_direct", "reconcile_relay"} {
		if ok, text := callTool(name, map[string]any{"order": "o-2", "amount_eur": 5}); ok || !strings.Contains(text, "mandate_owner_required") || strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s, signed with its opening: %v %s", name, ok, text)
		}
	}
	if ok, text := callTool("beneficiary_relay", map[string]any{"order": "o-3", "amount_eur": 5}); ok || !strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("a money tool under an irreversible opening: %v %s", ok, text)
	}
	if received(direct) != 0 || received(relay) != 0 {
		t.Fatal("a held or closed call reached its tool")
	}
}

// The browser tools on the universal classes (the browse classes, named): opening a page, reading one, opening
// a checkout, finding on a page, a view act, a picture of a page and a step handed to the person (and its answer) are
// classed by their exact vendor names, through the gateway, permitGate and decide, sealed and relayed: browse_open,
// browse_read, browse_checkout, browse_find, browse_view, browse_look and browse_hand are writes, and browse_hand_result (the stored answer,
// read-only) a read,
// whatever planque marks, so none is unknown and closed, and each reaches its tool under a Card that grants it.
// browse_act, which no rule names, stays unknown and closed.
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

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL,
		"KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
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
	}{"open_direct": {"browse_open", false}, "read_direct": {"browse_read", true}, "checkout_direct": {"browse_checkout", false},
		"find_direct": {"browse_find", true}, "view_direct": {"browse_view", false}, "hand_direct": {"browse_hand", true}, "handres_direct": {"browse_hand_result", true},
		"look_direct": {"browse_look", true}} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, map[string]any{"name": name, "url": "http://" + direct + "/", "tool": c.tool, "read_only": c.readOnly}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	for name, c := range map[string]struct {
		vendor   string
		readOnly bool
	}{"open_relay": {"browse_open", false}, "read_relay": {"browse_read", true}, "act_relay": {"browse_act", true},
		"find_relay": {"browse_find", true}, "view_relay": {"browse_view", false}, "hand_relay": {"browse_hand", true}, "handres_relay": {"browse_hand_result", true},
		"look_relay": {"browse_look", true}} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": name, "url": relayURL, "tool": "refund", "vendor_tool": c.vendor,
			"read_only": c.readOnly, "mode": "verify", "audience": relayURL, "idempotency_argument": "idempotency_key", "app": "e2e"}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	names := []string{"open_direct", "read_direct", "checkout_direct", "find_direct", "view_direct", "hand_direct", "handres_direct", "look_direct",
		"open_relay", "read_relay", "act_relay", "find_relay", "view_relay", "hand_relay", "handres_relay", "look_relay"}
	// A browser write no reviewed profile covers is unproved and closed until the Card opens it for its tool: its
	// owner signs that once, and its calls then run within the Card's count. look_direct and look_relay are left
	// unopened, so they stay closed; act_relay, unknown, too.
	unopened := map[string]bool{"look_direct": true, "look_relay": true, "act_relay": true, "handres_direct": true, "handres_relay": true}
	grants := []map[string]any{}
	for _, n := range names {
		g := map[string]any{"action": n}
		if !unopened[n] {
			g["opens"] = []map[string]any{{"class": "irreversible"}}
		}
		grants = append(grants, g)
	}
	card := map[string]any{"id": "card-b", "subject": "agt_b", "domain": "gateway", "grants": grants,
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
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

	// Each opened write runs within the Card, sealed and relayed, as does the read: consent once, never asked per
	// call. The write left unopened is closed, never run.
	run := func(names []string) {
		for _, name := range names {
			if ok, text := callTool(name); !ok {
				t.Fatalf("%s: %v %s", name, ok, text)
			}
		}
	}
	closed := func(name string) {
		if ok, text := callTool(name); ok || !strings.Contains(text, "mandate_category_closed") {
			t.Fatalf("%s wasn't closed: %v %s", name, ok, text)
		}
	}
	run([]string{"open_direct", "read_direct", "checkout_direct", "find_direct", "view_direct", "hand_direct", "handres_direct"})
	closed("look_direct")
	if got := received(direct); got != 7 {
		t.Fatalf("the sealed browser tools reached their tool %d times, want 7", got)
	}
	run([]string{"open_relay", "read_relay", "find_relay", "view_relay", "hand_relay", "handres_relay"})
	closed("look_relay")
	if got := received(relay); got != 6 {
		t.Fatalf("the relayed browser tools reached their tool %d times, want 6", got)
	}
	ranRelay := 6
	// browse_act, which no rule names, is unknown and closed on the universal classes, read-only mark or not.
	if ok, text := callTool("act_relay"); ok || !strings.Contains(text, "mandate_category_closed") {
		t.Fatalf("browse_act wasn't closed: %v %s", ok, text)
	}
	if got := received(relay); got != ranRelay {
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

// A connection's own refusal of a call, before anything was sent, is named by
// KIFF in the call's state (connection_refusal) only on a planque
// connection's tool for this account. The same answer from a sealed tool, or
// from a relay-mode server that isn't planque, is its vendor's own, so it
// names nothing: a vendor can't pass its refusal off as the connection's.
// Every call goes through the gateway, the API's permit gate (the relayed
// ones) and its decision, on this code.
func TestAConnectionsRefusalIsNamedOnlyOnPlanquesTool(t *testing.T) {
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

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_SIGN_PINS=" + tenantID, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_cr", "roles": []string{"gateway_agent"}})

	// The same tool, whose every answer says the connection refused it: once sealed (the owner's own route), once on
	// the customer's relay.
	if code, out := call(t, http.MethodPost, gw+"/v1/connections", ownerKey, map[string]any{"name": "refuses_direct", "url": "http://" + direct + "/",
		"tool": "connection_refuses", "read_only": true}); code != http.StatusCreated {
		t.Fatalf("connect the sealed tool: %d %v", code, out)
	}
	// planque's tool for this account (<planque>/mcp/<account>/<grant>), and the same server's answer in relay mode at
	// an address that names no grant: relay mode alone isn't planque's.
	grantURL := relayURL + "/mcp/" + tenantID + "/grt_e2e"
	for name, url := range map[string]string{"refuses_relay": grantURL, "refuses_other": relayURL} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, map[string]any{"name": name, "url": url, "tool": "connection_refuses",
			"read_only": true, "mode": "relay", "audience": url, "idempotency_argument": "idempotency_key", "app": "e2e"}); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", name, code, out)
		}
	}
	opens := []map[string]any{{"class": "irreversible"}}
	card := map[string]any{"id": "card-cr", "subject": "agt_cr", "domain": "gateway",
		"grants":     []map[string]any{{"action": "refuses_direct", "opens": opens}, {"action": "refuses_relay", "opens": opens}, {"action": "refuses_other", "opens": opens}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 100, "window": "calendar_day"}}}
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	send := func(name string, args map[string]any) map[string]any {
		t.Helper()
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args}})
		res, _ := out["result"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		return res
	}
	// An unreviewed tool's call is held for its owner, who approves it once; the same operation is then sent.
	callTool := func(name string, args map[string]any) map[string]any {
		t.Helper()
		if meta, _ := send(name, args)["_meta"].(map[string]any); fmt.Sprint(meta["dev.kiff/call"].(map[string]any)["state"]) != "held" {
			t.Fatalf("%s, before its owner's approval: %v", name, meta)
		}
		req, _ := http.NewRequest(http.MethodGet, api+"/v1/me/card-exceptions?status=held", nil)
		req.Header.Set("Authorization", "Bearer "+owner)
		r, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		var page struct {
			Exceptions []struct {
				ID     string `json:"id"`
				Action string `json:"action"`
			} `json:"exceptions"`
		}
		_ = json.NewDecoder(r.Body).Decode(&page)
		r.Body.Close()
		if len(page.Exceptions) != 1 || page.Exceptions[0].Action != name {
			t.Fatalf("%s's hold: %+v", name, page.Exceptions)
		}
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+page.Exceptions[0].ID+"/approve-once", owner, map[string]any{}); code != http.StatusOK {
			t.Fatalf("approve %s: %d %v", name, code, out)
		}
		res := send(name, args)
		if isErr, _ := res["isError"].(bool); !isErr {
			t.Fatalf("%s wasn't an error: %v", name, res)
		}
		meta, _ := res["_meta"].(map[string]any)
		state, _ := meta["dev.kiff/call"].(map[string]any)
		if state["state"] != "forwarded" || state["sent"] != "yes" {
			t.Fatalf("%s didn't reach its tool: %v", name, res)
		}
		return state
	}
	if state := callTool("refuses_relay", map[string]any{"order": "o-1", "idempotency_key": "op-cr-1"}); state["connection_refusal"] != "waits_for_approval" {
		t.Fatalf("the relay's call: %v", state)
	}
	if state := callTool("refuses_direct", map[string]any{"order": "o-2"}); state["connection_refusal"] != nil {
		t.Fatalf("the sealed call named the vendor's words as the connection's: %v", state)
	}
	if state := callTool("refuses_other", map[string]any{"order": "o-3", "idempotency_key": "op-cr-3"}); state["connection_refusal"] != nil {
		t.Fatalf("a relay-mode call off planque's grant named its words as the connection's: %v", state)
	}
	// Both relayed calls went through the permit gate: a permit minted for each, for its own audience.
	rows, err := pool.Query(ctx, `SELECT audience FROM cloud_meta.permit_bindings WHERE tenant_id = $1 AND tool = 'connection_refuses' AND permit_jti IS NOT NULL ORDER BY created_at`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	var audiences []string
	for rows.Next() {
		var a string
		if err := rows.Scan(&a); err != nil {
			t.Fatal(err)
		}
		audiences = append(audiences, a)
	}
	rows.Close()
	if len(audiences) != 2 || audiences[0] != grantURL || audiences[1] != relayURL {
		t.Fatalf("the relayed calls' permits: %v", audiences)
	}
}
