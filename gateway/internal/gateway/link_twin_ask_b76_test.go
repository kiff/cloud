package gateway

import "testing"

// linkAsksAsTwin: tool answers a link that opens something with no sign-in,
// or lets someone in, as twin does; KIFF's reviewed table marks twin
// hands_out, so it asks on each call. tool asks as twin does, at either
// ReadOnly value.
func linkAsksAsTwin(t *testing.T, app, tool, twin string) {
	t.Helper()
	tw := realTool{app, twin, "x"}.managed()
	if tw.ownerAsk() != OwnerAskEachCall {
		t.Fatalf("%s no longer asks each call: the case needs its twin", twin)
	}
	for _, readOnly := range []bool{false, true} {
		tl := realTool{app, tool, "x"}.managed()
		tl.ReadOnly = readOnly
		if got := tl.ownerAsk(); got != OwnerAskEachCall {
			t.Errorf("%s (readOnly %v): ask %q, its twin %s asks each call", tool, readOnly, got, twin)
		}
	}
}

// Supabase Storage's createSignedUrl answers a time-limited URL that downloads
// a private object with no sign-in ("protect the returned URL"). Its upload
// twin, and the signed object download, ask on each call.
func TestASupabaseSignedDownloadURLAsksAsItsUploadTwinDoes(t *testing.T) {
	linkAsksAsTwin(t, "supabase", "SUPABASE_CREATE_SIGNED_DOWNLOAD_URL", "SUPABASE_CREATE_SIGNED_UPLOAD_URL")
}

// The same, for many objects in one call (createSignedUrls).
func TestSupabaseSignedDownloadURLsAskAsTheirUploadTwinDoes(t *testing.T) {
	linkAsksAsTwin(t, "supabase", "SUPABASE_CREATE_SIGNED_DOWNLOAD_URLS", "SUPABASE_CREATE_SIGNED_UPLOAD_URL")
}

// Salesforce's ContentDistribution makes a public link to a file (its
// DistributionPublicUrl): anyone with it views and downloads the file with no
// sign-in. Reading the file's content, which answers its bytes, asks on each
// call.
func TestASalesforceFileShareLinkAsksAsTheFileContentReadDoes(t *testing.T) {
	linkAsksAsTwin(t, "salesforce", "SALESFORCE_CREATE_FILE_SHARE_LINK", "SALESFORCE_GET_FILE_CONTENT")
}

// Cal.com's team invite link lets whoever holds it join the team, and see and
// take its bookings as a member. Cal.com's private links, which only let
// someone book, ask on each call.
func TestACalTeamInviteLinkAsksAsItsPrivateLinksDo(t *testing.T) {
	linkAsksAsTwin(t, "cal", "CAL_CREATE_TEAM_INVITE_LINK", "CAL_UPDATE_PRIVATE_LINK")
}

// Calendly's share makes a one-time booking link for an event type, as a
// single-use scheduling link does, and that one asks on each call.
func TestACalendlyShareAsksAsASingleUseSchedulingLinkDoes(t *testing.T) {
	linkAsksAsTwin(t, "calendly", "CALENDLY_CREATE_SHARE", "CALENDLY_CREATE_SINGLE_USE_SCHEDULING_LINK")
}

// WhatsApp's group invite link, rotated and answered by this call, lets
// whoever holds it join the group and read what's posted there from then on.
// No WhatsApp row hands out an invite yet; the same as every link that lets
// people in, it asks on each call.
func TestAWhatsAppGroupInviteLinkAsksOnEachCall(t *testing.T) {
	for _, readOnly := range []bool{false, true} {
		tl := realTool{"whatsapp", "WHATSAPP_CREATE_GROUP_INVITE_LINK", "x"}.managed()
		tl.ReadOnly = readOnly
		if got := tl.ownerAsk(); got != OwnerAskEachCall {
			t.Errorf("WHATSAPP_CREATE_GROUP_INVITE_LINK (readOnly %v): ask %q, want each_call", readOnly, got)
		}
	}
}
