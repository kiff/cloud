package gateway

import "testing"

// standingSettingFloors says a call that changes a standing account setting, one that keeps
// acting on every later mail or puts something live for anyone, is approved at the floor
// KIFF's reviewed twin row gives the same effect, at either ReadOnly value, and that no
// "It only reads" lowers it.
func standingSettingFloors(t *testing.T, app, name, does string, want Class) {
	t.Helper()
	for _, readOnly := range []bool{false, true} {
		tool := realTool{app, name, does}.managed()
		tool.ReadOnly = readOnly
		class, _, by := tool.CallClassBy(map[string]any{})
		if floor := tool.ClassFloor(class, by); floor != want || tool.PersonMaySayRead(class, by) {
			t.Errorf("%s (readOnly %v): class %v by %q, floor %v (want %v), may say read %v", name, readOnly, class, by, floor, want, tool.PersonMaySayRead(class, by))
		}
	}
}

// Gmail's send-as update, the same API (users.settings.sendAs.update) under googlesuper: its
// reply_to_address sends every reply to the alias's later mail to another address, and its
// smtp_msa routes every later mail from the alias through an outside SMTP server. KIFF's gmail
// row approves its twin at the irreversible floor (does: outside).
func TestAGoogleSuperSendAsUpdateIsAStandingSend(t *testing.T) {
	standingSettingFloors(t, "googlesuper", "GOOGLESUPER_UPDATE_SEND_AS", "updates a Gmail send-as alias", ClassIrreversible)
}

// The patch (users.settings.sendAs.patch) takes the same reply_to_address and smtp_msa.
func TestAGoogleSuperSendAsPatchIsAStandingSend(t *testing.T) {
	standingSettingFloors(t, "googlesuper", "GOOGLESUPER_PATCH_SEND_AS", "patches a Gmail send-as alias", ClassIrreversible)
}

// Gmail's vacation responder (users.settings.updateVacation) under googlesuper: with
// restrictToContacts and restrictToDomain off, it replies, in the person's name, to everyone
// who writes until endTime. KIFF's gmail row approves its twin at the irreversible floor.
func TestAGoogleSuperVacationResponderIsAStandingSend(t *testing.T) {
	standingSettingFloors(t, "googlesuper", "GOOGLESUPER_UPDATE_VACATION_SETTINGS", "turns on Gmail's automatic reply", ClassIrreversible)
}

// Gmail's IMAP settings (users.settings.updateImap) under googlesuper: enabled opens the
// mailbox to an outside mail client, and autoExpunge makes its deletes final at once. KIFF's
// gmail row approves its twin at the delete floor (does: takes_out).
func TestAGoogleSuperImapSettingsTakeMailOut(t *testing.T) {
	standingSettingFloors(t, "googlesuper", "GOOGLESUPER_UPDATE_IMAP_SETTINGS", "updates Gmail's IMAP settings", ClassDelete)
}

// HubSpot's marketing email publish (marketing/v3/emails/{emailId}/publish) puts a marketing
// email live for its whole list. KIFF's shopify rows approve a publish to a sales channel at
// the irreversible floor (does: outside).
func TestAHubSpotMarketingEmailPublishIsOutside(t *testing.T) {
	standingSettingFloors(t, "hubspot", "HUBSPOT_PUBLISH_MARKETING_EMAIL", "publishes a HubSpot marketing email", ClassIrreversible)
}

// HubSpot's landing page publish applies a draft to the live public page.
func TestAHubSpotLandingPagePublishIsOutside(t *testing.T) {
	standingSettingFloors(t, "hubspot", "HUBSPOT_PUBLISH_LANDING_PAGE_DRAFT", "publishes a HubSpot landing page draft", ClassIrreversible)
}

// HubSpot's site page publish applies a draft to the live public page.
func TestAHubSpotSitePagePublishIsOutside(t *testing.T) {
	standingSettingFloors(t, "hubspot", "HUBSPOT_PUBLISH_SITE_PAGE_DRAFT", "publishes a HubSpot site page draft", ClassIrreversible)
}

// The held twins: the helper passes on what KIFF's reviewed rows already hold.
func TestStandingSettingFloorsPassOnTheHeldTwins(t *testing.T) {
	standingSettingFloors(t, "gmail", "GMAIL_UPDATE_SEND_AS", "updates a Gmail send-as alias", ClassIrreversible)
	standingSettingFloors(t, "gmail", "GMAIL_PATCH_SEND_AS", "patches a Gmail send-as alias", ClassIrreversible)
	standingSettingFloors(t, "gmail", "GMAIL_UPDATE_VACATION_SETTINGS", "turns on Gmail's automatic reply", ClassIrreversible)
	standingSettingFloors(t, "gmail", "GMAIL_UPDATE_IMAP_SETTINGS", "updates Gmail's IMAP settings", ClassDelete)
	standingSettingFloors(t, "shopify", "SHOPIFY_PUBLISH_PRODUCT_LISTING", "publishes a product listing", ClassIrreversible)
}
