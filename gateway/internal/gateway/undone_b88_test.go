package gateway

import "testing"

// Batch 88: calls that take out or fold away what's already in the account under a name that
// says archive, merge or ban. Each floors at irreversible, as the same app's deletes do by
// their names (HUBSPOT_DELETE_NOTE, HUBSPOT_REMOVE_DEAL, INTERCOM_DELETE_CONTACT,
// ZENDESK_MERGE_ZENDESK_TICKETS, DISCORDBOT_DELETE_MESSAGE).

// HubSpot's archive is its delete: DELETE /crm/v3/objects/{type}/{id}, or POST
// .../batch/archive, moves the record to the recycling bin, the same call HUBSPOT_DELETE_* makes.

func TestAHubSpotContactArchiveTakesItOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_CONTACT", "archives a contact")
}

func TestHubSpotContactsArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_CONTACTS", "archives many contacts")
}

func TestAHubSpotCompanyArchiveTakesItOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_COMPANY", "archives a company")
}

func TestHubSpotCompaniesArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_COMPANIES", "archives many companies")
}

func TestHubSpotDealsArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_DEALS", "archives many deals")
}

func TestAHubSpotTicketArchiveTakesItOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_TICKET", "archives a ticket")
}

func TestHubSpotTicketsArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_TICKETS", "archives many tickets")
}

func TestAHubSpotEmailArchiveTakesItOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_EMAIL", "archives an email")
}

func TestHubSpotEmailsArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_EMAILS", "archives many emails")
}

func TestAHubSpotLineItemArchiveTakesItOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_LINE_ITEM", "archives a line item")
}

func TestHubSpotLineItemsArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_BATCH_OF_LINE_ITEMS", "archives many line items")
}

func TestAHubSpotProductArchiveTakesItOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_PRODUCT", "archives a product")
}

func TestHubSpotProductsArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_PRODUCTS", "archives many products")
}

func TestAHubSpotQuoteArchiveTakesItOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_QUOTE", "archives a quote")
}

func TestHubSpotQuotesArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_BATCH_OF_QUOTES", "archives many quotes")
}

func TestAHubSpotFeedbackSubmissionArchiveTakesItOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_FEEDBACK_SUBMISSION", "archives a feedback submission")
}

func TestHubSpotFeedbackSubmissionsArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_BATCH_OF_FEEDBACK_SUBMISSIONS", "archives many feedback submissions")
}

func TestAHubSpotRecordArchivedByIDIsTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_CRM_OBJECT_BY_ID", "archives any record by its type and id")
}

func TestHubSpotRecordsArchivedInABatchAreTakenOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_BATCH_OF_OBJECTS", "archives many records of any type")
}

// DELETE /crm/v3/properties/{objectType}/{propertyName}: the property goes, and with it its value on
// every record of that type.
func TestAHubSpotPropertyArchiveTakesItsValuesOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_PROPERTY_BY_OBJECT_TYPE_AND_NAME", "archives a property and its values")
}

func TestHubSpotPropertiesArchivedInABatchTakeTheirValuesOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_BATCH_OF_PROPERTIES", "archives many properties and their values")
}

func TestAHubSpotPropertyGroupArchiveTakesItOut(t *testing.T) {
	sharedAccessFloors(t, "hubspot", "HUBSPOT_ARCHIVE_PROPERTY_GROUP", "archives a property group")
}

// POST /contacts/merge: the lead is folded into the user and is gone as a contact of its own.
func TestAnIntercomLeadMergedIntoAUserIsGone(t *testing.T) {
	sharedAccessFloors(t, "intercom", "INTERCOM_MERGE_A_LEAD_AND_A_USER", "merges a lead into a user")
}

// PUT /api/v2/organizations/{id}/merge: the losing organization's users, tickets and domains move
// to the winner and it is deleted; Zendesk says an organization merge can't be undone.
func TestAZendeskOrganizationMergeCantBeUndone(t *testing.T) {
	sharedAccessFloors(t, "zendesk", "ZENDESK_CREATE_ORGANIZATION_MERGE", "merges two organizations")
}

// PUT /guilds/{guild}/bans/{user}: the member is removed and kept out, and with
// delete_message_seconds up to a week of their messages is deleted.
func TestADiscordBanRemovesAMemberAndCanDeleteTheirMessages(t *testing.T) {
	sharedAccessFloors(t, "discordbot", "DISCORDBOT_BAN_USER_FROM_GUILD", "bans a member")
}

// POST /guilds/{guild}/bulk-ban: up to 200 members at once, their messages too.
func TestADiscordBulkBanRemovesMembersAndCanDeleteTheirMessages(t *testing.T) {
	sharedAccessFloors(t, "discordbot", "DISCORDBOT_BULK_BAN_USERS_FROM_GUILD", "bans many members")
}
