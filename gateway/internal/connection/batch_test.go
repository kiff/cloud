package connection_test

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"reflect"
	"strconv"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/connection"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// countingLister counts the listings of remote servers' tools.
type countingLister struct {
	next connection.Lister
	n    int
}

func (c *countingLister) ListTools(ctx context.Context, url, bearer string) ([]mcp.RemoteTool, error) {
	c.n++
	return c.next.ListTools(ctx, url, bearer)
}

// The owner's phone connects Coach's tools on the account's control server in
// one signed request (batch connections). Each is checked as one alone; they're
// made in one change, so a contract KIFF refuses connects none; the same
// batch again leaves them as they are; and every one is a tool that requires
// a Card, so until the owner signs Coach's Cards no call on them is allowed.
func TestPhoneConnectsCoachsToolsInOneBatch(t *testing.T) {
	r := newRig(t, dev)
	open := openToolServer(t)
	controlServers(t, open.URL)
	tool := func(name string, readOnly bool) map[string]any {
		return map[string]any{"name": name, "url": open.URL, "tool": "refund", "mode": "verify", "read_only": readOnly,
			"audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}
	}
	batch := map[string]any{"connections": []any{tool("taf_task", false), tool("taf_read", true)}}
	post := func(key, sig string, b any) (int, string) {
		t.Helper()
		payload, _ := json.Marshal(b)
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+"/v1/connections/batch", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer "+key)
		if sig != "" {
			req.Header.Set(kiffapi.DeviceSignatureHeader, sig)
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
	// Attack: unsigned, or carrying a vendor's tool alongside.
	if status, body := post("phone-a", "", batch); status != http.StatusForbidden {
		t.Fatalf("unsigned: %d %s", status, body)
	}
	vendor := map[string]any{"connections": []any{tool("taf_task", false), map[string]any{"name": "issue_refund", "url": r.tool.URL, "tool": "refund", "credential": toolSecret}}}
	if status, body := post("phone-a", "t=ok", vendor); status != http.StatusBadRequest {
		t.Fatalf("a vendor's tool in the batch: %d %s", status, body)
	}
	// KIFF refuses the contract: neither tool is connected.
	r.api.mu.Lock()
	r.api.fail = true
	r.api.mu.Unlock()
	if status, body := post("owner-a", "", batch); status == http.StatusCreated {
		t.Fatalf("connected although the contract failed: %s", body)
	}
	r.api.mu.Lock()
	r.api.fail = false
	r.api.mu.Unlock()
	if conns, _ := r.store.List(context.Background(), "tenant-a"); len(conns) != 0 {
		t.Fatalf("a failed batch left %d tools", len(conns))
	}
	// The owner's phone, signed once: both are connected, a person's, and
	// their server is listed once for the batch.
	lists := &countingLister{next: r.h.Remote}
	r.h.Remote = lists
	status, body := post("phone-a", "t=ok", batch)
	if lists.n != 1 {
		t.Fatalf("the server was listed %d times for one batch, want once", lists.n)
	}
	if status != http.StatusCreated || !strings.Contains(body, `"connected":["taf_task","taf_read"]`) {
		t.Fatalf("signed batch: %d %s", status, body)
	}
	for _, name := range []string{"taf_task", "taf_read"} {
		conn, err := r.store.Get(context.Background(), "tenant-a", name)
		if err != nil || !conn.Control || conn.CreatedBy != "" {
			t.Fatalf("%s stored %+v %v", name, conn, err)
		}
	}
	// No Card yet: every tool in the contract requires one, so KIFF
	// refuses its calls until the owner signs Coach's Cards.
	contract := r.api.applied["phone-a"]
	if n := strings.Count(contract, "requires_authority: true"); n != 2 {
		t.Fatalf("%d tools require a Card, want 2:\n%s", n, contract)
	}
	// The same batch again: nothing changes.
	if status, body := post("owner-a", "", batch); status != http.StatusOK || !strings.Contains(body, `"already":["taf_task","taf_read"]`) {
		t.Fatalf("again: %d %s", status, body)
	}
	// A name already connected on other terms refuses the whole batch.
	other := tool("taf_task", true)
	if status, body := post("owner-a", "", map[string]any{"connections": []any{other, tool("taf_stop", false)}}); status != http.StatusConflict {
		t.Fatalf("other terms: %d %s", status, body)
	}
	if _, err := r.store.Get(context.Background(), "tenant-a", "taf_stop"); err == nil {
		t.Fatal("a refused batch connected taf_stop")
	}
	// Twice in one batch, or none.
	if status, _ := post("owner-a", "", map[string]any{"connections": []any{tool("taf_x", false), tool("taf_x", false)}}); status != http.StatusBadRequest {
		t.Fatalf("a name twice: %d", status)
	}
	if status, _ := post("owner-a", "", map[string]any{"connections": []any{}}); status != http.StatusBadRequest {
		t.Fatalf("an empty batch: %d", status)
	}
}

// A batch takes a name over with replace only from the account's own control
// server (tafs cloud's tools left at an address it no longer has): replaced
// in the same change as the rest. A vendor's tool is never replaced this way.
func TestBatchReplacesOnlyTheControlServersOwnTools(t *testing.T) {
	r := newRig(t, dev)
	oldServer, newServer, offPlatform := openToolServer(t), openToolServer(t), openToolServer(t)
	// The platform's control servers: a batch connects, and a replace takes a name over, only onto one of them.
	controlServers(t, oldServer.URL, newServer.URL)
	tool := func(url string, replace bool) map[string]any {
		return map[string]any{"name": "taf_task", "url": url, "tool": "refund", "mode": "verify",
			"audience": url + "/mcp", "idempotency_argument": "idem", "control": true, "replace": replace}
	}
	post := func(b any) (int, string) {
		t.Helper()
		payload, _ := json.Marshal(b)
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+"/v1/connections/batch", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer owner-a")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}
	one := func(c map[string]any) map[string]any { return map[string]any{"connections": []any{c}} }
	if status, body := post(one(tool(oldServer.URL, false))); status != http.StatusCreated {
		t.Fatalf("first: %d %s", status, body)
	}
	// At the new address without replace: refused, as before.
	if status, body := post(one(tool(newServer.URL, false))); status != http.StatusConflict {
		t.Fatalf("without replace: %d %s", status, body)
	}
	// Onto a server that isn't the platform's, with replace or without: refused,
	// and the tool stays where it was, whatever the batch calls itself
	// (control: true is the batch's own word).
	if status, body := post(one(tool(offPlatform.URL, false))); status != http.StatusForbidden {
		t.Fatalf("a new tool on a server off the platform: %d %s", status, body)
	}
	if status, body := post(one(tool(offPlatform.URL, true))); status != http.StatusForbidden {
		t.Fatalf("replace onto a server off the platform: %d %s", status, body)
	}
	if conn, err := r.store.Get(context.Background(), "tenant-a", "taf_task"); err != nil || conn.URL != oldServer.URL {
		t.Fatalf("after an off-platform replace: %+v %v", conn, err)
	}
	// With replace: taken over, at the new address.
	status, body := post(one(tool(newServer.URL, true)))
	if status != http.StatusCreated || !strings.Contains(body, `"replaced":["taf_task"]`) {
		t.Fatalf("replace: %d %s", status, body)
	}
	if conn, err := r.store.Get(context.Background(), "tenant-a", "taf_task"); err != nil || conn.URL != newServer.URL || !conn.Control {
		t.Fatalf("after replace: %+v %v", conn, err)
	}
	// A vendor's tool under one of the names: never replaced.
	vendor := map[string]any{"name": "issue_refund", "url": r.tool.URL, "tool": "refund", "credential": toolSecret}
	payload, _ := json.Marshal(vendor)
	req, _ := http.NewRequest(http.MethodPost, r.srv.URL+"/v1/connections", bytes.NewReader(payload))
	req.Header.Set("Authorization", "Bearer owner-a")
	if resp, err := http.DefaultClient.Do(req); err != nil || resp.StatusCode != http.StatusCreated {
		t.Fatalf("the vendor's tool: %v %v", resp, err)
	}
	takeover := tool(newServer.URL, true)
	takeover["name"] = "issue_refund"
	if status, body := post(one(takeover)); status != http.StatusConflict {
		t.Fatalf("replacing a vendor's tool: %d %s", status, body)
	}
	if conn, _ := r.store.Get(context.Background(), "tenant-a", "issue_refund"); conn.Control || conn.URL != r.tool.URL {
		t.Fatalf("the vendor's tool changed: %+v", conn)
	}
}

// A control server's tool KIFF keeps with an older schema than its server now
// lists (an argument added since) is replaced when the batch asks to replace
// it: kept as "already", the batch connected nothing and the phone asked to
// give Coach its tools forever. Without replace, or once the schema matches,
// it's left as it is.
func TestBatchReplaceTakesTheServersNewSchema(t *testing.T) {
	r := newRig(t, dev)
	ctx := context.Background()
	srv := openToolServer(t)
	controlServers(t, srv.URL)
	tool := func(replace bool) map[string]any {
		return map[string]any{"connections": []any{map[string]any{"name": "taf_task", "url": srv.URL, "tool": "refund", "mode": "verify",
			"audience": srv.URL + "/mcp", "idempotency_argument": "idem", "control": true, "replace": replace}}}
	}
	post := func(b any) (int, string) {
		t.Helper()
		payload, _ := json.Marshal(b)
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+"/v1/connections/batch", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer owner-a")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}
	if status, body := post(tool(false)); status != http.StatusCreated {
		t.Fatalf("first: %d %s", status, body)
	}
	listed, err := r.store.Get(ctx, "tenant-a", "taf_task")
	if err != nil {
		t.Fatal(err)
	}
	// Kept from before the server added an argument.
	if _, err := r.store.Pool.Exec(ctx, `UPDATE gateway.tools SET input_schema='{"type":"object"}' WHERE tenant_id='tenant-a' AND name='taf_task'`); err != nil {
		t.Fatal(err)
	}
	if status, body := post(tool(false)); status != http.StatusOK || !strings.Contains(body, `"already":["taf_task"]`) {
		t.Fatalf("without replace: %d %s", status, body)
	}
	if status, body := post(tool(true)); status != http.StatusCreated || !strings.Contains(body, `"replaced":["taf_task"]`) {
		t.Fatalf("replace on a changed schema: %d %s", status, body)
	}
	conn, err := r.store.Get(ctx, "tenant-a", "taf_task")
	if err != nil || string(conn.InputSchema) == `{"type":"object"}` || !sameJSON(conn.InputSchema, listed.InputSchema) {
		t.Fatalf("after replace: %s %v", conn.InputSchema, err)
	}
	if status, body := post(tool(true)); status != http.StatusOK || !strings.Contains(body, `"already":["taf_task"]`) {
		t.Fatalf("the same schema again: %d %s", status, body)
	}
}

func sameJSON(a, b json.RawMessage) bool {
	var x, y any
	return json.Unmarshal(a, &x) == nil && json.Unmarshal(b, &y) == nil && reflect.DeepEqual(x, y)
}

// A computer that approves with its own passkey (the desktop client
// contract) connects Coach's tools with KIFF-Passkey-Assertion in place of
// the phone's signature, the pair's half of kiff.requests.v1 included: the
// gateway hands KIFF the assertion as sent, as `passkey`, never as a
// signature. The same assertion again is 409, and an unsigned batch, or one
// carrying both, is refused.
func TestComputerConnectsCoachsToolsWithItsPasskey(t *testing.T) {
	r := newRig(t, dev)
	open := openToolServer(t)
	controlServers(t, open.URL)
	tool := func(name string, readOnly bool) map[string]any {
		return map[string]any{"name": name, "url": open.URL, "tool": "refund", "mode": "verify", "read_only": readOnly,
			"audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}
	}
	batch := map[string]any{"connections": []any{tool("taf_task", false), tool("taf_read", true)}}
	const pair = "t=ok,a=ok,with=sha256:" + "ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12ab12"
	post := func(headers map[string]string) (int, string) {
		t.Helper()
		payload, _ := json.Marshal(batch)
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+"/v1/connections/batch", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer phone-a")
		for k, v := range headers {
			req.Header.Set(k, v)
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
	if status, body := post(nil); status != http.StatusForbidden || !strings.Contains(body, kiffapi.PasskeyAssertionHeader) {
		t.Fatalf("unapproved: %d %s", status, body)
	}
	if status, body := post(map[string]string{kiffapi.DeviceSignatureHeader: "t=ok", kiffapi.PasskeyAssertionHeader: pair}); status != http.StatusForbidden {
		t.Fatalf("both a signature and a passkey: %d %s", status, body)
	}
	if status, body := post(map[string]string{kiffapi.PasskeyAssertionHeader: pair}); status != http.StatusCreated {
		t.Fatalf("the computer's passkey pair: %d %s", status, body)
	}
	// KIFF got the assertion as sent, as the passkey, with no signature.
	r.api.mu.Lock()
	last := r.api.approvals[len(r.api.approvals)-1]
	r.api.mu.Unlock()
	if last.Passkey != pair || last.Signature != "" {
		t.Fatalf("handed KIFF %+v, want the passkey alone", last)
	}
	for _, name := range []string{"taf_task", "taf_read"} {
		if conn, err := r.store.Get(context.Background(), "tenant-a", name); err != nil || !conn.Control {
			t.Fatalf("%s: %+v %v", name, conn, err)
		}
	}
	// The same assertion again: already used, 409, to approve it again.
	if status, body := post(map[string]string{kiffapi.PasskeyAssertionHeader: pair}); status != http.StatusConflict {
		t.Fatalf("the passkey pair replayed: %d %s", status, body)
	}
}

// A new account's first batch is Coach's 20 tools and the 4 item tools, 24 in
// one signed request: KIFF connects them all. One past the cap is refused
// whole, and nothing of it is connected.
func TestANewAccountsFirstBatchFitsInOne(t *testing.T) {
	r := newRig(t, dev)
	open := openToolServer(t)
	controlServers(t, open.URL)
	batch := func(n int, prefix string) map[string]any {
		conns := make([]any, n)
		for i := range conns {
			conns[i] = map[string]any{"name": prefix + strconv.Itoa(i), "url": open.URL, "tool": "refund", "mode": "verify", "read_only": i%2 == 0,
				"audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}
		}
		return map[string]any{"connections": conns}
	}
	post := func(b any) (int, string) {
		t.Helper()
		payload, _ := json.Marshal(b)
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+"/v1/connections/batch", bytes.NewReader(payload))
		req.Header.Set("Authorization", "Bearer phone-a")
		req.Header.Set(kiffapi.DeviceSignatureHeader, "t=ok")
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}
	if status, body := post(batch(24, "coach_")); status != http.StatusCreated {
		t.Fatalf("24 tools in one batch: %d %s", status, body)
	}
	if conns, _ := r.store.List(context.Background(), "tenant-a"); len(conns) != 24 {
		t.Fatalf("connected %d, want 24", len(conns))
	}
	if status, body := post(batch(33, "more_")); status != http.StatusBadRequest || !strings.Contains(body, "between 1 and 32") {
		t.Fatalf("33 tools in one batch: %d %s", status, body)
	}
	if conns, _ := r.store.List(context.Background(), "tenant-a"); len(conns) != 24 {
		t.Fatalf("a refused batch changed the tools: %d", len(conns))
	}
}

// A computer asked its phone for Coach's tools: the phone sends the batch
// with Kiff-Ask, and the gateway hands it to KIFF with the signature, which
// closes the ask. An ask the computer cancelled connects nothing, and says so.
func TestABatchAnsweringAComputersAskNamesItToKIFF(t *testing.T) {
	r := newRig(t, dev)
	open := openToolServer(t)
	controlServers(t, open.URL)
	batch, _ := json.Marshal(map[string]any{"connections": []any{map[string]any{"name": "taf_read", "url": open.URL, "tool": "refund", "mode": "verify",
		"read_only": true, "audience": "https://tafs.example/mcp", "idempotency_argument": "idem", "control": true}}})
	post := func(ask string) (int, string) {
		t.Helper()
		req, _ := http.NewRequest(http.MethodPost, r.srv.URL+"/v1/connections/batch", bytes.NewReader(batch))
		req.Header.Set("Authorization", "Bearer phone-a")
		req.Header.Set(kiffapi.DeviceSignatureHeader, "t=ok")
		req.Header.Set(kiffapi.AskHeader, ask)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		var buf bytes.Buffer
		_, _ = buf.ReadFrom(resp.Body)
		return resp.StatusCode, buf.String()
	}
	r.api.mu.Lock()
	r.api.askCancelled = "ask_gone"
	r.api.mu.Unlock()
	if status, body := post("ask_gone"); status != http.StatusConflict || !strings.Contains(body, "cancelled") {
		t.Fatalf("a cancelled ask: %d %s", status, body)
	}
	if conns, _ := r.store.List(context.Background(), "tenant-a"); len(conns) != 0 {
		t.Fatalf("a cancelled ask connected %d tools", len(conns))
	}
	if status, body := post("ask_1"); status != http.StatusCreated {
		t.Fatalf("the asked batch: %d %s", status, body)
	}
	r.api.mu.Lock()
	defer r.api.mu.Unlock()
	if last := r.api.approvals[len(r.api.approvals)-1]; last.Ask != "ask_1" || last.Signature != "t=ok" {
		t.Fatalf("KIFF was handed %+v", last)
	}
}

// controlServers makes urls the platform's own control servers for the test
// (KIFF_CONTROL_HOSTS): a batch connects only onto them.
func controlServers(t *testing.T, urls ...string) {
	t.Helper()
	gateway.SetControlHosts(urls)
	t.Cleanup(func() { gateway.SetControlHosts(nil) })
}

// A read's second form (hand_over) is a relay's read beside the look: stored with its mark and its class, and never the same
// connection as the look.
// Category: authority
// Attack: one that's read-only too, so the setup reader holds it, or on a server that's no relay's, is connected; the look's name asked for with the
// mark turns the look into the form that hands links over
// Refused: 400 for the first two; the other form under the same name is a conflict
func TestAReadsSecondFormIsConnectedOnARelayAlone(t *testing.T) {
	r := newRig(t, dev)
	relay, direct := openToolServer(t), openToolServer(t)
	r.h.RelayURLs = []string{relay.URL + "/v1/relay"}
	connect := func(name, url string, readOnly, over bool) (int, string) {
		t.Helper()
		return r.do(t, "connector-a", http.MethodPost, "/v1/connections", map[string]any{"name": name, "url": url, "tool": "refund",
			"app": "gmail", "vendor_tool": "GMAIL_FETCH_EMAILS", "mode": "verify", "audience": "https://planque.example/v1/relay",
			"idempotency_argument": "idem", "read_only": readOnly, "hand_over": over})
	}
	for why, c := range map[string]struct {
		url      string
		readOnly bool
	}{"on a server that's no relay's": {direct.URL, false}, "read-only too": {relay.URL, true}} {
		if status, body := connect("mail_whole", c.url, c.readOnly, true); status != http.StatusBadRequest || !strings.Contains(body, "hand_over") {
			t.Fatalf("%s: %d %s", why, status, body)
		}
	}
	for name, over := range map[string]bool{"mail": false, "mail_whole": true} {
		if status, body := connect(name, relay.URL, !over, over); status != http.StatusCreated {
			t.Fatalf("%s: %d %s", name, status, body)
		}
		want := "read"
		if over {
			want = "irreversible"
		}
		if c, err := r.store.Get(t.Context(), "tenant-a", name); err != nil || c.HandOver != over || c.Class != want || c.ClassFloor != want {
			t.Fatalf("%s stored %+v %v", name, c, err)
		}
	}
	if y := r.api.applied["connector-a"]; !strings.Contains(y, "    setup_reader: [tools.mail]\n") {
		t.Fatalf("the setup reader's tools:\n%s", y)
	}
	if status, body := connect("mail", relay.URL, false, true); status != http.StatusConflict {
		t.Fatalf("the look's name asked for as the other form: %d %s", status, body)
	}
}
