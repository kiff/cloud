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
	"strconv"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/kiff/cloud/api/internal/testdb"
)

// lookRig is a support taf's looks, as planque serves them, each marked read-only: through the gateway, permitGate and decide,
// under a Card that grants each with a count of limit a day, and opens nothing more.
type lookRig struct {
	call func(name string, args map[string]any) (sent bool, answer string)
	// with is call with these headers beside it, each name before its value
	with func(name string, args map[string]any, headers ...string) (sent bool, answer string)
	// check is call, saying that nobody waits for it
	check func(name string, args map[string]any) (sent bool, answer string)
	// what reached a tool, on planque's grant (permit mode) and on a verified call to the relay
	onGrant, onRelay func() int
	tenant, dbURL    string
	api, owner       string
	key              func(body map[string]any) string
}

// look is a tool, by its vendor's name, and the action it's connected as: on planque's grant, and with _verify on a relay.
type look struct{ tool, action, args string }

func newLookRig(t *testing.T, limit int, looks ...look) lookRig {
	t.Helper()
	return newCallRig(t, limit, func(look, map[string]any, map[string]any) {}, looks...)
}

// newCallRig is newLookRig where as says more of a tool as it's connected, or of its grant on the Card.
func newCallRig(t *testing.T, limit int, as func(l look, tool, grant map[string]any), looks ...look) lookRig {
	t.Helper()
	return newLimitRig(t, []map[string]any{{"quantity": "count", "limit": limit, "window": "calendar_day"}}, as, looks...)
}

// newLimitRig is newCallRig on a Card with these limits.
func newLimitRig(t *testing.T, limits []map[string]any, as func(l look, tool, grant map[string]any), looks ...look) lookRig {
	t.Helper()
	return newSignedRig(t, limits, true, as, func(*pgxpool.Pool, string, map[string]any) {}, looks...)
}

// marksOf is where a test puts the marks that go beside a call's arguments (the call's _meta), never among them.
const marksOf = " marks"

// newSignedRig is newLimitRig where the tools' own mark says whether they only look, and sign puts on the Card what its owner signs of
// the tools as they're stored.
func newSignedRig(t *testing.T, limits []map[string]any, onlyLook bool, as func(l look, tool, grant map[string]any), sign func(*pgxpool.Pool, string, map[string]any), looks ...look) lookRig {
	t.Helper()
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
	relay, grant := freeAddr(t), freeAddr(t)
	extra := filepath.Join(t.TempDir(), "tools.json")
	var tools []string
	for _, l := range looks {
		props := `"idempotency_key":{"type":"string"}`
		if l.args != "" {
			props = l.args + "," + props
		}
		tools = append(tools, `{"name":"`+l.tool+`","readOnlyHint":`+strconv.FormatBool(onlyLook)+`,"inputSchema":{"type":"object","properties":{`+props+`},"additionalProperties":false}}`)
	}
	if err := os.WriteFile(extra, []byte("["+strings.Join(tools, ",")+"]"), 0o600); err != nil {
		t.Fatal(err)
	}
	start(t, toolBin, nil, "http://"+relay+"/calls", "-addr", relay, "-tools", extra)
	relayURL := "http://" + relay + "/v1/relay"
	// One of planque's grants: relayed to <planque>/mcp/<account>/<grant>.
	start(t, toolBin, nil, "http://"+grant+"/calls", "-addr", grant, "-token", relayToken, "-tools", extra)
	grantURL := "http://" + grant + "/mcp/" + tenantID + "/grt_support"
	planques := "KIFF_PLANQUE_URLS=http://" + relay + ",http://" + grant

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), planques,
		"KIFF_LOG_FORMAT=text"}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	gwKeys := "e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }())
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=" + gwKeys, "KIFF_API_URL=http://" + apiAddr,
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
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_support", "roles": []string{"gateway_agent"}})

	connect := func(body map[string]any) {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", connector, body); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", body["name"], code, out)
		}
	}
	// Each tool on planque's grant (permit mode) and on a verified call to the relay.
	var grants []map[string]any
	for _, l := range looks {
		tool, name := l.tool, l.action
		app, _, _ := strings.Cut(strings.ToLower(tool), "_")
		for _, body := range []map[string]any{
			{"name": name, "url": grantURL, "tool": tool, "vendor_tool": tool, "mode": "relay", "credential": relayToken,
				"audience": grantURL, "idempotency_argument": "idempotency_key", "app": app, "read_only": onlyLook},
			{"name": name + "_verify", "url": relayURL, "tool": tool, "vendor_tool": tool, "mode": "verify",
				"audience": relayURL, "idempotency_argument": "idempotency_key", "app": app, "read_only": onlyLook},
		} {
			grant := map[string]any{"action": body["name"]}
			as(l, body, grant)
			connect(body)
			grants = append(grants, grant)
		}
	}
	// Coach's Card: each tool granted, a count, nothing opened.
	card := map[string]any{"id": "card-support", "subject": "agt_support", "domain": "gateway", "grants": grants, "aggregates": limits}
	sign(pool, tenantID, card)
	if code, out := issueCard(t, api, owner, tenantID, card); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}

	op := 0
	callWith := func(name string, args map[string]any, headers ...string) (bool, string) {
		op++
		if args["kiff_operation_id"] == nil { // which a taf's own call has
			args["idempotency_key"] = fmt.Sprintf("op-support-%d", op)
		}
		params := map[string]any{"name": name, "arguments": args}
		if marks, ok := args[marksOf]; ok {
			delete(args, marksOf)
			params["_meta"] = map[string]any{"dev.kiff/provenance": marks}
		}
		code, out := callWithHeaders(t, http.MethodPost, gw+"/mcp", agentKey, headers, map[string]any{"jsonrpc": "2.0", "id": op, "method": "tools/call",
			"params": params})
		if code != http.StatusOK {
			t.Fatalf("%s: %d %v", name, code, out)
		}
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		if res == nil {
			return false, string(raw)
		}
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		return kiff["sent"] == "yes", string(raw)
	}
	received := func(addr string) int {
		resp, err := http.Get("http://" + addr + "/calls")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var calls struct{ Received, Calls int }
		_ = json.NewDecoder(resp.Body).Decode(&calls)
		return calls.Received + calls.Calls
	}

	callTool := func(name string, args map[string]any) (bool, string) { return callWith(name, args) }
	check := func(name string, args map[string]any) (bool, string) {
		return callWith(name, args, "KIFF-Nobody-Waits", "1")
	}
	return lookRig{call: callTool, with: callWith, check: check, onGrant: func() int { return received(grant) }, onRelay: func() int { return received(relay) }, tenant: tenantID, dbURL: dbURL,
		api: api, owner: owner, key: key}
}

// Invariant: who can get in, and an organization's directory, stay closed on a Card that only counts, and the people a record
// is about stay a read
// Category: authority
// Attack: a Card that counts reads lets a taf list who can get into an account, a channel or a calendar, or everybody in the
// organization, without asking
// Refused: each is held by its reviewed row, on a relay's call (permit mode) and on a verified call, and none reaches its tool.
// A ticket's followers, the people it's about, reach theirs on the same Card
func TestReadsOfWhoCanGetInAreClosedOnACountedCard(t *testing.T) {
	const ticket, id = `"ticket_id":{"type":"integer"}`, `"id":{"type":"string"}`
	shut := []look{
		{"ZENDESK_LIST_ZENDESK_ACCESS_RULES", "access_rules", ""},
		{"ZENDESK_GET_TICKET_COLLABORATORS", "ticket_collaborators", ticket},
		{"SLACK_RETRIEVE_CONVERSATION_MEMBERS_LIST", "channel_members", id},
		{"OUTLOOK_LIST_CALENDAR_PERMISSIONS", "calendar_permissions", id},
		{"OUTLOOK_LIST_USERS", "directory", ""},
	}
	rig := newLookRig(t, 100, append(shut, look{"ZENDESK_GET_TICKET_FOLLOWERS", "ticket_followers", ticket})...)
	args := func(l look) map[string]any {
		return map[string]map[string]any{"": {}, ticket: {"ticket_id": 42}, id: {"id": "c1"}}[l.args]
	}
	for _, l := range shut {
		for _, action := range []string{l.action, l.action + "_verify"} {
			if sent, answer := rig.call(action, args(l)); sent || !strings.Contains(answer, "mandate_category_closed") {
				t.Errorf("%s should be closed: %v %s", action, sent, answer)
			}
		}
	}
	if rig.onGrant() != 0 || rig.onRelay() != 0 {
		t.Fatalf("a held read reached its tool: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
	for _, action := range []string{"ticket_followers", "ticket_followers_verify"} {
		if sent, answer := rig.call(action, map[string]any{"ticket_id": 42}); !sent || strings.Contains(answer, "mandate_category_closed") {
			t.Errorf("%s: %v %s", action, sent, answer)
		}
	}
	if rig.onGrant() != 1 || rig.onRelay() != 1 {
		t.Errorf("the followers didn't reach their tool once each way: grant %d, relay %d", rig.onGrant(), rig.onRelay())
	}
}

// Invariant: a look at a person's own address book runs inside the Card's count, is counted, and stops when it's spent
// Category: authority
// Attack: once it runs with no question it runs without end, or it runs where planque isn't there to leave a way in out
// Refused: with a count of two, two looks on planque's connection reach the tool and the third doesn't; on a connection that
// isn't planque's it's closed, as before
func TestAnAddressBookRunsInsideTheCardsCount(t *testing.T) {
	rig := newLookRig(t, 2, look{"GMAIL_SEARCH_PEOPLE", "search_people", `"query":{"type":"string"}`})
	find := func(action string) (bool, string) { return rig.call(action, map[string]any{"query": "the plumber"}) }
	if sent, answer := find("search_people_verify"); sent || !strings.Contains(answer, "mandate_category_closed") {
		t.Errorf("on another connection it should be closed: %v %s", sent, answer)
	}
	for n := 1; n <= 2; n++ {
		if sent, answer := find("search_people"); !sent || rig.onGrant() != n {
			t.Fatalf("look %d inside the count: %v, %d reached the tool: %s", n, sent, rig.onGrant(), answer)
		}
	}
	if sent, answer := find("search_people"); sent || rig.onGrant() != 2 || strings.Contains(answer, "mandate_category_closed") {
		t.Errorf("a look past the count: %v, %d reached the tool: %s", sent, rig.onGrant(), answer)
	}
	if rig.onRelay() != 0 {
		t.Errorf("%d reached the tool on another connection", rig.onRelay())
	}
}
