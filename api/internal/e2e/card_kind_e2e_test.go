package e2e

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kiff/cloud/api/internal/testdb"
)

// The owner's signed kind decides a call through the gateway, permitGate and
// decide, both through the relay (permit mode) and through a server the
// gateway verifies. A Card counts 50 calls a day:
//
//	(a) ACMECRM_ADD_LABEL, a write no review proves (irreversible, floor
//	    write), on a grant that signed the kind write: it runs on the Card,
//	    unasked, and reaches the tool;
//	(b) control: the same tool on a grant that signed no kind is closed, as
//	    before, and never reaches the tool;
//	(c) QUICKBOOKS_QUERY_INVOICES, reviewed irreversible with hands_out, on a
//	    grant that signed write and opens irreversible: the floor holds it,
//	    and it's held for its owner on every call. Such a Card is refused when
//	    it's issued, below the tool's stored floor; it's signed here as it
//	    would have been before the table's row came (the stored floor as it
//	    read then), which only the per-call floor can catch;
//	(d) ACMECRM_SEND_EMAIL, which its vendor marks as a look, on a grant that
//	    signed the kind write: nothing says who it reaches, so it's held for
//	    its owner, whatever its mark says;
//	(e) the same call asked twice, with no id of its own: STRIPE_CREATE_CUSTOMER,
//	    a change its vendor marks as a look, is made once, and its agent is told
//	    that the second is a repeat; DROPBOX_FILES_SEARCH, a look, is made twice.
//
// Category: authority
// Attack: a Card signs a reviewed or link-handing tool as a plain write so its calls run unasked
// Refused: the gateway's floor holds the reviewed tool's class and its each-call ask; only a name-guessed tool is lowered
func TestASignedKindDecidesTheCallThroughTheGateway(t *testing.T) {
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

	const label, query, send = "ACMECRM_ADD_LABEL", "QUICKBOOKS_QUERY_INVOICES", "ACMECRM_SEND_EMAIL"
	const create, search = "STRIPE_CREATE_CUSTOMER", "DROPBOX_FILES_SEARCH"
	tools := filepath.Join(t.TempDir(), "tools.json")
	schema := `{"type":"object","properties":{"query":{"type":"string"},"label":{"type":"string"},"op":{"type":"string"}}}`
	if err := os.WriteFile(tools, []byte(`[{"name":"`+label+`","inputSchema":`+schema+`},{"name":"`+query+`","inputSchema":`+schema+`},{"name":"`+create+`","readOnlyHint":true,"inputSchema":`+schema+`},{"name":"`+search+`","readOnlyHint":true,"inputSchema":`+schema+`},{"name":"`+send+`","readOnlyHint":true,"inputSchema":{"type":"object","properties":{"to":{"type":"string"},"op":{"type":"string"}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	relay, verified := freeAddr(t), freeAddr(t)
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-token", relayToken, "-tools", tools)
	start(t, toolBin, nil, "http://"+verified+"/calls", "-addr", verified, "-tools", tools)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_kind"
	verifiedURL := "http://" + verified + "/mcp/" + tenantID + "/grt_kind"
	planques := "KIFF_PLANQUE_URLS=" + relayURL + "," + verifiedURL

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), planques, "KIFF_LOG_FORMAT=text"},
		"http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", planques, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	agent := key(map[string]any{"label": "agent", "agent_id": "agt_kind", "roles": []string{"gateway_agent"}})

	for _, c := range []struct{ name, tool, app, mode, url string }{
		{"label_relay", label, "acmecrm", "relay", relayURL}, {"label_verify", label, "acmecrm", "verify", verifiedURL},
		{"label_plain", label, "acmecrm", "relay", relayURL},
		{"qb_query_relay", query, "quickbooks", "relay", relayURL}, {"qb_query_verify", query, "quickbooks", "verify", verifiedURL},
		{"send_relay", send, "acmecrm", "relay", relayURL}, {"send_verify", send, "acmecrm", "verify", verifiedURL},
		{"create_relay", create, "stripe", "relay", relayURL}, {"create_verify", create, "stripe", "verify", verifiedURL},
		{"search_relay", search, "dropbox", "relay", relayURL}, {"search_verify", search, "dropbox", "verify", verifiedURL},
	} {
		body := map[string]any{"name": c.name, "url": c.url, "tool": c.tool, "vendor_tool": c.tool, "mode": c.mode, "audience": c.url,
			"idempotency_argument": "op", "app": c.app, "read_only": c.tool == send || c.tool == create || c.tool == search}
		if c.mode == "relay" {
			body["credential"] = relayToken
		}
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", c.name, code, out)
		}
	}
	irreversible := []map[string]any{{"class": "irreversible"}}
	cardKind := func(id string) map[string]any {
		return map[string]any{"id": id, "subject": "agt_kind", "domain": "gateway",
			"grants": []map[string]any{
				{"action": "label_relay", "kind": "write", "kind_from": "person"}, {"action": "label_verify", "kind": "write", "kind_from": "person"},
				{"action": "label_plain"},
				{"action": "send_relay", "kind": "write", "kind_from": "person"}, {"action": "send_verify", "kind": "write", "kind_from": "person"},
				{"action": "create_relay"}, {"action": "create_verify"},
				{"action": "search_relay", "opens": irreversible}, {"action": "search_verify", "opens": irreversible},
				{"action": "qb_query_relay", "kind": "write", "opens": irreversible}, {"action": "qb_query_verify", "kind": "write", "opens": irreversible}},
			"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}
	}
	// The gateway stored each tool's floor at connect: the reviewed tool's
	// class, the guessed one's a step down. A Card signing the reviewed tool a
	// write is refused, naming its floor.
	floors := map[string]string{}
	rows, err := pool.Query(ctx, `SELECT name, class_floor FROM gateway.tools WHERE tenant_id = $1`, tenantID)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var name, floor string
		if err := rows.Scan(&name, &floor); err != nil {
			t.Fatal(err)
		}
		floors[name] = floor
	}
	rows.Close()
	if floors["label_relay"] != "write" || floors["qb_query_relay"] != "irreversible" || floors["qb_query_verify"] != "irreversible" {
		t.Fatalf("stored floors: %v", floors)
	}
	if code, out := issueCard(t, api, owner, tenantID, cardKind("card-kind-low")); code != http.StatusBadRequest || !strings.Contains(fmt.Sprint(out["error"]), "(irreversible)") {
		t.Fatalf("a kind below the stored floor was issued: %d %v", code, out)
	}
	// Signed before the row came: the stored floor as it read then.
	if _, err := pool.Exec(ctx, `UPDATE gateway.tools SET class_floor = 'write' WHERE tenant_id = $1 AND name LIKE 'qb_query_%'`, tenantID); err != nil {
		t.Fatal(err)
	}
	// A Card that lowers a kind is issued only with the digest of what it
	// lowers (kinds_said), as the owner read it in the Card's "You said…"
	// lines: without it, KIFF answers read_again.
	card := cardKind("card-kind")
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusConflict || out["error"] != "read_again" {
		t.Fatalf("a lowered kind issued with no kinds_said: %d %v", code, out)
	}
	card["kinds_said"] = kindsSaidOf(t, ctx, pool, tenantID, "card-kind", card)
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	calls := func() int64 {
		t.Helper()
		return reachedAt(t, relay) + reachedAt(t, verified)
	}
	n := 0
	ask := func(tool string, args map[string]any) (map[string]any, string, bool) {
		t.Helper()
		n++
		before := calls()
		code, out := call(t, http.MethodPost, gw+"/mcp", agent, map[string]any{"jsonrpc": "2.0", "id": n, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": args}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %s", tool, code, raw)
		}
		return kiff, string(raw), calls() > before
	}
	try := func(tool string, args map[string]any) (map[string]any, string, bool) {
		t.Helper()
		args["op"] = fmt.Sprintf("op-kind-%d", n+1)
		return ask(tool, args)
	}

	// (a) A name-guessed write signed as write: runs on the Card, both ways.
	for _, tool := range []string{"label_relay", "label_verify"} {
		if kiff, raw, reached := try(tool, map[string]any{"label": "vip"}); !reached || kiff["state"] == "held" || kiff["sent"] == "no" {
			t.Errorf("(a) %s, signed write: not sent on the Card: %s", tool, raw)
		}
	}
	// (b) The control: the same tool on a grant with no kind stays closed.
	if _, raw, reached := try("label_plain", map[string]any{"label": "vip"}); reached {
		t.Errorf("(b) the same tool with no kind signed reached it: %s", raw)
	}
	// (d) A send marked as a look, signed write: the Card counts it, and it's held, since nothing says who it reaches.
	for _, tool := range []string{"send_relay", "send_verify"} {
		if kiff, raw, reached := try(tool, map[string]any{"to": "eve@shop.example"}); reached || kiff["state"] != "held" || kiff["sent"] != "no" {
			t.Errorf("(d) %s, signed write: not held: %s", tool, raw)
		}
	}
	// (e) Asked twice with no id: a change marked as a look is made once and told as a repeat, a look is made each time.
	for tool, look := range map[string]bool{"create_relay": false, "create_verify": false, "search_relay": true, "search_verify": true} {
		if _, raw, reached := ask(tool, map[string]any{"query": "Ana"}); !reached {
			t.Errorf("(e) %s, the first: not sent on the Card: %s", tool, raw)
		}
		if kiff, raw, reached := ask(tool, map[string]any{"query": "Ana"}); reached != look || (kiff["repeat"] == true) == look {
			t.Errorf("(e) %s, asked again: reached the tool = %v, repeat = %v: %s", tool, reached, kiff["repeat"], raw)
		}
	}
	// (c) A reviewed link-handing read signed write: the floor holds it, held every call.
	for _, tool := range []string{"qb_query_relay", "qb_query_verify"} {
		for i := 0; i < 2; i++ {
			kiff, raw, reached := try(tool, map[string]any{"query": "select * from Attachable"})
			if reached || kiff["state"] != "held" || kiff["sent"] != "no" {
				t.Errorf("(c) %s, call %d, signed write: not held: %s", tool, i+1, raw)
			}
		}
	}
}

// kindsSaidOf is the kinds_said digest of card's grants against the classes
// the gateway stored, as KIFF answers it beside a Card's lines: for each grant
// whose kind is below its tool's class, in the Card's order, its Card id,
// action, kind and class, hashed. Written out here, as an app reads it from
// KIFF, so the test checks KIFF's digest rather than reusing it.
func kindsSaidOf(t *testing.T, ctx context.Context, pool *pgxpool.Pool, tenantID, id string, card map[string]any) string {
	t.Helper()
	rank := map[string]int{"read": 0, "write": 1, "irreversible": 2, "delete": 3, "money": 4}
	var b strings.Builder
	for _, g := range card["grants"].([]map[string]any) {
		kind, _ := g["kind"].(string)
		if kind == "" {
			continue
		}
		var class string
		if err := pool.QueryRow(ctx, `SELECT class FROM gateway.tools WHERE tenant_id = $1 AND name = $2`, tenantID, g["action"]).Scan(&class); err != nil {
			t.Fatal(err)
		}
		if rank[kind] < rank[class] {
			b.WriteString(id + "\x00" + g["action"].(string) + "\x00" + kind + "\x00" + class)
			if of, _ := g["said_of"].(string); of != "" {
				b.WriteString("\x00" + of)
			}
			b.WriteString("\n")
		}
	}
	if b.Len() == 0 {
		t.Fatal("the Card lowers no kind")
	}
	sum := sha256.Sum256([]byte(b.String()))
	return "sha256:" + hex.EncodeToString(sum[:])
}
