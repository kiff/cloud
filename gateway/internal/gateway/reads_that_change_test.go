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
	if c, _ := tool.ClassBy(); c == ClassRead && !TableNames("ashby", "ASHBY_GET_REFERRAL_FORM") {
		t.Errorf("ASHBY_GET_REFERRAL_FORM: a plain read by its name, though it creates the default referral form when there is none, and no reviewed row says so")
	}
}
