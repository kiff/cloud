package gateway

import "testing"

// A charge answers its receipt_url, the receipt page Stripe hosts, which opens
// with no sign-in. Stripe's charge reads are money by their name; they also
// hand out that link, so each asks every call whatever a Card counts, and
// stays money, floored at money.
func TestStripesChargeReadsHandOutTheReceiptLink(t *testing.T) {
	for _, name := range []string{"STRIPE_RETRIEVE_CHARGE", "STRIPE_LIST_CHARGES", "STRIPE_SEARCH_CHARGES"} {
		tool := realTool{"stripe", name, "answers the charge's receipt_url"}.managed()
		tool.ReadOnly = true
		c, by := tool.ClassBy()
		if c != ClassMoney {
			t.Errorf("%s: %s by %q, want money", name, c, by)
		}
		if f := tool.ClassFloor(c, by); f != ClassMoney {
			t.Errorf("%s: floor %s, want money", name, f)
		}
		if !tool.handsOut() {
			t.Errorf("%s answers a receipt link that opens with no sign-in, so it asks every call", name)
		}
	}
}
