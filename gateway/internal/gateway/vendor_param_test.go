package gateway

import (
	"encoding/json"
	"testing"
)

// A narrowed tool's schema that says the vendor's name for a renamed argument (x-vendor-param) is still read: its
// names are the agent's, and the keyword names nothing an agent sets. Without it walked, the tool's settable names
// went unread.
func TestASchemaSayingTheVendorsNameIsRead(t *testing.T) {
	tool := Tool{InputSchema: json.RawMessage(`{"type":"object","additionalProperties":false,
		"properties":{"id":{"type":"string","x-vendor-param":"charge"}},"required":["id"]}`)}
	got := tool.settable()
	if got == nil {
		t.Fatal("a schema with x-vendor-param must be read")
	}
	if !got["id"] || got["charge"] || got["x-vendor-param"] || len(got) != 1 {
		t.Fatalf("settable: %v, want only id", got)
	}
}
