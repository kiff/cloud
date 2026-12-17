package cardwords

import (
	"testing"

	"github.com/kiff/cloud/api/internal/mandate"
)

// A grant's category on the person's lines comes from structure only: its
// class in KIFF's tables, or a browser tool's own name, never its title.
func TestACategoryComesFromStructure(t *testing.T) {
	for _, c := range []struct {
		g        Grant
		readOnly bool
		want     string
	}{
		{Grant{Action: "list_orders", Class: mandate.ClassRead}, false, CategoryRead},
		{Grant{Action: "create_refund", Class: mandate.ClassMoney}, false, CategoryMoney},
		{Grant{Action: "get_balance", Class: mandate.ClassMoney}, true, CategoryRead},
		{Grant{Action: "update_row", Class: mandate.ClassWrite}, false, CategoryChange},
		{Grant{Action: "delete_row", Class: mandate.ClassDelete}, false, CategoryChange},
		{Grant{Action: "close_books", Class: mandate.ClassIrreversible}, false, CategoryChange},
		{Grant{Action: "mystery", Class: ""}, false, CategoryUnclear},
		{Grant{Action: "browse_open_4vxj", Class: mandate.ClassRead}, false, CategoryRead},
		{Grant{Action: "browse_checkout"}, false, CategoryRead},
		{Grant{Action: "browse_act_ab12", Class: mandate.ClassWrite}, false, CategorySearch},
		{Grant{Action: "browse_pay_ab12"}, false, CategoryMoney},
		{Grant{Action: "browse_hand_ab12"}, false, CategoryIdentity},
		{Grant{Action: "browse_hand_result"}, false, CategoryIdentity},
		// A title never decides: a read titled as a payment is a read.
		{Grant{Action: "list_payments", Title: "Pay an invoice", Class: mandate.ClassRead}, false, CategoryRead},
		// A browser-looking name that isn't one of the browser's tools falls to its class.
		{Grant{Action: "browse_everything_now", Class: mandate.ClassWrite}, false, CategoryChange},
		// KIFF's tables have no class of their own for sending: a send is
		// irreversible, so it reads as a change until KIFF classes it apart.
		{Grant{Action: "send_mail", Class: mandate.ClassIrreversible}, false, CategoryChange},
	} {
		if got := CategoryOf(c.g, c.readOnly); got != c.want {
			t.Errorf("%s (class %q, read-only %v): %s, want %s", c.g.Action, c.g.Class, c.readOnly, got, c.want)
		}
	}
}
