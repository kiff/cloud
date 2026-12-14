package gateway

import (
	"encoding/json"
	"strings"
	"testing"
)

// A pinned twin row is refused at load unless it names a reviewed row of its
// own table that hands out what the pinned read answers, says why, and is the
// operation's only row: a twin raises, a reviewed read row lowers, and an
// operation is never both.
func TestAPinnedTwinRowNamesAReviewedRowThatHandsOut(t *testing.T) {
	rows := map[string]tableTool{
		"STRIPE_LIST_INVOICES":  {class: ClassIrreversible, handsOut: "link"},
		"STRIPE_LIST_CUSTOMERS": {class: ClassRead},
	}
	drafts := map[string]tableTool{"STRIPE_DRAFT_TWIN": {class: ClassIrreversible, handsOut: "link"}}
	ops := map[string]operationRow{operationKey("stripe_api_read", "GetRefunds"): {}}
	ok := pinnedTwin{Tool: "stripe_api_read", Operation: "GetInvoices", Twin: "STRIPE_LIST_INVOICES", Why: "the same call"}
	if msg := ok.fault(rows, drafts, ops); msg != "" {
		t.Fatalf("a twin that hands out a link is refused: %s", msg)
	}
	for _, tc := range []struct {
		why  string
		edit func(*pinnedTwin)
		want string
	}{
		{"no twin", func(w *pinnedTwin) { w.Twin = "" }, "names no tool"},
		{"no operation", func(w *pinnedTwin) { w.Operation = "" }, "names no tool"},
		{"no why", func(w *pinnedTwin) { w.Why = " " }, "says no why"},
		{"a twin not in the table", func(w *pinnedTwin) { w.Twin = "STRIPE_NOT_A_ROW" }, "isn't a row"},
		{"a twin that hands out nothing", func(w *pinnedTwin) { w.Twin = "STRIPE_LIST_CUSTOMERS" }, "hands out nothing"},
		{"a draft as its twin", func(w *pinnedTwin) { w.Twin = "STRIPE_DRAFT_TWIN" }, "a draft"},
		{"an operation with a reviewed read row", func(w *pinnedTwin) { w.Operation = "GetRefunds" }, "reviewed read row"},
		{"a reviewed read row's operation spelled another way", func(w *pinnedTwin) { w.Operation = " getREFUNDS\u200b" }, "reviewed read row"},
	} {
		w := ok
		tc.edit(&w)
		if msg := w.fault(rows, drafts, ops); !strings.Contains(msg, tc.want) {
			t.Errorf("%s: fault %q, want it to say %q", tc.why, msg, tc.want)
		}
	}
}

// Every pinned twin in the tables loads and raises its pinned read to its
// twin's class and ask, at either ReadOnly value; the same tool pinned to an
// operation with no twin is untouched; and a twin row applies only to its own
// tool and app.
func TestEveryPinnedTwinAsksAsItsTwinDoes(t *testing.T) {
	tablesOnce.Do(loadTables)
	if tablesErr != nil {
		t.Fatal(tablesErr)
	}
	pin := func(app, tool, op string, readOnly bool) Tool {
		return Tool{Name: "r_x1", App: app, UpstreamTool: tool, ReadOnly: readOnly, Universal: true,
			FixedArgs:   json.RawMessage(`{"stripe_api_operation_id":"` + op + `","livemode":false}`),
			InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}},"additionalProperties":false}`)}
	}
	n := 0
	for app, byOp := range twins {
		for k, twin := range byOp {
			tool, op, _ := strings.Cut(k, "\x00")
			tt, _ := tableEntry(app, twin)
			for _, ro := range []bool{true, false} {
				p := pin(app, tool, op, ro)
				c, _ := p.ClassBy()
				if classRank[c] < classRank[tt.class] || p.ownerAsk() != OwnerAskEachCall {
					t.Errorf("%s %s pinned to %s (readOnly %v): %s, ask %q; its twin %s is %s and asks each call", app, tool, op, ro, c, p.ownerAsk(), twin, tt.class)
				}
			}
			n++
		}
	}
	if n < 15 {
		t.Fatalf("%d pinned twins loaded, want at least batch 73's 15", n)
	}
	if p := pin("stripe", "stripe_api_read", "GetCustomers", true); p.ownerAsk() != "" {
		t.Errorf("GetCustomers, with no twin, asks %q", p.ownerAsk())
	}
	if p := pin("acme", "stripe_api_read", "GetInvoices", true); p.handsOut() {
		t.Error("a stripe twin applies on another app")
	}
	if p := pin("stripe", "vendor_api_read", "GetInvoices", true); p.handsOut() {
		t.Error("a stripe_api_read twin applies to another tool")
	}
}

// A twin row matches its pinned operation however it's spelled, by its ASCII
// letters and digits, since it only raises; a reviewed read row,
// which lowers, still matches only the exact operation, so a spelling a
// vendor may also read can raise a call and never lower one.
func TestOnlyATwinRowMatchesAnOperationSpelledAnotherWay(t *testing.T) {
	for _, op := range []string{"GetInvoices", "getinvoices", "GETINVOICES", "\tGetInvoices ", "Get\u200bInvoices", "\ufeffGetInvoices\u2066", "GetInvoices\u00ad", "Get Invoices", "get_invoices", "Get_Invoices", "GetInvoices/", "GetInvoices\u034f", "GetInvoices\u3164", "get-invoices"} {
		if tt, ok := twinEntry("stripe", "stripe_api_read", op); !ok || tt.handsOut == "" {
			t.Errorf("stripe_api_read pinned to %q finds no twin that hands out", op)
		}
	}
	for _, op := range []string{"", " ", "\u200b", "_/\u3164", "GetInvoice", "GetInvoices2"} {
		if _, ok := twinEntry("stripe", "stripe_api_read", op); ok {
			t.Errorf("stripe_api_read pinned to %q finds a twin: only GetInvoices's spellings do", op)
		}
	}
	if _, ok := operationEntry("stripe", "stripe_api_read", "GetRefunds"); !ok {
		t.Fatal("GetRefunds has no reviewed read row: the case needs one")
	}
	for _, op := range []string{"getrefunds", "GetRefunds ", "GetRefunds\u200b"} {
		if _, ok := operationEntry("stripe", "stripe_api_read", op); ok {
			t.Errorf("a reviewed read row matches %q: a row that lowers names its operation exactly", op)
		}
	}
}
