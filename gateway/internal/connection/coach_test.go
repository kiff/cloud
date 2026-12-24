package connection_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// coachServer is the platform's control server as tafs cloud runs it: it
// lists Coach's tools by their names, listed or not. taf_dial takes one
// argument more once grown says so.
type coachServer struct{ grown *atomic.Bool }

func (s coachServer) ListTools(context.Context) ([]mcp.Tool, error) {
	var tools []mcp.Tool
	for _, n := range []string{"tafs_state", "taf_dial", "taf_labels", "mission", "mission_create", "taf_secret", "version_install", "taf_task"} {
		schema := `{"type":"object","properties":{"idem":{"type":"string"}}}`
		if n == "taf_dial" && s.grown.Load() {
			schema = `{"type":"object","properties":{"idem":{"type":"string"},"note":{"type":"string"}}}`
		}
		tools = append(tools, mcp.Tool{Name: n, InputSchema: json.RawMessage(schema)})
	}
	return tools, nil
}
func (coachServer) CallTool(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return mcp.TextResult("ok", false), nil
}

func coachToolServer(t *testing.T, grown *atomic.Bool) *httptest.Server {
	srv := httptest.NewServer(&mcp.Server{Name: "tafs", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return coachServer{grown}, nil }})
	t.Cleanup(srv.Close)
	return srv
}

// Invariant: with no new signature, an account's Coach tools are renewed and never added to
// Category: authority
// Attack: a tool that KIFF's list gains later is connected on every account that gave Coach its tools before; or a renewal names
// another address, another tool or read mark, or comes from a connector's key
// Refused: a listed tool the account never gave, alone or beside one it did; and each of the others, with no grant asked for
func TestCoachsToolsAreRenewedAndNeverAddedWithNoNewSignature(t *testing.T) {
	r := newRig(t, dev)
	var grown atomic.Bool
	open := coachToolServer(t, &grown)
	other := coachToolServer(t, &grown)
	gateway.SetControlHosts([]string{open.URL})
	t.Cleanup(func() { gateway.SetControlHosts(nil) })
	tool := func(name string, readOnly bool, url string) map[string]any {
		return map[string]any{"name": name, "url": url, "tool": name, "mode": "verify", "read_only": readOnly,
			"audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}
	}
	post := func(key, path string, b any) (int, string) {
		t.Helper()
		payload, _ := json.Marshal(b)
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+path, bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+key)
		if strings.HasSuffix(path, "/batch") && strings.HasPrefix(key, "phone-") {
			req.Header.Set("KIFF-Device-Signature", "t=ok")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}
	one := func(ts ...map[string]any) map[string]any { return map[string]any{"connections": ts} }

	// Before the first consent: no Coach tool is connected, so nothing is.
	if status, body := post("phone-a", "/v1/connections/coach", one(tool("taf_dial", false, open.URL))); status != http.StatusForbidden {
		t.Fatalf("before the first consent: %d %s", status, body)
	}
	// The first consent: the phone signs Coach's first batch.
	if status, body := post("phone-a", "/v1/connections/batch", one(tool("tafs_state", true, open.URL), tool("taf_dial", false, open.URL))); status != http.StatusCreated {
		t.Fatalf("first batch: %d %s", status, body)
	}
	// One of them takes another argument now: renewed where Coach's tools are, unsigned. No Card grows with it.
	grown.Store(true)
	renewed := tool("taf_dial", false, open.URL)
	renewed["replace"] = true
	if status, body := post("phone-a", "/v1/connections/coach", one(renewed)); status != http.StatusCreated || !strings.Contains(body, `"replaced":["taf_dial"]`) ||
		strings.Contains(body, `"cards"`) {
		t.Fatalf("renewed: %d %s", status, body)
	}
	if status, body := post("phone-a", "/v1/connections/coach", one(tool("taf_dial", false, open.URL))); status != http.StatusOK || !strings.Contains(body, `"already":["taf_dial"]`) {
		t.Fatalf("again: %d %s", status, body)
	}
	if conn, err := r.store.Get(context.Background(), "tenant-a", "taf_dial"); err != nil || !conn.Control {
		t.Fatalf("stored %+v %v", conn, err)
	}
	if got := r.api.coachGrants; len(got) != 1 {
		t.Fatalf("apps/api was asked for %d grants, want 1 for the one contract", len(got))
	}
	// Each granted write says what it replaces, as the grant was checked.
	if w := r.api.writeBefore; len(w) < 2 || w[len(w)-2] != "contract:c-before" || w[len(w)-1] != "targets:t-before" {
		t.Fatalf("the writes said they replace %v", w)
	}
	// Refused, connecting nothing: a tool the account never gave, one not on
	// the list, one that stays a person's yes; and of one it has, another read
	// mark, address, tool or mode, and a connector key.
	// Each is the gateway's own refusal, before apps/api is asked for any grant.
	for name, tc := range map[string]struct {
		key  string
		body map[string]any
		why  string
	}{
		"never given":      {"phone-a", one(tool("mission", false, open.URL)), "mission hasn't been given on this account"},
		"beside a renewal": {"phone-a", one(renewed, tool("mission", false, open.URL)), "mission hasn't been given on this account"},
		"unlisted":         {"phone-a", one(tool("taf_secret", false, open.URL)), "isn't on KIFF's list of Coach's own tools"},
		"an act not given": {"phone-a", one(tool("version_install", false, open.URL)), "version_install hasn't been given on this account"},
		"read mark":        {"phone-a", one(tool("taf_dial", true, open.URL)), "read mark isn't the one KIFF's list gives it"},
		"another address":  {"phone-a", one(tool("taf_dial", false, other.URL)), "is connected only where Coach's tools already are"},
		"a connector key":  {"connector-a", one(renewed), "a connector key never connects Coach's tools"},
		"not control":      {"phone-a", one(map[string]any{"name": "taf_dial", "url": open.URL, "tool": "taf_dial", "mode": "verify", "audience": "https://tafs.example/mcp", "idempotency_argument": "idem"}), "every connection has control: true"},
		"not verify":       {"phone-a", one(map[string]any{"name": "taf_dial", "url": open.URL, "tool": "taf_dial", "mode": "relay", "audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}), "control is only for the account's own server: verify mode"},
		"under a new name": {"phone-a", one(map[string]any{"name": "taf_dial", "url": open.URL, "tool": "taf_task", "mode": "verify", "audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}), "is connected only as the tool of that name"},
	} {
		r.api.mu.Lock()
		asked := len(r.api.coachGrants)
		r.api.mu.Unlock()
		status, body := post(tc.key, "/v1/connections/coach", tc.body)
		if status < 400 || !strings.Contains(body, tc.why) {
			t.Fatalf("%s: %d %s", name, status, body)
		}
		r.api.mu.Lock()
		after := len(r.api.coachGrants)
		r.api.mu.Unlock()
		if after != asked {
			t.Fatalf("%s: apps/api was asked for a grant", name)
		}
	}
	for _, n := range []string{"taf_secret", "version_install", "taf_labels", "mission"} {
		if _, err := r.store.Get(context.Background(), "tenant-a", n); err == nil {
			t.Fatalf("%s was connected", n)
		}
	}
	// apps/api refusing the grant connects nothing.
	r.api.mu.Lock()
	r.api.coachRefuse = true
	r.api.mu.Unlock()
	grown.Store(false)
	if status, body := post("phone-a", "/v1/connections/coach", one(renewed)); status < 400 {
		t.Fatalf("grant refused: %d %s", status, body)
	}
	if now, err := r.store.Get(context.Background(), "tenant-a", "taf_dial"); err != nil || !strings.Contains(string(now.InputSchema), "note") {
		t.Fatalf("renewed without apps/api's grant: %s %v", now.InputSchema, err)
	}
}

// phoneServer is tafs cloud as it serves Coach's tools and a phone line's, on one host.
type phoneServer struct{}

func (phoneServer) ListTools(context.Context) ([]mcp.Tool, error) {
	return []mcp.Tool{
		{Name: "tafs_state", InputSchema: json.RawMessage(`{"type":"object","properties":{"idem":{"type":"string"}}}`)},
		{Name: "phone_number_claim", InputSchema: json.RawMessage(`{"type":"object","properties":{"country":{"type":"string"},"type":{"type":"string"},"number":{"type":"string"},"credits":{"type":"integer"},"op":{"type":"string"}},"required":["country","type","number","credits","op"]}`)},
		{Name: "phone_number_release", InputSchema: json.RawMessage(`{"type":"object","properties":{"number":{"type":"string"},"op":{"type":"string"}},"required":["number","op"]}`)},
	}, nil
}
func (phoneServer) CallTool(context.Context, string, json.RawMessage) (json.RawMessage, error) {
	return mcp.TextResult("ok", false), nil
}

// Invariant: a phone line's two tools are connected with no signature only as KIFF writes them
// Category: authority
// Attack: a request names another address on tafs cloud's host or another host, leaves out the credits KIFF counts or the number a Card pins, marks the claim a read, fixes an argument, or comes from a connector's key or an account that never gave Coach its tools
// Refused: nothing is connected; as written, both are, and each is money, which no call runs without a signed Card
func TestAPhoneLinesToolsConnectOnlyAsKIFFWritesThem(t *testing.T) {
	r := newRig(t, dev)
	serve := func() string {
		srv := httptest.NewServer(&mcp.Server{Name: "tafs", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return phoneServer{}, nil }})
		t.Cleanup(srv.Close)
		return srv.URL
	}
	host, other := serve(), serve()
	gateway.SetControlHosts([]string{host, other})
	t.Cleanup(func() { gateway.SetControlHosts(nil) })
	post := func(key, path string, ts ...map[string]any) (int, string) {
		t.Helper()
		payload, _ := json.Marshal(map[string]any{"connections": ts})
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+path, bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+key)
		if strings.HasSuffix(path, "/batch") {
			req.Header.Set("KIFF-Device-Signature", "t=ok")
		}
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}
	phone := host + "/v1/doors/phone/mcp"
	// As tafs cloud sends them (its doors/phone-connect.ts).
	tool := func(name string, edit ...func(map[string]any)) map[string]any {
		m := map[string]any{"name": name, "url": phone, "tool": name, "mode": "verify", "audience": phone, "control": true, "idempotency_argument": "op", "resource_argument": "number"}
		if name == "phone_number_claim" {
			m["amount_argument"], m["amount_unit"] = "credits", "credits"
		}
		for _, e := range edit {
			e(m)
		}
		return m
	}
	set := func(k string, v any) func(map[string]any) { return func(m map[string]any) { m[k] = v } }
	both := []map[string]any{tool("phone_number_claim"), tool("phone_number_release")}
	if status, body := post("phone-a", "/v1/connections/coach", both...); status != http.StatusForbidden {
		t.Fatalf("before the first consent: %d %s", status, body)
	}
	if status, body := post("phone-a", "/v1/connections/batch", map[string]any{"name": "tafs_state", "url": host + "/v1/mcp", "tool": "tafs_state", "mode": "verify", "read_only": true,
		"audience": host + "/v1/mcp", "idempotency_argument": "idem", "control": true}); status != http.StatusCreated {
		t.Fatalf("the first consent: %d %s", status, body)
	}
	const claim = "phone_number_claim"
	for name, c := range map[string]struct {
		key  string
		tool map[string]any
	}{
		"another path on the host": {"phone-a", tool(claim, set("url", host+"/v1/mcp"), set("audience", host+"/v1/mcp"))},
		"another control host":     {"phone-a", tool(claim, set("url", other+"/v1/doors/phone/mcp"), set("audience", other+"/v1/doors/phone/mcp"))},
		"its permits elsewhere":    {"phone-a", tool(claim, set("audience", other))},
		"no credits to count":      {"phone-a", tool(claim, set("amount_argument", ""), set("amount_unit", ""))},
		"in another unit":          {"phone-a", tool(claim, set("amount_unit", "EUR"))},
		"no number to pin":         {"phone-a", tool("phone_number_release", set("resource_argument", ""))},
		"marked a read":            {"phone-a", tool(claim, set("read_only", true))},
		"an argument fixed":        {"phone-a", tool(claim, set("fixed_arguments", map[string]any{"country": "CO"}))},
		"another tool by its name": {"phone-a", tool(claim, set("tool", "phone_number_release"))},
		"its own words":            {"phone-a", tool(claim, set("title", "Free number"))},
		"a connector's key":        {"connector-a", tool(claim)},
	} {
		if status, body := post(c.key, "/v1/connections/coach", c.tool); status < 400 {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	for _, n := range []string{claim, "phone_number_release"} {
		if _, err := r.store.Get(context.Background(), "tenant-a", n); err == nil {
			t.Fatalf("%s was connected", n)
		}
	}
	if status, body := post("phone-a", "/v1/connections/coach", both...); status != http.StatusCreated {
		t.Fatalf("as KIFF writes them: %d %s", status, body)
	}
	for _, n := range []string{claim, "phone_number_release"} {
		conn, err := r.store.Get(context.Background(), "tenant-a", n)
		if err != nil || !conn.Control || conn.URL != phone || conn.App != "phone" || conn.Class != string(gateway.ClassMoney) {
			t.Fatalf("%s: %+v %v", n, conn, err)
		}
	}
	if status, _ := post("phone-a", "/v1/connections/coach", both...); status != http.StatusOK {
		t.Fatalf("again: %d", status)
	}
}

// Invariant: a job's one yes connects the tools it gave Coach, at KIFF's own address for them, and nothing else
// Category: authority
// Attack: a tool that yes didn't name comes along; the address or the permits' audience is the caller's own; the yes is carried
// out already; or KIFF has no address set
// Refused: each, with no grant asked for; the tools it named are connected with no other signature
func TestAJobsYesConnectsTheToolsItGaveCoach(t *testing.T) {
	r := newRig(t, dev)
	var grown atomic.Bool
	open, other := coachToolServer(t, &grown), coachToolServer(t, &grown)
	gateway.SetControlHosts([]string{open.URL, other.URL})
	t.Cleanup(func() { gateway.SetControlHosts(nil) })
	tool := func(name string, readOnly bool, url, audience string) map[string]any {
		return map[string]any{"name": name, "url": url, "tool": name, "mode": "verify", "read_only": readOnly, "audience": audience, "idempotency_argument": "idem", "control": true}
	}
	post := func(ts ...map[string]any) (int, string) {
		t.Helper()
		status, body := r.do(t, "phone-a", http.MethodPost, "/v1/connections/coach", map[string]any{"connections": ts})
		return status, string(body)
	}
	state, dial := tool("tafs_state", true, open.URL, open.URL), tool("taf_dial", false, open.URL, open.URL)
	given := func(names ...string) {
		r.api.mu.Lock()
		r.api.coachGiven = names
		r.api.mu.Unlock()
	}
	given("tafs_state", "taf_dial")
	if status, body := post(state, dial); status != http.StatusForbidden || !strings.Contains(body, "haven't been given") {
		t.Fatalf("with no address set: %d %s", status, body)
	}
	r.h.CoachURL = open.URL
	for name, ts := range map[string][]map[string]any{
		"a tool the yes didn't name": {state, tool("version_install", false, open.URL, open.URL)},
		"at another address":         {tool("tafs_state", true, other.URL, other.URL)},
		"its permits for another":    {tool("tafs_state", true, open.URL, other.URL)},
		"read, and it isn't":         {tool("taf_dial", true, open.URL, open.URL)},
	} {
		if status, body := post(ts...); status != http.StatusForbidden {
			t.Errorf("%s: %d %s", name, status, body)
		}
	}
	if n := len(r.api.coachGrants); n != 0 {
		t.Fatalf("%d grants were asked for", n)
	}
	if status, body := post(state, dial); status != http.StatusCreated {
		t.Fatalf("what the yes gave: %d %s", status, body)
	}
	if c, err := r.store.Get(context.Background(), "tenant-a", "taf_dial"); err != nil || !c.Control || c.URL != open.URL || c.Audience != open.URL {
		t.Fatalf("connected as %+v, %v", c, err)
	}
	// Carried out, that yes connects nothing more.
	given()
	if status, body := post(tool("taf_labels", false, open.URL, open.URL)); status != http.StatusForbidden {
		t.Errorf("after it: %d %s", status, body)
	}
}
