package e2e

import (
	"context"
	"crypto/ecdsa"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/testdb"
)

// A governed refund under the desk's Cards (the lookups' Card asks the owner
// before each call; the refunds have their own Card), through the gateway,
// permitGate and decide, relayed and sealed, on the gateway's real signature:
// KIFF's own reads of the charge for the refund's case are never held, so the
// refund reaches its own decision (money asks the owner each call, on the
// refund's Card), and once the owner says yes the same call is sent once. The
// agent's own call of the same lookup is still held, on the lookups' Card. A
// refund over what the charge has left is refused without telling the agent
// the charge's facts, which it couldn't have read itself.
func TestARefundIsDecidedWhenItsLookupsAskEachCall(t *testing.T) {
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
	start(t, toolBin, nil, "http://"+direct+"/calls", "-addr", direct, "-processor")
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-processor")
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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_desk", "roles": []string{"gateway_agent"}})

	// The processor's four tools, relayed (r_) and sealed (d_).
	type path struct{ prefix, addr string }
	paths := []path{{"r_", relay}, {"d_", direct}}
	for _, p := range paths {
		for _, tool := range []string{"get_account", "get_charge", "list_refunds", "issue_refund"} {
			body := map[string]any{"name": p.prefix + tool, "tool": tool, "app": "processor", "idempotency_argument": "idempotency_key"}
			signer := ownerKey
			if p.prefix == "r_" {
				body["url"], body["mode"], body["audience"] = relayURL, "verify", relayURL
				signer = connector
			} else {
				body["url"] = "http://" + p.addr + "/"
			}
			if tool == "issue_refund" {
				body["amount_argument"], body["amount_unit"], body["amount_scale"], body["resource_argument"] = "amount", "EUR", 2, "charge"
			} else {
				body["read_only"] = true
				if tool != "get_account" {
					body["resource_argument"] = "charge"
				}
			}
			if code, out := call(t, http.MethodPost, gw+"/v1/connections", signer, body); code != http.StatusCreated {
				t.Fatalf("connect %s%s: %d %v", p.prefix, tool, code, out)
			}
		}
	}
	// Their reviewed profile: the refund carries its case, read with the
	// same path's lookups (the owner's approval of it is tested in apps/api).
	var ops []map[string]any
	for _, p := range paths {
		x := p.prefix
		ops = append(ops,
			map[string]any{"tool": x + "get_account", "kind": "read"},
			map[string]any{"tool": x + "get_charge", "kind": "read", "resource": map[string]any{"arg": "charge", "noun": "charge"}},
			map[string]any{"tool": x + "list_refunds", "kind": "read", "resource": map[string]any{"arg": "charge", "noun": "charge"}},
			map[string]any{"tool": x + "issue_refund", "kind": "write", "effect": "moves_money", "shape": "single",
				"resource": map[string]any{"arg": "charge", "noun": "charge"},
				"amount":   map[string]any{"from": "argument", "arg": "amount", "format": "integer_minor", "scale": 2, "unit": "EUR"},
				"case": map[string]any{"kind": "refund", "charge_arg": "charge",
					"account_read": map[string]any{"tool": x + "get_account", "path": "id"},
					"charge_read": map[string]any{"tool": x + "get_charge", "args": map[string]any{"charge": "$args.charge"},
						"currency": "currency", "captured": "amount_captured", "disputed": "disputed"},
					"refunds_read": map[string]any{"tool": x + "list_refunds", "args": map[string]any{"charge": "$args.charge"},
						"list": "data", "id": "id", "amount": "amount", "status": "status", "marker": "metadata.kiff_op"}}})
	}
	profile, _ := json.Marshal(map[string]any{"v": "kiff.profile.v1", "vendor": "Processor", "transport": "mcp", "source": "catalog", "operations": ops})
	if _, err := pool.Exec(ctx, `INSERT INTO gateway.profiles (tenant_id, revision, profile, profile_sha256, words_sha256, device_id, signed_at, created_by)
		SELECT $1, coalesce(max(revision), 0) + 1, $2, 'p', 'w', 'd', now(), 'owner' FROM gateway.profiles WHERE tenant_id = $1`, tenantID, profile); err != nil {
		t.Fatalf("the profile: %v", err)
	}
	if tag, err := pool.Exec(ctx, `UPDATE gateway.tools SET profile_revision = (SELECT max(revision) FROM gateway.profiles WHERE tenant_id = $1),
		amount_format = CASE WHEN name LIKE '%issue_refund' THEN 'integer_minor' ELSE amount_format END WHERE tenant_id = $1`, tenantID); err != nil || tag.RowsAffected() != 8 {
		t.Fatalf("point the tools at the profile: %v %v", tag, err)
	}

	// The desk's Cards: the lookups ask the owner before each call; the
	// refunds have their own Card, up to 50.00 each.
	var lookups, refunds []map[string]any
	for _, p := range paths {
		for _, tool := range []string{"get_account", "get_charge", "list_refunds"} {
			lookups = append(lookups, map[string]any{"action": p.prefix + tool})
		}
		refunds = append(refunds, map[string]any{"action": p.prefix + "issue_refund", "opens": []map[string]any{{"class": "money"}}})
	}
	for _, card := range []map[string]any{
		{"id": "card-desk-lookups", "subject": "agt_desk", "domain": "gateway", "on_exceed": "owner", "grants": lookups,
			"aggregates": []map[string]any{{"quantity": "count", "limit": 0, "window": "calendar_day"}}},
		{"id": "card-desk-refunds", "subject": "agt_desk", "domain": "gateway", "on_exceed": "owner", "grants": refunds,
			"aggregates": []map[string]any{{"quantity": "count", "limit": 20, "window": "calendar_day"}}},
	} {
		if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("issue %s: %d %v", card["id"], code, out)
		}
	}

	callTool := func(name, op string, args map[string]any) (map[string]any, string) {
		t.Helper()
		if op != "" {
			args["idempotency_key"] = op
		}
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": op, "method": "tools/call",
			"params": map[string]any{"name": name, "arguments": args}})
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		return kiff, string(raw)
	}
	processor := func(addr string) map[string]int {
		t.Helper()
		resp, err := http.Get("http://" + addr + "/processor")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var n map[string]int
		_ = json.NewDecoder(resp.Body).Decode(&n)
		return n
	}
	// held is each held call's action and the Cards it is held on.
	held := func() map[string]string {
		t.Helper()
		rows, err := pool.Query(ctx, `SELECT action, (SELECT string_agg(b->>'MandateID', ',') FROM jsonb_array_elements(breaches) b)
			FROM cloud_meta.mandate_exceptions WHERE tenant_id = $1 AND status = 'held'`, tenantID)
		if err != nil {
			t.Fatal(err)
		}
		defer rows.Close()
		out := map[string]string{}
		for rows.Next() {
			var action, cards string
			if err := rows.Scan(&action, &cards); err != nil {
				t.Fatal(err)
			}
			out[action] = cards
		}
		return out
	}
	// approveOnce is the owner's phone answering the hold on action: yes, once.
	phone := ownerPhoneOf(t, api, owner)
	approveOnce := func(action string) {
		t.Helper()
		var id string
		var av int
		if err := pool.QueryRow(ctx, `SELECT id, accounting_version FROM cloud_meta.mandate_exceptions WHERE tenant_id = $1 AND status = 'held' AND action = $2`,
			tenantID, action).Scan(&id, &av); err != nil {
			t.Fatalf("the hold on %s: %v", action, err)
		}
		a := auth.Answer{TenantID: tenantID, ExceptionID: id, Answer: "approve-once", AccountingVersion: av, SignedAt: time.Now().UTC().Format(time.RFC3339)}
		sum := sha256.Sum256(a.Message())
		sig, _ := ecdsa.SignASN1(rand.Reader, phone.approval, sum[:])
		if code, out := call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+id+"/approve-once", phone.token,
			map[string]any{"signature": map[string]any{"signed_at": a.SignedAt, "value": base64.StdEncoding.EncodeToString(sig)}}); code != http.StatusOK {
			t.Fatalf("the phone's yes to %s: %d %v", action, code, out)
		}
	}

	for _, p := range paths {
		lookup, refund := p.prefix+"get_charge", p.prefix+"issue_refund"
		// The agent's own lookup with no operation id, held, and then
		// expired with no answer, as R1's was: KIFF refuses that proposal for
		// good. The refund's case read below reads the same charge, and is
		// still its own call, never a join of this one.
		if kiff, raw := callTool(lookup, "", map[string]any{"charge": "ch_1"}); kiff["state"] != "held" {
			t.Fatalf("%s, the agent's own with no operation id: %s", lookup, raw)
		}
		if tag, err := pool.Exec(ctx, `UPDATE cloud_meta.mandate_exceptions SET status = 'expired' WHERE tenant_id = $1 AND action = $2 AND status = 'held'`,
			tenantID, lookup); err != nil || tag.RowsAffected() != 1 {
			t.Fatalf("expire the agent's hold on %s: %v %v", lookup, tag, err)
		}
		// The agent's own lookup asks the owner first, on the lookups' Card, and reaches nothing.
		before := processor(p.addr)
		if kiff, raw := callTool(lookup, p.prefix+"op-lookup", map[string]any{"charge": "ch_1"}); kiff["state"] != "held" || kiff["sent"] == "yes" {
			t.Fatalf("%s, the agent's own: %s", lookup, raw)
		}
		if got := processor(p.addr); got["get_charge"] != before["get_charge"] {
			t.Fatalf("the agent's held %s reached the processor: %v", lookup, got)
		}
		if h := held(); h[lookup] != "card-desk-lookups" {
			t.Fatalf("the agent's own %s isn't held on the lookups' Card: %v", lookup, h)
		}

		// A 20.00 refund for a named request: KIFF reads the charge without
		// asking, so the refund reaches its own decision: money asks the owner
		// each call, on the refund's own Card. Nothing is sent yet.
		args := func() map[string]any {
			return map[string]any{"charge": "ch_1", "amount": 2000, "kiff_request_id": p.prefix + "ticket-1"}
		}
		kiff, raw := callTool(refund, p.prefix+"op-refund", args())
		if kiff["state"] != "held" || strings.Contains(raw, "couldn't read the charge") || strings.Contains(raw, "couldn't build this refund's case") {
			t.Fatalf("%s wasn't decided on its own Card: %s", refund, raw)
		}
		got := processor(p.addr)
		if got["issue_refund"] != 0 || got["get_charge"] == before["get_charge"] || got["list_refunds"] == before["list_refunds"] {
			t.Fatalf("the processor after %s's decision: %v (was %v)", refund, got, before)
		}
		h := held()
		if h[refund] != "card-desk-refunds" {
			t.Fatalf("%s isn't held on its own Card alone: %v", refund, h)
		}
		for action := range h {
			if action != lookup && action != refund && strings.HasPrefix(action, p.prefix) {
				t.Fatalf("KIFF's own read %s was held for the owner: %v", action, h)
			}
		}

		// Each of KIFF's own reads leaves its decision record, allowed unasked with its reason: the
		// lookups' Card that would have asked draws nothing, so this record is the read's own trace.
		for _, read := range []string{"get_account", "get_charge", "list_refunds"} {
			var n int
			if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+tenant.SchemaNameFor(tenantID)+`.kiff_audit a
				WHERE to_jsonb(a)::text LIKE '%case_read_unasked%' AND to_jsonb(a)::text LIKE '%"' || $1 || '"%'`, p.prefix+read).Scan(&n); err != nil || n == 0 {
				t.Fatalf("%s%s, read for the case, left no decision record with case_read_unasked: %d %v", p.prefix, read, n, err)
			}
		}

		// The owner says yes once: the same call, retried, reads the charge again unasked and is sent once.
		approveOnce(refund)
		kiff, raw = callTool(refund, p.prefix+"op-refund", args())
		if kiff["sent"] != "yes" {
			t.Fatalf("%s, approved: %s", refund, raw)
		}
		if got := processor(p.addr); got["issue_refund"] != 1 {
			t.Fatalf("%s, approved, reached the processor %d times: %v", refund, got["issue_refund"], got)
		}

		// A refund over what's left: refused before it is decided, and the
		// agent learns none of the charge's facts, read without asking.
		kiff, raw = callTool(refund, p.prefix+"op-over", map[string]any{"charge": "ch_1", "amount": 9000, "kiff_request_id": p.prefix + "ticket-2"})
		if kiff["sent"] == "yes" || kiff["state"] == "held" || !strings.Contains(raw, "KIFF's check of the charge refused this refund") {
			t.Fatalf("%s over what's left: %s", refund, raw)
		}
		if reasons, _ := kiff["reasons"].([]any); len(reasons) != 1 || reasons[0] != "refund_case_refused" || kiff["retry"] != "none" {
			t.Fatalf("%s over what's left: its codes told the agent: %s", refund, raw)
		}
		for _, fact := range []string{"8000", "80.00", "10000", "100.00", " left", "eur", "dispute", "minor units", "remainder"} {
			if strings.Contains(strings.ToLower(raw), fact) {
				t.Fatalf("%s's refusal told the agent %q, read without asking: %s", refund, fact, raw)
			}
		}
		if got := processor(p.addr); got["issue_refund"] != 1 {
			t.Fatalf("%s over what's left reached the processor: %v", refund, got)
		}
		for action := range held() {
			if action != lookup && strings.HasPrefix(action, p.prefix) {
				t.Fatalf("%s held after the refused refund: %v", action, held())
			}
		}
	}
}
