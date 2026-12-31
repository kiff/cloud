package gateway

import (
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/contract"
)

// Invariant: what's said of a step before its Card is signed is what the decision does with a call of it
// Category: honesty
// Attack: a vendor's "destructive" mark makes a tool known, so its Card says that it goes ahead inside a count; and each call asks
// Refused: a tool runs inside a count only where the call itself says that its class rests on review, or that no review proves its write
func TestWhetherAStepMayRunByItself(t *testing.T) {
	stripe := func(destructive bool) Tool {
		return Tool{Name: "create_half_price_coupon", App: "stripe", VendorTool: "stripe_api_write", UpstreamTool: "stripe_api_write", Mode: ModeRelay, DestructiveHint: destructive,
			FixedArgs: json.RawMessage(`{"stripe_api_operation_id":"PostCoupons"}`), InputSchema: json.RawMessage(`{"type":"object","properties":{"name":{"type":"string"}}}`)}
	}
	named := func(app, vendor string) Tool {
		return Tool{Name: vendor, App: app, VendorTool: vendor, UpstreamTool: vendor, Mode: ModeRelay, InputSchema: json.RawMessage(`{"type":"object"}`)}
	}
	wipe := named("acme", "ACME_WIPE")
	wipe.DestructiveHint = true
	look := named("outlook", "OUTLOOK_COUNT_MESSAGES")
	look.ReadOnly = true
	for name, c := range map[string]struct {
		tool  Tool
		want  string
		known bool
	}{
		"a look somebody read":                         {look, contract.ByItselfYes, true},
		"a plain change somebody read":                 {named("slack", "SLACK_ADD_STAR"), contract.ByItselfYes, true},
		"money":                                        {named("stripe", "STRIPE_CREATE_COUPON"), contract.ByItselfWithinTotal, true},
		"a delete":                                     {named("acme", "ACME_DELETE_FILE"), contract.ByItselfWithinCount, false},
		"a write that no review proves":                {named("acme", "ACME_UPDATE_NOTE"), contract.ByItselfWithinCount, false},
		"one that no rule knows":                       {stripe(false), contract.ByItselfNever, false},
		"the same, that its vendor marks destructive":  {stripe(true), contract.ByItselfNever, true},
		"another app's, that its vendor marks as that": {wipe, contract.ByItselfNever, true},
	} {
		r := c.tool.ClassRecord()
		if r.ByItself != c.want || r.Known != c.known {
			t.Errorf("%s (%s): by itself %q and known %v, want %q and %v", name, r.Class, r.ByItself, r.Known, c.want, c.known)
		}
		// What the call says of itself to the decision (ClassReviewedParam, ClassByParam), of an irreversible one.
		if class, by := c.tool.ClassBy(); class == ClassIrreversible {
			if counts := c.tool.classReviewed(class) || by == ClassByUnproved; counts != (r.ByItself == contract.ByItselfWithinCount) {
				t.Errorf("%s: a count answers its call %v, and its record says %q", name, counts, r.ByItself)
			}
		}
	}
	for _, c := range []struct{ a, b, want string }{{contract.ByItselfYes, contract.ByItselfNever, contract.ByItselfNever}, {contract.ByItselfNever, contract.ByItselfWithinCount, contract.ByItselfNever},
		{contract.ByItselfYes, "", ""}, {"soon", contract.ByItselfNever, ""}} {
		if got := contract.ByItselfStricter(c.a, c.b); got != c.want {
			t.Errorf("%q beside %q: %q, want %q", c.a, c.b, got, c.want)
		}
	}
}
