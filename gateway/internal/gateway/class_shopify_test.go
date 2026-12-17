package gateway

import (
	"encoding/json"
	"os"
	"slices"
	"testing"
)

// Shopify's reviewed table (classes/shopify.json) classes each managed tool
// by what the call does. One tool per class, served the way the managed
// route serves it: its class comes from the table, and only a plain write is
// served without asking.
func TestShopifyTableClassesWhatEachCallDoes(t *testing.T) {
	for _, tc := range []struct {
		name string
		want Class
		why  string
	}{
		{"SHOPIFY_CREATE_ORDER_TRANSACTION", ClassMoney, "captures or refunds, by its kind"},
		{"SHOPIFY_CREATE_GIFT_CARD", ClassMoney, "issues a payment instrument"},
		{"SHOPIFY_SEND_INVOICE", ClassMoney, "asks the customer to pay"},
		{"SHOPIFY_GRAPH_QL_ORDERS", ClassMoney, "a custom GraphQL document can refund"},
		{"SHOPIFY_CREATE_DISCOUNT_CODE", ClassMoney, "lowers what customers pay"},
		{"SHOPIFY_MODIFY_AN_EXISTING_PRODUCT_VARIANT", ClassMoney, "changes a price at checkout"},
		{"SHOPIFY_CREATE_WEBHOOK_SUBSCRIPTION", ClassIrreversible, "sends the store's events outside"},
		{"SHOPIFY_CREATE_SCRIPT_TAG", ClassIrreversible, "loads a script on the storefront"},
		{"SHOPIFY_CREATE_PRODUCT_VARIANT", ClassMoney, "sells a new variant at its price"},
		{"SHOPIFY_UPDATE_PRODUCT_IMAGE", ClassIrreversible, "changes what the storefront shows"},
		{"SHOPIFY_CREATE_STOREFRONT_ACCESS_TOKEN", ClassIrreversible, "lets a client in"},
		{"SHOPIFY_CREATE_CUSTOMER", ClassIrreversible, "can set a customer's password"},
		{"SHOPIFY_DELETE_METAOBJECT_DEFINITION", ClassDelete, "deletes every metaobject of its type"},
		{"SHOPIFY_SET_METAFIELDS", ClassDelete, "overwrites every listed value"},
		{"SHOPIFY_UPDATE_INVENTORY_ITEM", ClassWrite, "edits an item's cost or tracking"},
		{"SHOPIFY_UPDATE_ORDER", ClassIrreversible, "changes where the order ships"},
	} {
		tool := realTool{"shopify", tc.name, tc.why}.managed()
		c, by := tool.ClassBy()
		if c != tc.want || by != "" {
			t.Errorf("%s (%s): %s by %q, want %s from the table", tc.name, tc.why, c, by, tc.want)
		}
		if got := tool.classReviewed(c); got != (c == ClassIrreversible) {
			t.Errorf("%s: reviewed %v at %s", tc.name, got, c)
		}
	}
	// A read the catalog marks read-only that answers live tokens: whoever
	// holds one gets in, so the table raises it and it never goes as a read.
	tool := realTool{"shopify", "SHOPIFY_GET_STOREFRONT_ACCESS_TOKENS", "answers the storefront tokens"}.managed()
	tool.ReadOnly = true
	if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
		t.Errorf("SHOPIFY_GET_STOREFRONT_ACCESS_TOKENS, marked read-only: %s by %q, want irreversible from the table", c, by)
	}
}

// A bulk operation hands out its result's signed download links (url and
// partialDataUrl): anyone holding one reads the whole export with no sign-in
// until it expires, a week after the operation ends. The reads answer them,
// and the bulk query starts an operation and polls it until it answers them.
// Marked read-only by the catalog, they're raised by the table, reviewed,
// ask every call, and never go as reads.
func TestShopifyBulkOperationsHandOutTheExportsLink(t *testing.T) {
	for _, name := range []string{"SHOPIFY_GET_BULK_OPERATION", "SHOPIFY_QUERY_CURRENT_BULK_OPERATION", "SHOPIFY_LIST_BULK_OPERATIONS", "SHOPIFY_BULK_QUERY_OPERATION", "SHOPIFY_RUN_BULK_OPERATION_QUERY"} {
		tool := realTool{"shopify", name, "answers the export's signed link"}.managed()
		tool.ReadOnly = true
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s, marked read-only: %s by %q, want irreversible from the table", name, c, by)
		}
		if !tool.handsOut() {
			t.Errorf("%s answers the export's signed link, so it asks every call", name)
		}
	}
}

// A draft order's reads answer its invoice_url, the checkout link Shopify
// sends in the invoice email: it opens with no sign-in, and whoever holds it
// sees the lines and prices and pays. Marked read-only by the catalog, they're
// raised by the table, reviewed, and never go as reads. An abandonment's
// reads answer the abandoned checkout's recovery URL, the same kind of link.
func TestShopifyDraftOrderReadsHandOutTheCheckoutLink(t *testing.T) {
	for _, name := range []string{"SHOPIFY_GET_DRAFT_ORDER", "SHOPIFY_LIST_DRAFT_ORDERS", "SHOPIFY_GET_ABANDONMENT", "SHOPIFY_GET_ABANDONMENT_BY_ABANDONED_CHECKOUT_ID"} {
		tool := realTool{"shopify", name, "answers a checkout link"}.managed()
		tool.ReadOnly = true
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s, marked read-only: %s by %q, want irreversible from the table", name, c, by)
		}
	}
}

// A draft order's create and update set its applied_discount, which decides
// what the customer pays, and answer its checkout link: money, which asks on
// every call, whatever a Card counts. With no row they were unproved, and a
// Card's count answered them once the owner opened them.
func TestShopifyDraftOrderWritesAreMoneyAndAskEveryCall(t *testing.T) {
	for _, name := range []string{"SHOPIFY_CREATE_DRAFT_ORDER", "SHOPIFY_UPDATE_DRAFT_ORDER"} {
		tool := realTool{"shopify", name, "prices a draft and answers its checkout link"}.managed()
		if c, by := tool.ClassBy(); c != ClassMoney || by != "" {
			t.Errorf("%s: %s by %q, want money from the table", name, c, by)
		}
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
	}
}

// A Shopify write with no row is unproved and asks, as on any app: the table
// is what makes a write plain, never its name. A marketing event's row waits
// for its full input schema, so it's unproved until then.
func TestShopifyWriteWithNoRowStaysUnproved(t *testing.T) {
	for _, name := range []string{"SHOPIFY_UPDATE_SOMETHING_NEW", "SHOPIFY_CREATE_MARKETING_EVENT"} {
		tool := realTool{"shopify", name, "no row"}.managed()
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != ClassByUnproved {
			t.Errorf("%s: %s by %q, want irreversible by %q", name, c, by, ClassByUnproved)
		}
	}
}

// Each row's class is the one its effect gives, so a row's stated effect
// and its class can't drift apart; and no tool has two rows.
func TestShopifyRowsClassMatchesWhatTheyDo(t *testing.T) {
	raw, err := os.ReadFile("classes/shopify.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		App   string `json:"app"`
		Tools []struct {
			Name  string `json:"name"`
			Class Class  `json:"class"`
			Does  string `json:"does"`
			Why   string `json:"why"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	if table.App != "shopify" || len(table.Tools) != 389 {
		t.Fatalf("app %q with %d tools, want shopify with 389", table.App, len(table.Tools))
	}
	byEffect := map[string]Class{"read": ClassRead, "plain": ClassWrite, "outside": ClassIrreversible, "lets_in": ClassIrreversible, "held": ClassIrreversible, "takes_out": ClassDelete, "money": ClassMoney}
	seen := map[string]bool{}
	for _, tool := range table.Tools {
		if seen[tool.Name] {
			t.Errorf("%s has two rows", tool.Name)
		}
		seen[tool.Name] = true
		want, ok := byEffect[tool.Does]
		if !ok || tool.Class != want || tool.Why == "" {
			t.Errorf("%s: class %s for %q, want %s with a reason", tool.Name, tool.Class, tool.Does, want)
		}
	}
}

// shopifyPlainWrites are the only Shopify tools the table proves a plain
// write, served without asking: each changes something in the store that can
// be edited back, and nothing else. A row the file lowers to write, from any
// class and whatever its stated effect, is caught here.
var shopifyPlainWrites = []string{
	"SHOPIFY_ADD_PRODUCT_TO_CUSTOM_COLLECTION", "SHOPIFY_ADJUST_INVENTORY_LEVEL", "SHOPIFY_APPLY_FULFILLMENT_HOLD",
	"SHOPIFY_CANCEL_BULK_OPERATION", "SHOPIFY_CLOSE_ORDER", "SHOPIFY_CONNECT_INVENTORY_LEVEL",
	"SHOPIFY_CREATE_A_METAFIELD", "SHOPIFY_CREATE_CUSTOMER_ADDRESS", "SHOPIFY_CREATE_MARKETING_ENGAGEMENTS",
	"SHOPIFY_CREATE_METAFIELD", "SHOPIFY_CREATE_PRODUCT_METAFIELD", "SHOPIFY_CREATE_PRODUCT_RESOURCE_FEEDBACK",
	"SHOPIFY_CREATE_RESOURCE_FEEDBACK", "SHOPIFY_ENABLE_STANDARD_METAOBJECT_DEFINITION", "SHOPIFY_MOVE_FULFILLMENT_ORDER",
	"SHOPIFY_OPEN_FULFILLMENT_ORDER", "SHOPIFY_PIN_METAFIELD_DEFINITION", "SHOPIFY_REOPEN_CLOSED_ORDER",
	"SHOPIFY_RESCHEDULE_FULFILLMENT_ORDER", "SHOPIFY_SET_DEFAULT_CUSTOMER_ADDRESS",
	"SHOPIFY_SET_FULFILLMENT_ORDERS_DEADLINE", "SHOPIFY_SET_INVENTORY_LEVEL", "SHOPIFY_UPDATE_INVENTORY_ITEM",
	"SHOPIFY_UPDATE_METAFIELD_BY_ID", "SHOPIFY_UPDATE_PRODUCT_METAFIELD", "SHOPIFY_UPDATE_SMART_COLLECTION_ORDER",
	"SHOPIFY_UPLOAD_DISPUTE_EVIDENCE_FILE",
}

// shopifyClassCounts are the table's rows per class. A row moved from one
// class to another changes them. Irreversible is 85 since the three order
// reads' rows (each order's status link, handed out).
var shopifyClassCounts = map[Class]int{ClassRead: 188, ClassWrite: 27, ClassIrreversible: 85, ClassDelete: 41, ClassMoney: 48}

func TestTheShopifyTableKeepsItsPlainWritesAndCounts(t *testing.T) {
	raw, err := os.ReadFile("classes/shopify.json")
	if err != nil {
		t.Fatal(err)
	}
	var table struct {
		Tools []struct {
			Name  string `json:"name"`
			Class Class  `json:"class"`
		} `json:"tools"`
	}
	if err := json.Unmarshal(raw, &table); err != nil {
		t.Fatal(err)
	}
	by := map[string]Class{}
	counts := map[Class]int{}
	for _, tool := range table.Tools {
		by[tool.Name] = tool.Class
		counts[tool.Class]++
		if tool.Class == ClassWrite && !slices.Contains(shopifyPlainWrites, tool.Name) {
			t.Errorf("%s is a plain write in the file, and no review says so", tool.Name)
		}
	}
	for _, n := range shopifyPlainWrites {
		if by[n] != ClassWrite {
			t.Errorf("%s: %q, want write", n, by[n])
		}
	}
	for c, want := range shopifyClassCounts {
		if counts[c] != want {
			t.Errorf("%s rows: %d, want %d", c, counts[c], want)
		}
	}
}

// An order's reads answer its order_status_url, which carries a key: Shopify
// documents it as partial authentication, opening the order's billing and
// shipping addresses and items with no sign-in for up to three weeks, and an
// app that sends a customer to it needs level 2 protected customer data.
// Whoever holds the link sees a person's address, so these reads hand out as
// a draft order's checkout link does: raised by the table, never plain reads.
func TestShopifyOrderReadsHandOutTheStatusLink(t *testing.T) {
	for _, name := range []string{"SHOPIFY_GET_ORDER", "SHOPIFY_GET_ORDERS_WITH_FILTERS", "SHOPIFY_GET_CUSTOMER_ORDERS"} {
		tool := realTool{"shopify", name, "answers an order's status link"}.managed()
		tool.ReadOnly = true
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s, marked read-only: %s by %q, want irreversible from the table", name, c, by)
		}
	}
}
