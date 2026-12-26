package gateway

import (
	"encoding/json"
	"testing"
)

// marked is a relayed create with its relay's draft evidence, its draft field fixed by the grant.
func marked(name, app, fixed string, d *DraftFixed) Tool {
	return Tool{Name: name, UpstreamTool: name, VendorTool: name, App: app, Mode: ModeRelay,
		FixedArgs: json.RawMessage(fixed), DraftFixed: d}
}

var draftStatus = &DraftFixed{Field: "status", Value: "draft", DescriptionSHA256: "d1"}

// The owner's decision: creating a draft that sends nothing runs on its own, and sending still asks. KIFF lowers a
// create from irreversible to write on its relay's evidence, read from the vendor's own description, and only on its
// own terms: the draft field fixed to "draft" by the grant; a create by KIFF's verb rule; no money, read,
// destructive or operation mark; and no reviewed or draft row. Every other raise stands, and a call can't set the
// field (withFixed).
func TestADraftCreateIsAWriteOnlyOnKIFFsOwnTerms(t *testing.T) {
	if c := marked("create_invoice", "", `{"status":"draft"}`, draftStatus).Class(); c != ClassWrite {
		t.Fatalf("the fake billing app's create, fixed to draft: %s", c)
	}
	if c := marked("create_invoice", "", `{"status":"draft"}`, draftStatus).WorstClass(); c != ClassWrite {
		t.Fatalf("its worst call: %s", c)
	}
	// An OpenAPI operation id, read as the rules read it (createInvoice is create_invoice).
	if c := marked("createInvoice", "", `{"status":"draft"}`, draftStatus).Class(); c != ClassWrite {
		t.Fatalf("a camelCase draft create: %s", c)
	}
	// An unproved create with no invoice in its name: the unproved raise is lifted the same way.
	if c := marked("create_note", "", `{"status":"draft"}`, draftStatus).Class(); c != ClassWrite {
		t.Fatalf("an unproved draft create: %s", c)
	}
	money := marked("create_invoice", "", `{"status":"draft"}`, draftStatus)
	money.Money = true
	destructive := marked("create_invoice", "", `{"status":"draft"}`, draftStatus)
	destructive.DestructiveHint = true
	operation := marked("create_invoice", "", `{"status":"draft","stripe_api_operation_id":"PostInvoices"}`, draftStatus)
	for name, c := range map[string]struct {
		tool Tool
		want Class
	}{
		"no evidence":                     {marked("create_invoice", "", `{"status":"draft"}`, nil), ClassIrreversible},
		"no evidence, unproved":           {marked("create_note", "", `{"status":"draft"}`, nil), ClassIrreversible},
		"the field fixed to finalized":    {marked("create_invoice", "", `{"status":"finalized"}`, draftStatus), ClassIrreversible},
		"the field not fixed":             {marked("create_invoice", "", `{}`, draftStatus), ClassIrreversible},
		"another value named":             {marked("create_invoice", "", `{"status":"open"}`, &DraftFixed{Field: "status", Value: "open"}), ClassIrreversible},
		"not a create":                    {marked("send_invoice", "", `{"status":"draft"}`, draftStatus), ClassIrreversible},
		"an unproved update":              {marked("update_note", "", `{"status":"draft"}`, draftStatus), ClassIrreversible},
		"a create that also sends":        {marked("create_invoice_send", "", `{"status":"draft"}`, draftStatus), ClassIrreversible},
		"money":                           {money, ClassMoney},
		"the vendor's destructive mark":   {destructive, ClassIrreversible},
		"a pinned operation":              {operation, ClassIrreversible},
		"Qonto's reviewed row, unchanged": {marked("create_client_invoice", "qonto", `{"status":"draft"}`, draftStatus), marked("create_client_invoice", "qonto", `{"status":"draft"}`, nil).Class()},
	} {
		if got := c.tool.Class(); got != c.want {
			t.Errorf("%s: %s, want %s", name, got, c.want)
		}
	}
	// A call can't set the fixed field: the connection's own value is the one sent.
	if _, err := marked("create_invoice", "", `{"status":"draft"}`, draftStatus).withFixed(map[string]any{"order": "o1", "status": "finalized"}); err == nil {
		t.Fatal("a call setting the fixed draft field was let through")
	}
}
