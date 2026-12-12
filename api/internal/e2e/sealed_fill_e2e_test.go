package e2e

import (
	"context"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/testdb"
)

// A browser act that fills a sign-in saved in the owner's Chrome waits for
// the owner, whatever the Card: the gateway first has the page described
// (planque's browse_open, its signed block kept on the hold), and the call is
// held as sealed_fill. The owner's phone allows it once, with its release:
// an allow without one, or with a seal the phone didn't sign, is refused,
// and the call, asked again, is still held and never reaches the tool. Once
// allowed, the call asked again reaches the tool once, carrying the phone's
// release in KIFF-Sealed-Release, and a third ask sends nothing more. The
// same fill runs through planque's relay and through a connection that
// isn't a relay.
func TestASealedFillIsAllowedOnlyWithThePhonesRelease(t *testing.T) {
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
	apiBin := build(t, bins, filepath.Join(root, "api"), "cmd/api", "-tags", "e2e")
	gwBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/gateway")
	toolBin := build(t, bins, filepath.Join(root, "gateway"), "cmd/testtool")

	_, tenantID := newTenant(t, ctx, dbURL)
	owner := "e2e-owner-" + strings.ToLower(tenantID)

	// planque's step key, as the api is told it in an e2e build: what signs
	// the stand-in's describe blocks.
	k, _ := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	priv, _ := x509.MarshalPKCS8PrivateKey(k)
	pub, _ := x509.MarshalPKIXPublicKey(&k.PublicKey)
	tools := filepath.Join(t.TempDir(), "tools.json")
	if err := os.WriteFile(tools, []byte(`[{"name":"browse_act","inputSchema":{"type":"object","properties":{"url":{"type":"string"},"read":{"type":"string"},"op":{"type":"string"},"steps":{"type":"array","items":{"type":"object"}}}}}]`), 0o600); err != nil {
		t.Fatal(err)
	}
	stand := func(addr string, extra ...string) {
		args := append([]string{"-addr", addr, "-checkout-key", base64.RawURLEncoding.EncodeToString(priv), "-tenant", tenantID, "-tools", tools}, extra...)
		start(t, toolBin, nil, "http://"+addr+"/calls", args...)
	}
	// The stand-in planque, behind its transport credential, and another
	// server, not a relay, serving the same two tools.
	relay, direct := freeAddr(t), freeAddr(t)
	stand(relay, "-token", relayToken)
	stand(direct)
	relayURL := "http://" + relay + "/mcp/" + tenantID + "/grt_e2e"

	apiAddr, gwAddr := freeAddr(t), freeAddr(t)
	start(t, apiBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_AUTH_PROVIDER=stub", "KIFF_STUB_SUBJECTS=" + owner, "KIFF_DEMO_TENANT_ID=" + tenantID,
		"KIFF_GATEWAY_VERIFY_KEYS=" + gatewayCallKey.Public().String(), "KIFF_PERMIT_SIGNING_KEY=e2e-1:" + seed(), "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text",
		"KIFF_E2E_PLANQUE_STEP_KEY=" + base64.RawURLEncoding.EncodeToString(pub)}, "http://"+apiAddr+"/healthz", "-addr", apiAddr)
	start(t, gwBin, []string{"KIFF_DATABASE_URL=" + dbURL, "KIFF_GATEWAY_SIGNING_KEY=" + gatewayCallSeed, "KIFF_GATEWAY_CREDENTIAL_KEYS=e2e:" + base64.StdEncoding.EncodeToString(func() []byte { b := make([]byte, 32); _, _ = rand.Read(b); return b }()), "KIFF_API_URL=http://" + apiAddr,
		"KIFF_GATEWAY_ALLOW_PRIVATE_TOOLS=true", "KIFF_PLANQUE_URLS=" + relayURL, "KIFF_LOG_FORMAT=text"}, "http://"+gwAddr+"/healthz", "-addr", gwAddr)
	api, gw := "http://"+apiAddr, "http://"+gwAddr

	key := func(body map[string]any) string {
		code, out := call(t, http.MethodPost, api+"/v1/keys", owner, body)
		if code != http.StatusCreated && code != http.StatusOK {
			t.Fatalf("mint key %v: %d %v", body, code, out)
		}
		return out["plaintext"].(string)
	}
	agentKey := key(map[string]any{"label": "agent", "agent_id": "agt_signin", "roles": []string{"gateway_agent"}})
	connector := key(map[string]any{"label": "relay", "roles": []string{"connector"}})
	for _, c := range []struct {
		by   string
		conn map[string]any
	}{
		{connector, map[string]any{"name": "act_relay", "url": relayURL, "tool": "browse_act", "mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "op", "app": "browser"}},
		{connector, map[string]any{"name": "open_relay", "url": relayURL, "tool": "browse_open", "mode": "relay", "credential": relayToken, "audience": relayURL, "idempotency_argument": "planque_op", "app": "browser"}},
		{owner, map[string]any{"name": "act_direct", "url": "http://" + direct + "/", "tool": "browse_act", "mode": "verify", "audience": "http://" + direct + "/", "idempotency_argument": "op", "app": "browser"}},
		{owner, map[string]any{"name": "open_direct", "url": "http://" + direct + "/", "tool": "browse_open", "mode": "verify", "audience": "http://" + direct + "/", "idempotency_argument": "planque_op", "app": "browser"}},
	} {
		if code, out := call(t, http.MethodPost, gw+"/v1/connections", c.by, c.conn); code != http.StatusCreated {
			t.Fatalf("connect %s: %d %v", c.conn["name"], code, out)
		}
	}
	// A Card with room for every act and open, each opened for what KIFF
	// can't class here (irreversible, as a sealed fill always submits): the
	// fill waits for the owner anyway.
	opens := []map[string]any{{"class": "irreversible"}}
	if code, out := issueCard(t, api, owner, tenantID, map[string]any{"id": "card-signin", "subject": "agt_signin", "domain": "gateway",
		"grants": []map[string]any{{"action": "act_relay", "opens": opens}, {"action": "open_relay", "opens": opens},
			{"action": "act_direct", "opens": opens}, {"action": "open_direct", "opens": opens}},
		"aggregates": []map[string]any{{"quantity": "count", "limit": 50, "window": "calendar_day"}}}); code != http.StatusCreated && code != http.StatusOK {
		t.Fatalf("issue the Card: %d %v", code, out)
	}
	phone := ownerPhoneOf(t, api, owner)

	// fills are the fills that reached a stand-in, each with its release.
	fills := func(addr string) []string {
		t.Helper()
		resp, err := http.Get("http://" + addr + "/sealed")
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var s struct{ Releases []string }
		_ = json.NewDecoder(resp.Body).Decode(&s)
		return s.Releases
	}
	fill := func(tool, op string) (map[string]any, string) {
		t.Helper()
		code, out := call(t, http.MethodPost, gw+"/mcp", agentKey, map[string]any{"jsonrpc": "2.0", "id": 1, "method": "tools/call",
			"params": map[string]any{"name": tool, "arguments": map[string]any{"url": "https://shop.example/login", "read": "rd_e2e_1", "op": op,
				"steps": []any{map[string]any{"saved": []any{map[string]any{"ref": "e3", "part": "username"}, map[string]any{"ref": "e4", "part": "password"}}}}}}})
		raw, _ := json.Marshal(out)
		res, _ := out["result"].(map[string]any)
		meta, _ := res["_meta"].(map[string]any)
		kiff, _ := meta["dev.kiff/call"].(map[string]any)
		if code != http.StatusOK || res == nil {
			t.Fatalf("%s: %d %s", tool, code, raw)
		}
		return kiff, string(raw)
	}
	// The phone's answer: approve-once, signed with its approval key over the
	// hold and the block it drew, with release (none if nil).
	allow := func(id string, av int, browserSHA string, release json.RawMessage) (int, map[string]any) {
		t.Helper()
		a := auth.Answer{TenantID: tenantID, ExceptionID: id, Answer: "approve-once", AccountingVersion: av,
			SignedAt: time.Now().UTC().Format(time.RFC3339), BrowserSHA256: browserSHA}
		sum := sha256.Sum256(a.Message())
		sig, _ := ecdsa.SignASN1(rand.Reader, phone.approval, sum[:])
		body := map[string]any{"signature": map[string]any{"signed_at": a.SignedAt, "value": base64.StdEncoding.EncodeToString(sig)}}
		if release != nil {
			body["release"] = release
		}
		return call(t, http.MethodPost, api+"/v1/me/card-exceptions/"+id+"/approve-once", phone.token, body)
	}
	// release is the phone's release v2 for the block's fields, one seal each.
	// signed false carries, in the first field, a seal the phone didn't sign.
	release := func(block map[string]any, signed bool) json.RawMessage {
		t.Helper()
		rf, _ := block["release_fields"].(map[string]any)
		blockFields, _ := rf["fields"].([]any)
		var fields []map[string]any
		var seals []string
		for _, f := range blockFields {
			bf := f.(map[string]any)
			seal := make([]byte, 120)
			_, _ = rand.Read(seal)
			sum := sha256.Sum256(seal)
			fields = append(fields, map[string]any{"field_ref": bf["field_ref"], "part": bf["part"], "seal_sha256": base64.RawURLEncoding.EncodeToString(sum[:])})
			seals = append(seals, base64.RawURLEncoding.EncodeToString(seal))
		}
		if !signed {
			other := make([]byte, 120)
			_, _ = rand.Read(other)
			seals[0] = base64.RawURLEncoding.EncodeToString(other)
		}
		nonce := make([]byte, 16)
		_, _ = rand.Read(nonce)
		b, err := json.Marshal(map[string]any{"v": 2, "chrome_id": rf["chrome_id"], "op": rf["op"], "origin": rf["origin"], "read_id": rf["read_id"],
			"fields": fields, "nonce": base64.RawURLEncoding.EncodeToString(nonce), "exp": time.Now().Add(time.Minute).UnixMilli(),
			"sig": "e2e-phone-signature", "seals": seals})
		if err != nil {
			t.Fatal(err)
		}
		return b
	}

	for _, c := range []struct{ name, act, addr string }{
		{"through planque's relay", "act_relay", relay},
		{"through a connection that isn't a relay", "act_direct", direct},
	} {
		t.Run(c.name, func(t *testing.T) {
			op := "op-signin-" + c.act
			before := len(fills(c.addr))

			// Held as sealed_fill, with the block the page was shown in.
			if kiff, raw := fill(c.act, op); kiff["state"] != "held" {
				t.Fatalf("the fill wasn't held: %s", raw)
			}
			code, page := call(t, http.MethodGet, api+"/v1/me/card-exceptions?status=held", owner, nil)
			items, _ := page["exceptions"].([]any)
			var hold map[string]any
			for _, it := range items {
				if e := it.(map[string]any); e["action"] == c.act {
					hold = e
				}
			}
			if code != http.StatusOK || hold == nil {
				t.Fatalf("the hold: %d %v", code, page)
			}
			sealed := false
			breaches, _ := hold["breaches"].([]any)
			for _, b := range breaches {
				if b.(map[string]any)["owner_ask"] == "sealed_fill" {
					sealed = true
				}
			}
			id, _ := hold["id"].(string)
			av := 0
			if v, ok := hold["accounting_version"].(float64); ok {
				av = int(v)
			}
			block, _ := hold["browser"].(map[string]any)
			browserSHA, _ := hold["browser_sha256"].(string)
			if !sealed || block == nil || browserSHA == "" {
				t.Fatalf("not held as sealed_fill with its block: %v", hold)
			}

			// An allow without a release, and one whose seal the phone
			// didn't sign: refused, and the fill asked again is still held.
			for _, bad := range []struct {
				what    string
				release json.RawMessage
			}{{"no release", nil}, {"a seal the phone didn't sign", release(block, false)}} {
				code, out := allow(id, av, browserSHA, bad.release)
				if code != http.StatusBadRequest || out["error"] != "release_required" {
					t.Errorf("an allow with %s: %d %v", bad.what, code, out)
				}
			}
			if kiff, raw := fill(c.act, op); kiff["state"] != "held" {
				t.Errorf("after the refused allows, the fill wasn't held: %s", raw)
			}
			if got := fills(c.addr); len(got) != before {
				t.Fatalf("a fill reached the tool before it was allowed: %d, was %d", len(got), before)
			}

			// Allowed with the phone's release: the fill asked again
			// reaches the tool once, carrying that release.
			sent := release(block, true)
			if code, out := allow(id, av, browserSHA, sent); code != http.StatusOK {
				t.Fatalf("the phone's allow: %d %v", code, out)
			}
			if kiff, raw := fill(c.act, op); kiff["state"] == "held" || kiff["state"] == "refused" || kiff["sent"] == "no" {
				t.Fatalf("the allowed fill: %s", raw)
			}
			got := fills(c.addr)
			if len(got) != before+1 {
				t.Fatalf("the tool got %d fills, want one more than %d", len(got), before)
			}
			// KIFF keeps the release as JSON (jsonb), which writes its
			// bytes anew: the header is the same JSON, value for value.
			header, err := base64.RawURLEncoding.DecodeString(got[before])
			var want, have any
			if err != nil || json.Unmarshal(sent, &want) != nil || json.Unmarshal(header, &have) != nil || !reflect.DeepEqual(want, have) {
				t.Fatalf("KIFF-Sealed-Release isn't the phone's release:\n got %s\nwant %s", header, sent)
			}

			// Asked a third time: nothing more reaches the tool.
			_, _ = fill(c.act, op)
			if n := len(fills(c.addr)); n != before+1 {
				t.Errorf("the fill reached the tool %d times", n-before)
			}
		})
	}
}
