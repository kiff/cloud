package billing

import "net/http"

// APIVersion is the Stripe API version every call from KIFF's billing names (Stripe-Version), so requests and answers
// keep one shape whatever the account's default becomes. It is the account's default when it was pinned, so pinning
// changed nothing Stripe sent or read. Moving it is a change of its own, with the sandbox runs at the new version.
const APIVersion = "2025-10-29.clover"

// setAPIVersion names APIVersion on req, unless the call already names a version of its own.
func setAPIVersion(req *http.Request) {
	if req.Header.Get("Stripe-Version") == "" {
		req.Header.Set("Stripe-Version", APIVersion)
	}
}
