package gateway

import "testing"

// A draft order answers invoice_url, "the link to the checkout, which is sent
// to the customer in the invoice email" (Shopify's DraftOrder reference). The
// link opens with no sign-in: it can be copied into any message, and whoever
// holds it sees the order's lines and prices and pays. That is the same
// hosted payment page as a Stripe Checkout Session's url, so the reads that
// answer it ask on every call.
func TestAShopifyDraftOrderReadAsksEveryCall(t *testing.T) {
	for _, name := range []string{"SHOPIFY_GET_DRAFT_ORDER", "SHOPIFY_LIST_DRAFT_ORDERS"} {
		tool := realTool{"shopify", name, "answers a draft order's checkout link"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) {
			t.Errorf("%s: a Card's count answers it (%s=%v)", name, ClassParam, p[ClassParam])
		}
	}
}
