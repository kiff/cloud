package gateway

import (
	"encoding/json"
	"testing"
)

// Whether a call asked again is made again goes by what KIFF makes of it. Every tool here is marked read-only by its
// connection, but for the two that say otherwise: the mark alone settles none of them.
func TestWhichCallsAreMadeAfresh(t *testing.T) {
	marked := func(app, name string) Tool { return Tool{Name: "t_1", App: app, VendorTool: name, ReadOnly: true} }
	with := func(t Tool, change func(*Tool)) Tool { change(&t); return t }
	pinned := func(op string) Tool {
		return Tool{Name: "t_1", App: "stripe", VendorTool: "stripe_api_read", ReadOnly: true,
			FixedArgs: json.RawMessage(`{"stripe_api_operation_id":"` + op + `"}`)}
	}
	for name, c := range map[string]struct {
		tool  Tool
		class Class
		want  bool
	}{
		"a read":              {marked("stripe", "STRIPE_GET_ACCOUNT"), ClassRead, true},
		"a look at a payment": {marked("stripe", "STRIPE_LIST_PAYMENT_INTENTS"), ClassMoney, true},
		"a look at a payment, by the operation it pins":  {pinned("GetPaymentIntents"), ClassMoney, true},
		"a look its row says answers people":             {marked("dropbox", "DROPBOX_FILES_SEARCH"), ClassIrreversible, true},
		"a look whose answer carries a link":             {marked("stripe", "STRIPE_RETRIEVE_CHARGE"), ClassMoney, true},
		"a reviewed look, named for a link too":          {marked("stripe", "STRIPE_GET_PAYMENT_LINK"), ClassMoney, true},
		"a tool nobody knows, the person's to say reads": {marked("acme", "ACME_PING_SERVER"), ClassIrreversible, false},
		"a step that reads the page":                     {marked("", "browse_read"), ClassIrreversible, false},

		"a refund":                                {marked("stripe", "STRIPE_CREATE_REFUND"), ClassMoney, false},
		"a refund, by the operation it pins":      {pinned("PostRefunds"), ClassMoney, false},
		"a payout's note, named for a look too":   {marked("stripe", "STRIPE_POST_V1_PAYOUTS_RETRIEVE_A_PAYOUT"), ClassMoney, false},
		"a send":                                  {marked("acme", "ACME_SEND_EMAIL"), ClassIrreversible, false},
		"a delete":                                {marked("acme", "ACME_DELETE_NOTE"), ClassDelete, false},
		"a find that replaces, by its row":        {marked("googlesheets", "GOOGLESHEETS_FIND_REPLACE"), ClassDelete, false},
		"a write":                                 {marked("stripe", "STRIPE_CREATE_CUSTOMER"), ClassWrite, false},
		"a look that also sends, by its name":     {marked("acme", "ACME_GET_AND_SEND_PAYMENT"), ClassMoney, false},
		"a look also marked destructive":          {with(marked("acme", "ACME_LIST_NOTES"), func(t *Tool) { t.DestructiveHint = true }), ClassIrreversible, false},
		"a look its connection says moves money":  {with(marked("acme", "ACME_LIST_NOTES"), func(t *Tool) { t.Money = true }), ClassMoney, false},
		"a look at a payment that nothing marks":  {with(marked("stripe", "STRIPE_LIST_PAYMENT_INTENTS"), func(t *Tool) { t.ReadOnly = false }), ClassMoney, false},
		"a tool nobody knows, that nothing marks": {with(marked("acme", "ACME_PING_SERVER"), func(t *Tool) { t.ReadOnly = false }), ClassIrreversible, false},
	} {
		params, err := c.tool.params(map[string]any{})
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if got := classSent(params); got != string(c.class) {
			t.Errorf("%s: KIFF classes it %q, not %q", name, got, c.class)
		}
		if got := c.tool.looksAfresh(params); got != c.want {
			t.Errorf("%s: made afresh = %v, want %v", name, got, c.want)
		}
	}
	if marked("acme", "ACME_LIST_NOTES").looksAfresh(map[string]any{}) {
		t.Error("a call kept with no class was made afresh on its mark alone")
	}
}
