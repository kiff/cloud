package gateway

import "testing"

// Shopify's REST abandoned-checkouts list (GET /checkouts.json) answers each
// checkout's abandoned_checkout_url, in Shopify's reference "the recovery URL
// that's sent to a customer so they can recover their checkout": it opens
// with no sign-in, on the cart, its prices and the buyer's details. The
// GraphQL abandonment reads that answer the same URL ask every call; this
// list, which answers it for every checkout at once, classes as a plain read
// and runs free.
func TestAShopifyAbandonedCheckoutsListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "shopify", "SHOPIFY_RETRIEVES_A_LIST_OF_ABANDONED_CHECKOUTS", "answers each checkout's recovery URL", map[string]any{"status": "open"})
}
