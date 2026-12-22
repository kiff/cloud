package gateway

import (
	"encoding/json"
	"testing"
)

// Invariant: a practice run looks at customers and tickets only through the calls somebody read on the vendor's page
// Category: authority
// Attack: a tool beside a read one that runs a query the agent writes, takes only an id as the vendor's delete does, reads several
// by the inputs its write takes, answers a file's link, or calls something the vendor's reference no longer has
// Refused: none is made in a practice run
func TestAPracticeRunLooksAtCustomersAndTickets(t *testing.T) {
	SetPlanqueURLs([]string{testPlanque})
	t.Cleanup(func() { SetPlanqueURLs(nil) })
	grant := testPlanque + "/mcp/acct/grt_1"
	for app, names := range map[string]map[string]bool{
		"hubspot": {
			"HUBSPOT_READ_CONTACT": true, "HUBSPOT_SEARCH_CONTACTS_BY_CRITERIA": true, "HUBSPOT_LIST_COMPANIES": true, "HUBSPOT_GET_DEAL": true, "HUBSPOT_SEARCH_TICKETS": true,
			"HUBSPOT_READ_CONTACTS": false, "HUBSPOT_SEARCH_CRM_OBJECTS_BY_CRITERIA": false,
		},
		"pipedrive": {
			"PIPEDRIVE_GET_PERSON": true, "PIPEDRIVE_LIST_DEALS": true,
			"PIPEDRIVE_GET_ALL_PERSONS": false, "PIPEDRIVE_SEARCH_PERSONS": false, "PIPEDRIVE_GET_DEAL": false,
		},
		"salesforce": {
			"SALESFORCE_GET_CONTACT": true, "SALESFORCE_GET_OPPORTUNITY": true,
			"SALESFORCE_LIST_CONTACTS": false, "SALESFORCE_RUN_SOQL_QUERY": false, "SALESFORCE_GET_ACCOUNT": false, "SALESFORCE_GET_S_OBJECT_RECORD": false,
		},
		"zendesk": {
			"ZENDESK_SEARCH_ZENDESK_ORGANIZATIONS": true,
			"ZENDESK_GET_ZENDESK_TICKET_BY_ID":     false, "ZENDESK_GET_USER": false, "ZENDESK_LIST_ZENDESK_TICKETS": false, "ZENDESK_SEARCH_ZENDESK": false,
		},
		"freshdesk": {
			"FRESHDESK_GET_CONTACTS": true, "FRESHDESK_SEARCH_COMPANY": true, "FRESHDESK_GET_SEARCH": true,
			"FRESHDESK_GET_CONTACT": false, "FRESHDESK_VIEW_TICKET": false, "FRESHDESK_EXPORT_CONTACTS": false,
		},
	} {
		for name, want := range names {
			x := Tool{Name: "x", App: app, VendorTool: name, UpstreamTool: name, ReadOnly: true, UpstreamURL: grant, Audience: grant, Mode: ModeRelay,
				InputSchema: json.RawMessage(`{"type":"object","properties":{"id":{"type":"string"}}}`)}
			params, err := x.params(map[string]any{"id": "1"})
			if err != nil {
				t.Fatalf("%s: %v", name, err)
			}
			if got := x.surelyReads(params); got != want {
				t.Errorf("%s: looked at %v, want %v", name, got, want)
			}
		}
	}
}
