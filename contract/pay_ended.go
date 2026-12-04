package contract

// PayEnded is every step a not_ordered pay may name as where it ended
// (planque's purchase_result "ended", payjob.Ended there): the pay task's own
// two, before the browser worker runs, and the worker's steps before anything
// is clicked. It's a step's name only, never a page's or an error's words.
//
// Each hop checks a value against this list (the gateway before it reports a
// pull to KIFF, KIFF before it keeps it on the case and again before it
// answers a pay's status), and anything else is "", the generic "not bought",
// never passed on. It never changes an outcome, a case's state or what's
// charged: a case ends not bought on not_ordered whatever it says.
//
// testdata/pay-ended.json is the list's file (TestPayEndedIsTheVectorsList
// holds this map to it). kiff/tafs's contracts/pay-ended.json is a byte for
// byte copy, which tafs cloud, planque and kiff/agents hold their own lists
// to, so a change here is copied there in the same piece of work.
var payEnded = map[string]bool{
	// The pay task's own, before the worker runs.
	"card_unread": true, "card_not_this_case": true,
	// The browser worker's steps.
	"busy": true, "case_not_fillable": true, "no_pay_guard": true, "not_approved": true, "egress": true, "off_site": true,
	"chrome_missing": true, "profile_dir": true, "profile_sweep": true, "proxy": true, "core_dumps": true,
	"chrome_start": true, "attach": true, "open": true, "redirected": true, "checkout_differs": true, "address": true,
	"pay_control": true, "payment_frame": true, "fill": true, "read_again": true, "checkout_changed": true,
	"address_after_fill": true, "pay_control_changed": true, "arm": true,
}

// PayEndedStep is ended when it's a step on the list, else "": a value that
// isn't one (page text, a long string, one with a newline) is dropped whole,
// never trimmed or cut to fit.
func PayEndedStep(ended string) string {
	if payEnded[ended] {
		return ended
	}
	return ""
}

// PayEndedSteps is the list, for tests that hold a copy to it.
func PayEndedSteps() []string {
	out := make([]string, 0, len(payEnded))
	for s := range payEnded {
		out = append(out, s)
	}
	return out
}
