package gateway

import "testing"

// Batch 104: a read the reviewed table calls plain whose answer carries a
// credential by KIFF's own list (accessCredentialProps names client_secret).

// Stripe: retrieving a SetupIntent with the account's secret key answers the
// SetupIntent object, client_secret included (Stripe's reference shows it in
// the retrieve example). Stripe: the client secret is "Used for client-side
// retrieval using a publishable key" and "should not be stored, logged, or
// exposed to anyone other than the customer": with the account's publishable
// key, which is public, its holder reads the SetupIntent and confirms it with
// a payment method of their own choosing. stripe.json reviews the tool as a
// plain read, so with no stored output schema it runs free.
func TestAStripeSetupIntentReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "stripe", "STRIPE_GET_SETUP_INTENT", "answers the SetupIntent's client secret", map[string]any{"intent": "seti_1"})
}
