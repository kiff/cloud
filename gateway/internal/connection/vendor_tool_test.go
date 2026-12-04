package connection_test

import (
	"context"
	"net/http"
	"strings"
	"testing"
)

// A relay's connection keeps the tool's own name at its vendor, as one line,
// so people read the vendor's tool, never a guess at the relay's name for
// it (the vendor tool's own name).
func TestAConnectionKeepsTheVendorsToolName(t *testing.T) {
	r := newRig(t, dev)
	r.h.RelayURLs = []string{r.tool.URL}
	body := r.refund(toolSecret)
	body["vendor_tool"] = "  create_refund\n"
	if status, out := r.do(t, "owner-a", http.MethodPost, "/v1/connections", body); status != http.StatusCreated || !strings.Contains(out, `"vendor_tool":"create_refund"`) {
		t.Fatalf("connect: %d %s", status, out)
	}
	conn, err := r.store.Get(context.Background(), "tenant-a", body["name"].(string))
	if err != nil || conn.VendorTool != "create_refund" {
		t.Fatalf("stored %+v %v", conn, err)
	}
}

// Off a relay, a vendor name is dropped: the name KIFF calls and a vendor name
// would be two free-text values, so a tool calling fetch_url could be named
// list_orders.
func TestAConnectionOffARelayKeepsNoVendorToolName(t *testing.T) {
	r := newRig(t, dev)
	r.h.RelayURLs = []string{"https://relay.example.com"}
	body := r.refund(toolSecret)
	body["vendor_tool"] = "list_orders"
	if status, out := r.do(t, "owner-a", http.MethodPost, "/v1/connections", body); status != http.StatusCreated || strings.Contains(out, "vendor_tool") {
		t.Fatalf("connect: %d %s", status, out)
	}
	conn, err := r.store.Get(context.Background(), "tenant-a", body["name"].(string))
	if err != nil || conn.VendorTool != "" {
		t.Fatalf("stored %+v %v", conn, err)
	}
}
