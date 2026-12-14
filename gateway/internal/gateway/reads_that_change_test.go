package gateway

import "testing"

// WhatsApp's Flow read answers, when its fields ask for preview, a
// preview_url that in Meta's reference "does not require login and can be
// shared with stakeholders", valid for 30 days; and preview.invalidate(true)
// "will generate a new link", ending the one already shared. A read by its
// name, it hands out a link that opens the Flow with no sign-in.
func TestAWhatsAppFlowReadIsReviewed(t *testing.T) {
	linkAnsweringReadIsReviewed(t, "whatsapp", "WHATSAPP_GET_FLOW")
}

// Ashby's referral form read is referralForm.info, which in Ashby's
// reference "fetches the default referral form or creates a default referral
// form if none exists", on the read permission alone: its first call can
// write.
func TestAnAshbyReferralFormReadThatCanCreateIsNotAPlainRead(t *testing.T) {
	tool := realTool{"ashby", "ASHBY_GET_REFERRAL_FORM", ""}.managed()
	tool.ReadOnly = true
	c, by := tool.ClassBy()
	// A row that names it isn't enough: a row that says read would pass that
	// check. The class itself must be at least a write, whatever the table says.
	if classRank[c] < classRank[ClassWrite] {
		t.Errorf("ASHBY_GET_REFERRAL_FORM: classed %s (by %s), though it creates the default referral form when there is none", c, by)
	}
	if tool.PersonMaySayRead(c, by) {
		t.Errorf("ASHBY_GET_REFERRAL_FORM: the person may say it only reads, though its call can create the default referral form")
	}
}
