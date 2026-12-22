package gateway

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/kiff/cloud/contract"
)

// A practice run (a trial that sends nothing, trial.go) reads for real, so its
// person sees their taf at work on their own things. Only what the same signed
// Card would let the taf read once it's at work: the read is decided on the
// practice's own Cards first, then on the Cards in force, counted and recorded
// as any read is. Everything else is decided and never sent.

// Nothing on the call says it's practice: KIFF's own path does
// (kiffapi.Proposal.Practice), and it only makes the decision stricter. A read
// that would ask its owner after all is refused, and nobody is asked.

// practiceNotKept stands in, on KIFF's record, for what a practice run looked at.
const practiceNotKept = "[A practice run looked at this. KIFF doesn't keep what it saw.]"

// surelyReads says whether KIFF is sure this call only reads: its reviewed row
// says which vendor call it makes (looks), KIFF classes the call a read, at its floor too, it's on one of
// planque's own grants, and nothing on it asks, reaches someone or moves money.
// A read-only hint, the app's own or a catalogue's, isn't enough: it says a tool
// writes nothing, not that it starts nothing. A browser's step has no such row:
// opening a page can act on a site.
func (t Tool) surelyReads(params map[string]any) bool {
	if !onPlanqueGrant(t) || t.Money {
		return false
	}
	if params[ClassParam] != string(ClassRead) || params[ClassFloorParam] != string(ClassRead) || params[ReachesUnboundParam] != nil || params[OwnerAskParam] != nil {
		return false
	}
	return t.howLookIsKnown() != ""
}

// howLookIsKnown is how the tool's reviewed row says we know which vendor call it
// makes (contract.PracticeKnown), "" for a tool whose row doesn't say, or that has
// none.
func (t Tool) howLookIsKnown() string {
	row, ok := tableEntry(t.App, t.classedName())
	if !ok || row.class != ClassRead || row.looksInputs != nil && !t.takesOnly(row.looksInputs) {
		return ""
	}
	return row.looks
}

// takesOnly says whether the tool as it runs takes no input but these, the ones
// somebody read. A tool may take fewer: a connection narrowed to one folder does.
// One it takes that nobody read may do anything (Stripe's expand answers another
// record), so the tool isn't the one its row was read for. An input a connection
// renames counts by the vendor's own name (planque's x-vendor-param), and the
// call's id is planque's. A schema that can't be read, or that may name inputs
// anywhere but in its properties, isn't one that takes only these.
func (t Tool) takesOnly(inputs []string) bool {
	var schema map[string]any
	if json.Unmarshal(t.InputSchema, &schema) != nil || schema == nil {
		return false
	}
	for k := range schema {
		if !schemaWalked[k] || k == "anyOf" || k == "oneOf" || k == "allOf" || k == "patternProperties" {
			return false
		}
	}
	if more := schema["additionalProperties"]; more != nil && more != false {
		return false
	}
	props, ok := schema["properties"].(map[string]any)
	if !ok && schema["properties"] != nil {
		return false
	}
	for name, p := range props {
		if name == t.IdempotencyArg && name != "" {
			continue
		}
		if prop, _ := p.(map[string]any); prop != nil {
			if vendor, renamed := prop["x-vendor-param"].(string); renamed {
				name, _, _ = strings.Cut(vendor, ".")
			}
		}
		if !slices.Contains(inputs, name) {
			return false
		}
	}
	return true
}

// looks is what a person read about a tool the table says only reads: the call
// it makes at the vendor, the vendor's own page that says what that call does,
// and how we know our tool makes that one. A row without it may rest on a mark
// and a verb in the tool's name, which is no reason to look at somebody's things
// before they've started their taf.
type looks struct {
	// Call is the method and path, as the vendor's reference writes them.
	Call string `json:"call"`
	Page string `json:"page"`
	// Known is one of contract.PracticeKnown.
	Known string `json:"known"`
	// Published is the version of the vendor's own description of its API the row
	// was held to, for an app whose vendor publishes one, and Inputs the tool's
	// inputs as they were read. A tool that takes another as it runs is no look
	// (takesOnly) until somebody reads its row again.
	Published string   `json:"published,omitempty"`
	Inputs    []string `json:"inputs,omitempty"`
}

// postsThatOnlyRead are the vendors' calls that only read though they're a POST,
// since what to look for goes in the body: each with the vendor's page that says
// so. A row can't say it on its own word, and no test tells a search from an
// append by its shape, so each one is added here, by hand, with its own review.
var postsThatOnlyRead = map[string]string{
	// "Returns one or more ranges of values that match the specified data filters."
	"POST /v4/spreadsheets/{spreadsheetId}/values:batchGetByDataFilter": "https://developers.google.com/workspace/sheets/api/reference/rest/v4/spreadsheets.values/batchGetByDataFilter",
	// "Search for contacts by filtering on properties, searching through associations, and sorting results."
	"POST /crm/v3/objects/contacts/search": "https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/contacts/search/search-contacts",
	// "Search for companies by filtering on properties, searching through associations, and sorting results."
	"POST /crm/v3/objects/companies/search": "https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/companies/search/search-companies",
	// "Search for deals using specified criteria and filters."
	"POST /crm/v3/objects/0-3/search": "https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/deals/search/search-deals",
	// "Search for tickets by filtering on properties, searching through associations, and sorting results."
	"POST /crm/v3/objects/tickets/search": "https://developers.hubspot.com/docs/api-reference/legacy/crm/objects/tickets/search/search-tickets",
}

// LooksInPractice says whether a practice run makes this tool's calls for real,
// as far as the tool alone says. It's said before the run, so a person hears what
// their taf won't look at before they wait for it. So it never says no where the
// run would look: what a call's arguments add, or its Card, only makes the run
// stricter, and may still stop a look this said yes to.
func (t Tool) LooksInPractice() bool {
	c, _ := t.ClassBy()
	return onPlanqueGrant(t) && !t.Money && c == ClassRead && t.howLookIsKnown() != ""
}

// lookedUp says whether t's reviewed row says which vendor call it makes, on one
// of planque's own grants that marks it read-only. A server that borrows an
// app's name isn't one. Money and a destructive mark are settled before this.
func lookedUp(t ClassedTool) bool {
	row, ok := tableEntry(t.App, t.Name)
	return ok && row.looks != "" && t.Planque && t.ReadOnly
}

func (l looks) fault(class Class) string {
	method, path, _ := strings.Cut(l.Call, " ")
	post, reads := postsThatOnlyRead[l.Call]
	switch {
	case class != ClassRead:
		return "is on a tool that doesn't only read"
	case !reads && method != "GET" || !strings.HasPrefix(path, "/"):
		return "names no call: a GET, or one of postsThatOnlyRead, and its path"
	case reads && l.Page != post:
		return "names another page than postsThatOnlyRead does for its POST"
	case !strings.HasPrefix(l.Page, "https://"):
		return "names no page of the vendor's"
	case !contract.ValidPractice(l.Known):
		return "doesn't say how we know the tool makes that call"
	}
	return ""
}
