package gateway

import "testing"

// A tool a reviewed table opens for one value gives that narrow opening; one
// the table opens whole, or that no table names, gives none; one whose
// table lowers its class on a condition says so.
func TestANarrowOpeningComesFromTheTablesCategory(t *testing.T) {
	r := Tool{Name: "status", App: "qonto", VendorTool: "change_client_invoice_status"}.ClassRecord()
	if r.Class != string(ClassIrreversible) || string(r.Opens) != `[{"argument":"operation","value":"finalize","category":"send_invoices"}]` || r.Conditioned {
		t.Fatalf("change_client_invoice_status: %+v", r)
	}
	if r := (Tool{Name: "send", App: "qonto", VendorTool: "send_client_invoice"}).ClassRecord(); r.Class != string(ClassIrreversible) || string(r.Opens) != `[{"argument":"channel","value":"email","category":"send_invoices"}]` || r.Conditioned {
		t.Fatalf("send_client_invoice: %+v", r)
	}
	if r := (Tool{Name: "invoice", App: "qonto", VendorTool: "create_client_invoice"}).ClassRecord(); r.Class != string(ClassIrreversible) || r.Opens != nil || !r.Conditioned {
		t.Fatalf("create_client_invoice: %+v", r)
	}
	if r := (Tool{Name: "refund"}).ClassRecord(); r.Class != string(ClassMoney) || r.Opens != nil || r.Conditioned {
		t.Fatalf("refund: %+v", r)
	}
}

// The record keeps the tool's floor, the lowest kind a Card may sign for it
// (ClassFloor of its class): the class itself where a table, a mark or money
// says what the tool does, one step down where only its name does.
func TestTheClassRecordKeepsTheToolsFloor(t *testing.T) {
	for _, c := range []struct {
		tool  Tool
		floor Class
	}{
		{Tool{Name: "status", App: "qonto", VendorTool: "change_client_invoice_status"}, ClassIrreversible},
		{Tool{Name: "refund"}, ClassMoney},
		{Tool{Name: "list_notes", ReadOnly: true}, ClassRead},
		{Tool{Name: "delete_note"}, ClassIrreversible},
		{Tool{Name: "delete_note", DestructiveHint: true}, ClassDelete},
		{Tool{Name: "publish_post"}, ClassWrite},
	} {
		r := c.tool.ClassRecord()
		cl, by := c.tool.ClassBy()
		if r.Floor != string(c.floor) || r.Floor != string(c.tool.ClassFloor(cl, by)) {
			t.Errorf("%s (%s): floor %q, want %q", c.tool.Name, r.Class, r.Floor, c.floor)
		}
	}
}
