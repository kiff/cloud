package gateway

import (
	"encoding/json"
	"os"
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
		{"SHOPIFY_CREATE_PRODUCT_VARIANT", ClassIrreversible, "sells a new variant on a live product"},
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
}

// A Shopify write with no row is unproved and asks, as on any app: the table
// is what makes a write plain, never its name. The draft order's row waits
// for its full input schema, so it asks until then.
func TestShopifyWriteWithNoRowStaysUnproved(t *testing.T) {
	for _, name := range []string{"SHOPIFY_UPDATE_SOMETHING_NEW", "SHOPIFY_CREATE_DRAFT_ORDER"} {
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
	if table.App != "shopify" || len(table.Tools) != 381 {
		t.Fatalf("app %q with %d tools, want shopify with 381", table.App, len(table.Tools))
	}
	byEffect := map[string]Class{"read": ClassRead, "plain": ClassWrite, "outside": ClassIrreversible, "lets_in": ClassIrreversible, "takes_out": ClassDelete, "money": ClassMoney}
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
