package gateway

import "testing"

// Stripe: retrieving a SetupIntent with the account's secret key answers the
// SetupIntent object, client_secret included. Stripe says the client secret
// "should not be stored, logged, or exposed to anyone other than the
// customer": with the account's publishable key, which is public, whoever
// holds it reads the SetupIntent and confirms it with a payment method of
// their own choosing. A read that answers it hands out access, so it asks
// every call, whatever its stored output schema says.
func TestAStripeSetupIntentReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "stripe", "STRIPE_GET_SETUP_INTENT", "answers the SetupIntent's client secret", map[string]any{"intent": "seti_1"})
}

// Listing SetupIntents answers the same objects, each with its client_secret.
func TestAStripeSetupIntentListAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "stripe", "STRIPE_LIST_SETUP_INTENTS", "answers each SetupIntent's client secret", map[string]any{})
}

// A Financial Connections Session answers its client_secret too, which with the
// account's publishable key starts the session's account-linking flow.
func TestAStripeFinancialConnectionsSessionReadAsksEveryCall(t *testing.T) {
	readHandsOutAsksEveryCall(t, "stripe", "STRIPE_GET_FINANCIAL_CONNECTIONS_SESSIONS_SESSION", "answers the session's client secret", map[string]any{"session": "fcsess_1"})
}
