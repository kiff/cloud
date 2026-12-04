package pages

import (
	"fmt"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// OpsMoneyView is what the tenant page's money writes need.
type OpsMoneyView struct {
	// OperatorTenant is the operator's own account, which their passkey
	// approves each write under; "" when it couldn't be read, and then
	// the money forms are not offered.
	OperatorTenant string
	// Rates says ops_discounts is on; Rate is the account's open rate (nil:
	// none), and RateUnread that it couldn't be read.
	Rates      bool
	Rate       *apiclient.OpsDiscount
	RateUnread bool
	// Outcome is what the last money write did: done, passkey, refused or
	// failed.
	Outcome string
}

// opsMoneyOutcome is the line for the last money write; "" for none.
func opsMoneyOutcome(o string) string {
	switch o {
	case "done":
		return "Done, and recorded in the audit log."
	case "passkey":
		return "Not done: it needs a fresh approval with your own passkey for your KIFF account, and you must be a money operator. Nothing changed."
	case "refused":
		return "Not done: the API refused it. The audit log and the API's log say why. Nothing changed."
	case "failed":
		return "Not done: the API couldn't be reached or failed. Check the account before trying again."
	}
	return ""
}

// opsMoneyPath is the API path a form signs; the console sends to the same
// one (apiclient.OpsMoneyPath).
func opsMoneyPath(tenantID, action string) string { return apiclient.OpsMoneyPath(tenantID, action) }

// opsRateLine is the account's rate for the operator.
func opsRateLine(d *apiclient.OpsDiscount) string {
	if d == nil {
		return "No rate."
	}
	covers := map[string]string{"plan": "the plan", "packs": "task packs", "both": "the plan and task packs"}[d.Covers]
	coupon := "its coupon is made"
	if d.Coupon == "" {
		coupon = "its coupon isn't made yet"
	}
	return fmt.Sprintf("%d%% off %s, until %s (set %s by %s, %s; why: %s).", d.Rate, covers,
		d.EndsAt.UTC().AddDate(0, 0, -1).Format("2 January 2006"), d.StartsAt.UTC().Format("2 Jan 2006"), d.SetBy, coupon, d.Why)
}

// opsRateChoices are the rates /ops offers: 5% to 50% in steps of 5. The API
// refuses one that makes a covered price end in 98 or 99.
func opsRateChoices() []string {
	out := make([]string, 0, 10)
	for r := 5; r <= 50; r += 5 {
		out = append(out, fmt.Sprint(r))
	}
	return out
}
