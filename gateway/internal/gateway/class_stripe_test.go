package gateway

import (
	"encoding/json"
	"os"
	"slices"
	"strings"
	"testing"
)

type stripeTable struct {
	Tools []struct {
		Name  string `json:"name"`
		Class Class  `json:"class"`
		Why   string `json:"why"`
	} `json:"tools"`
}

func readStripeTable(t *testing.T) stripeTable {
	t.Helper()
	raw, err := os.ReadFile("classes/stripe.json")
	if err != nil {
		t.Fatal(err)
	}
	var f stripeTable
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatal(err)
	}
	return f
}

// KIFF's class for each of Stripe's tools is the reviewer's, never lower
// (classes/stripe.json), and the rules alone never class one lower than the
// table either. planque's read_only stands in for the vendor's hint: true
// only for the file's reads.
func TestKIFFClassesStripeAsTheReviewerDoes(t *testing.T) {
	f := readStripeTable(t)
	if len(f.Tools) != 428 {
		t.Fatalf("the file has %d tools, the catalog 428", len(f.Tools))
	}
	seen := map[string]bool{}
	for _, tool := range f.Tools {
		if seen[tool.Name] {
			t.Errorf("%s is in the file twice", tool.Name)
		}
		seen[tool.Name] = true
		if !strings.HasPrefix(tool.Name, "STRIPE_") || strings.TrimSpace(tool.Why) == "" {
			t.Errorf("%s: a row names a catalog tool and says why", tool.Name)
		}
		ro := tool.Class == ClassRead
		if got := Classify(ClassedTool{App: "stripe", Name: tool.Name, ReadOnly: ro}); got != tool.Class {
			t.Errorf("%s: KIFF says %s, the reviewer %s", tool.Name, got, tool.Class)
		}
		if got := Classify(ClassedTool{App: "stripe", Name: tool.Name, ReadOnly: ro, Universal: true}); classRank[got] < classRank[tool.Class] {
			t.Errorf("%s on the universal classes: %s, under the reviewer's %s", tool.Name, got, tool.Class)
		}
	}
}

// stripePlainWrites are the only Stripe tools the table proves a plain write:
// each stays in the account, moves no money, reaches no one and can be
// undone. A row the file lowers to write, from any class, is caught here.
var stripePlainWrites = []string{
	"STRIPE_ACTIVATE_BILLING_ALERT", "STRIPE_CREATE_BILLING_ALERT", "STRIPE_CREATE_BILLING_METER",
	"STRIPE_CREATE_CUSTOMER", "STRIPE_CREATE_CUSTOMER_TAX_ID", "STRIPE_CREATE_ENTITLEMENT_FEATURE",
	"STRIPE_CREATE_PLAN", "STRIPE_CREATE_PREVIEW_INVOICE", "STRIPE_CREATE_PRICE", "STRIPE_CREATE_PRODUCT",
	"STRIPE_CREATE_REPORT_RUN", "STRIPE_CREATE_SHIPPING_RATE", "STRIPE_CREATE_TAX_CALCULATION",
	"STRIPE_CREATE_TAX_ID", "STRIPE_CREATE_TAX_RATE", "STRIPE_CREATE_TERMINAL_LOCATION", "STRIPE_CREATE_TEST_CLOCK",
	"STRIPE_DEACTIVATE_BILLING_ALERT",
	"STRIPE_POST_V1_CUSTOMERS_SEARCH_CUSTOMERS",
	"STRIPE_POST_V1_PLANS_OVERVIEW", "STRIPE_POST_V1_TAX_RATES_TAX_RATE2", "STRIPE_REACTIVATE_BILLING_METER",
	"STRIPE_SUCCEED_TEST_TERMINAL_READER_INPUT_COLLECTION", "STRIPE_TIMEOUT_TEST_TERMINAL_READER_INPUT_COLLECTION",
	"STRIPE_UPDATE_BILLING_METER", "STRIPE_UPDATE_CUSTOMER_BALANCE_TXN", "STRIPE_UPDATE_TERMINAL_LOCATION",
	"STRIPE_UPDATE_TERMINAL_READER", "STRIPE_WHO_AM_I",
}

// stripeClassCounts are the table's rows per class. A row moved from one
// class to another (money to irreversible, delete to write) changes them.
// Nine reads and one write moved to irreversible (hands_out link): retrieving
// and listing file links, and files with their links, answer the same public
// url as creating one; retrieving, listing and searching invoices answer a
// finalized invoice's hosted page and PDF; and retrieving, listing and
// updating a Checkout Session answer an open session's hosted payment page.
// Each opens with no sign-in.
// A SetupIntent's retrieve and list, and a Financial Connections Session's
// retrieve, moved from read to irreversible (hands_out credential): each
// answers its client_secret, which with the public publishable key confirms
// the SetupIntent or starts the session's account linking.
var stripeClassCounts = map[Class]int{ClassRead: 145, ClassWrite: 29, ClassIrreversible: 68, ClassDelete: 17, ClassMoney: 169}

// stripeReviewed are rows the reviewer classed above what the rules alone
// give, one or more per class, with what the call does that its name
// doesn't say. Each is pinned, so a file that lowers it to the rule's class
// fails here even where the rule test above still passes.
var stripeReviewed = []struct {
	name  string
	class Class
	does  string
}{
	{"STRIPE_CREATE_SUBSCRIPTION", ClassMoney, "bills the customer's saved card"},
	{"STRIPE_CREATE_CUSTOMER_SUBSCRIPTION", ClassMoney, "bills the customer's saved card"},
	{"STRIPE_CREATE_SUBSCRIPTION_SCHEDULE", ClassMoney, "bills on a schedule"},
	{"STRIPE_UPDATE_SUBSCRIPTION", ClassMoney, "changes what is billed, and with which card"},
	{"STRIPE_CREATE_CUSTOMER_BALANCE_TRANSACTION", ClassMoney, "credits or debits by its amount"},
	{"STRIPE_CREATE_COUPON", ClassMoney, "lowers what customers pay"},
	{"STRIPE_UPDATE_CUSTOMER", ClassMoney, "sets a balance, a coupon or the default card"},
	{"STRIPE_UPDATE_EXTERNAL_ACCOUNT", ClassMoney, "changes where payouts go"},
	{"STRIPE_FINALIZE_INVOICE", ClassMoney, "makes the invoice payable and charges it"},
	{"STRIPE_SEND_INVOICE", ClassMoney, "asks a customer to pay"},
	{"STRIPE_CREATE_ACCOUNT_SESSION", ClassIrreversible, "lets someone into the account"},
	{"STRIPE_CREATE_FILE_LINK", ClassIrreversible, "makes a file readable by anyone with the link"},
	{"STRIPE_GET_FILE_LINKS_LINK", ClassIrreversible, "answers a file link's public url"},
	{"STRIPE_LIST_FILE_LINKS", ClassIrreversible, "answers file links' public urls"},
	{"STRIPE_GET_FILES_FILE", ClassIrreversible, "answers a file with its links' public urls"},
	{"STRIPE_LIST_FILES", ClassIrreversible, "answers files with their links' public urls"},
	{"STRIPE_GET_INVOICES_INVOICE", ClassIrreversible, "answers an invoice's hosted page and PDF links"},
	{"STRIPE_LIST_INVOICES", ClassIrreversible, "answers invoices' hosted page and PDF links"},
	{"STRIPE_SEARCH_INVOICES", ClassIrreversible, "answers invoices' hosted page and PDF links"},
	{"STRIPE_RETRIEVE_CHECKOUT_SESSION", ClassIrreversible, "answers an open session's hosted payment page"},
	{"STRIPE_LIST_CHECKOUT_SESSIONS", ClassIrreversible, "answers open sessions' hosted payment pages"},
	{"STRIPE_POST_V1_CHECKOUT_SESSIONS_RETRIEVE_A_CHECKOUT", ClassIrreversible, "answers the session it edits, its hosted payment page included"},
	{"STRIPE_ATTACH_PRODUCT_FEATURE", ClassIrreversible, "grants a feature to every customer of the product"},
	{"STRIPE_UPDATE_EVENT_DESTINATION", ClassIrreversible, "decides where the account's events go"},
	{"STRIPE_SET_READER_DISPLAY", ClassIrreversible, "shows a cart to a person at a reader"},
	{"STRIPE_UPDATE_PRODUCT", ClassIrreversible, "changes what payers see at checkout"},
	{"STRIPE_DELETE_CUSTOMERS_CUSTOMER", ClassDelete, "removes a customer"},
	{"STRIPE_DELETE_TEST_CLOCK", ClassDelete, "removes a test clock and its objects"},
}

func TestTheStripeTableKeepsItsReviewedClasses(t *testing.T) {
	f := readStripeTable(t)
	by := map[string]Class{}
	counts := map[Class]int{}
	for _, tool := range f.Tools {
		by[tool.Name] = tool.Class
		counts[tool.Class]++
		if tool.Class == ClassWrite && !slices.Contains(stripePlainWrites, tool.Name) {
			t.Errorf("%s is a plain write in the file, and no review says so", tool.Name)
		}
	}
	for _, n := range stripePlainWrites {
		if by[n] != ClassWrite {
			t.Errorf("%s: %q, want write", n, by[n])
		}
	}
	for c, want := range stripeClassCounts {
		if counts[c] != want {
			t.Errorf("%s rows: %d, want %d", c, counts[c], want)
		}
	}
	for _, r := range stripeReviewed {
		if by[r.name] != r.class {
			t.Errorf("%s (%s): %q, want %s", r.name, r.does, by[r.name], r.class)
		}
		// On the path a managed call takes, the table's row is the class,
		// reviewed, and never the unproved write's.
		tool := realTool{"stripe", r.name, r.does}.managed()
		if c, why := tool.ClassBy(); c != r.class || why == ClassByUnproved {
			t.Errorf("%s served: %s by %q, want %s", r.name, c, why, r.class)
		}
	}
}
