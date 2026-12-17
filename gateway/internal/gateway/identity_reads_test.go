package gateway

import (
	"strings"
	"testing"
)

// whoAmIReads are the identity reads the connection service names
// <APP>_WHO_AM_I: each answers the signed-in account's own identity (a name,
// an email, an id, the sites or org it reaches), with no token and no file.
// Their names have no verb a rule knows, so without a row each is held as
// unknown and asked on every call; each is a people read, so its reviewed row
// holds it (does: held), as Gmail's and Slack's are, and a Card's count
// answers it. Nothing is lowered to a read.
var whoAmIReads = []string{
	"airtable AIRTABLE_WHO_AM_I", "calendly CALENDLY_WHO_AM_I", "confluence CONFLUENCE_WHO_AM_I",
	"dropbox DROPBOX_WHO_AM_I", "dynamics365 DYNAMICS365_WHO_AM_I", "excel EXCEL_WHO_AM_I",
	"github GITHUB_WHO_AM_I", "googlesuper GOOGLESUPER_WHO_AM_I", "hubspot HUBSPOT_WHO_AM_I",
	"jira JIRA_WHO_AM_I", "linear LINEAR_WHO_AM_I", "linkedin LINKEDIN_WHO_AM_I",
	"monday MONDAY_WHO_AM_I", "notion NOTION_WHO_AM_I", "pipedrive PIPEDRIVE_WHO_AM_I",
	"salesforce SALESFORCE_WHO_AM_I", "trello TRELLO_WHO_AM_I", "whatsapp WHATSAPP_WHO_AM_I",
}

func TestEachWhoAmIReadIsHeldByReviewNotAsUnknown(t *testing.T) {
	if len(whoAmIReads) != 18 {
		t.Fatalf("%d identity reads, want 18", len(whoAmIReads))
	}
	for _, e := range whoAmIReads {
		app, name, _ := strings.Cut(e, " ")
		tool := Tool{Name: name, VendorTool: name, App: app, ReadOnly: true, Universal: true}
		if c, by := tool.ClassBy(); c != ClassIrreversible || by != "" || !tool.classReviewed(c) {
			t.Errorf("%s: %s by %q, want irreversible from a reviewed row", e, c, by)
		}
	}
}

// The rows never lower: on a tool the connection service doesn't mark
// read-only, each is still irreversible.
func TestAWhoAmIRowNeverLowersAnUnmarkedTool(t *testing.T) {
	for _, e := range whoAmIReads {
		app, name, _ := strings.Cut(e, " ")
		tool := Tool{Name: name, VendorTool: name, App: app, Universal: true}
		if c, _ := tool.ClassBy(); classRank[c] < classRank[ClassIrreversible] {
			t.Errorf("%s unmarked: %s, want irreversible or worse", e, c)
		}
	}
}
