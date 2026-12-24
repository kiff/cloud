package connection_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// Invariant: a tool is kept with its app and its vendor's name from a test planque only for the account it's named with, connected by that account's planque key
// Category: authority
// Attack: a person's session, or a planque at the same host for another account, says what app a tool is of, and its class goes down with it
// Refused: it's kept with neither, as from any server
func TestATestPlanqueIsBelievedForItsAccountAlone(t *testing.T) {
	r := newRig(t, dev)
	srv := httptest.NewTLSServer(&mcp.Server{Name: "tool", Version: "1", Auth: func(*http.Request) (mcp.Handler, error) { return refunds{}, nil }})
	t.Cleanup(srv.Close)
	r.h.Remote = &mcp.Client{HTTP: srv.Client()}
	if err := gateway.SetTestGrants(srv.URL+"/mcp/tenant-a", nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = gateway.SetTestGrants("", nil) })
	for name, c := range map[string]struct {
		key, account string
		kept         bool
	}{
		"said_by_its_planque":     {"connector-a", "tenant-a", true},
		"said_by_a_person":        {"owner-a", "tenant-a", false},
		"at_another_accounts_own": {"connector-a", "tenant-b", false},
	} {
		at := srv.URL + "/mcp/" + c.account + "/" + "grt_1"
		body := map[string]any{"name": name, "url": at, "audience": at, "tool": "refund", "vendor_tool": "GMAIL_SEND_EMAIL", "app": "gmail", "app_name": "Gmail", "mode": "relay",
			"idempotency_argument": "idem", "credential": toolSecret}
		if status, answer := r.do(t, c.key, http.MethodPost, "/v1/connections", body); status != http.StatusCreated {
			t.Fatalf("%s: %d %s", name, status, answer)
		}
		conn, err := r.store.Get(t.Context(), "tenant-a", name)
		if err != nil || (conn.App == "gmail") != c.kept || (conn.VendorTool != "") != c.kept || (conn.AppName != "") != c.kept {
			t.Errorf("%s: app %q, vendor's name %q, name for people %q, %v", name, conn.App, conn.VendorTool, conn.AppName, err)
		}
		if c.key != "connector-a" {
			continue
		}
		patch := map[string]any{"app": "gmail", "destructive_hint": false, "vendor_pins": []any{}}
		if status, _ := r.do(t, c.key, http.MethodPatch, "/v1/connections/"+name, patch); (status == http.StatusNoContent) != c.kept {
			t.Errorf("%s: an update of it answers %d", name, status)
		}
	}
}
