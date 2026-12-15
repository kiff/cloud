package gateway

import "testing"

// signInFreeLinkAsksEveryCall checks each read-only tool asks every call: its
// answer carries a link that opens the file for whoever holds it.
func signInFreeLinkAsksEveryCall(t *testing.T, app string, slugs ...string) {
	t.Helper()
	for _, slug := range slugs {
		tool := realTool{app, slug, "answers a link that opens with no sign-in"}.managed()
		tool.ReadOnly = true
		p, err := tool.params(map[string]any{})
		if err != nil {
			t.Fatal(err)
		}
		if !asksEveryCall(p) || p[OwnerAskParam] != OwnerAskEachCall {
			t.Errorf("%s: a Card's count answers it (%s=%v %s=%v)", slug, ClassParam, p[ClassParam], OwnerAskParam, p[OwnerAskParam])
		}
	}
}

// Zendesk's attachment read answers content_url, "a full URL where the
// attachment image file can be downloaded". Zendesk says "Private attachments
// require both agents and end users to sign in to view them", a setting of the
// account that KIFF can't see, so on an account without it the link opens the
// ticket's file with no sign-in.
func TestAZendeskTicketAttachmentReadAsksEveryCall(t *testing.T) {
	signInFreeLinkAsksEveryCall(t, "zendesk", "ZENDESK_GET_ATTACHMENT")
}

// LinkedIn's image and video reads answer downloadUrl, the "Public URL to
// download/view the media asset", signed and with an expiry beside it: an
// unpublished or sponsored post's media opens for whoever holds the link.
func TestALinkedInMediaReadAsksEveryCall(t *testing.T) {
	signInFreeLinkAsksEveryCall(t, "linkedin", "LINKEDIN_GET_IMAGE", "LINKEDIN_GET_IMAGES", "LINKEDIN_GET_VIDEOS")
}
