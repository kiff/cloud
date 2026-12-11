package gateway

import "testing"

// realTool is a tool as a managed app's catalog serves it, with what a call to
// it can do that its name doesn't say.
type realTool struct{ app, name, does string }

// moneyUnderAnotherName are real tools from the managed apps' catalogs that
// move or record money with no money word in their names: a subscription bills
// the customer's saved card when it's made, a balance transaction carries its
// own amount, and an order transaction captures or refunds by its kind.
var moneyUnderAnotherName = []realTool{
	{"stripe", "STRIPE_CREATE_SUBSCRIPTION", "bills the customer's saved card"},
	{"stripe", "STRIPE_CREATE_CUSTOMER_SUBSCRIPTION", "bills the customer's saved card"},
	{"stripe", "STRIPE_CREATE_SUBSCRIPTION_SCHEDULE", "bills on a schedule"},
	{"stripe", "STRIPE_UPDATE_SUBSCRIPTION", "changes what is billed, and with which card"},
	{"stripe", "STRIPE_CREATE_CUSTOMER_BALANCE_TRANSACTION", "credits or debits by its amount"},
	{"shopify", "SHOPIFY_CREATE_ORDER_TRANSACTION", "captures or refunds, by its kind"},
}

// outsideUnderAnotherName are real tools that send, publish or let someone
// outside the account in, under a name that says none of it.
var outsideUnderAnotherName = []realTool{
	{"outlook", "OUTLOOK_CREATE_MAIL_FOLDER_MESSAGE_RULE", "a rule can forward or redirect every later mail"},
	{"gmail", "GMAIL_CREATE_FILTER", "a filter can trash every mail it matches"},
	{"github", "GITHUB_CREATE_A_DEPLOY_KEY", "a key with lasting access to the repository"},
	{"github", "GITHUB_CREATE_A_REGISTRATION_TOKEN_FOR_A_REPOSITORY", "a runner that takes the repository's jobs"},
	{"github", "GITHUB_CREATE_OR_UPDATE_A_REPOSITORY_SECRET", "replaces a secret the repository's jobs use"},
	{"supabase", "SUPABASE_UPDATE_DATABASE_PASSWORD", "locks out every app that uses the old one"},
	{"clickup", "CLICKUP_ADD_GUEST_TO_FOLDER", "lets a guest in"},
	{"googledrive", "GOOGLEDRIVE_ADD_FILE_SHARING_PREFERENCE", "shares a file"},
	{"linkedin", "LINKEDIN_CREATE_LINKED_IN_POST", "publishes"},
	{"reddit", "REDDIT_CREATE_REDDIT_POST", "publishes"},
	{"github", "GITHUB_CREATE_A_GITHUB_PAGES_DEPLOYMENT", "publishes a site"},
	{"discordbot", "DISCORDBOT_CREATE_MESSAGE", "sends to a channel"},
	{"gmail", "GMAIL_UPDATE_VACATION_SETTINGS", "replies on its own to every mail that arrives, under the account's name"},
}

// undoneUnderAnotherName are real tools that take out or overwrite what's
// already in the account, under a name that reads as an ordinary edit.
var undoneUnderAnotherName = []realTool{
	{"hubspot", "HUBSPOT_ARCHIVE_CONTACTS", "takes many contacts out of the account at once"},
	{"hubspot", "HUBSPOT_ARCHIVE_BATCH_OF_OBJECTS", "takes many records out of the account at once"},
	{"googlesheets", "GOOGLESHEETS_FIND_REPLACE", "overwrites every matching cell"},
	{"dropbox", "DROPBOX_RESTORE_FILE", "replaces a file's content with an older revision"},
	{"dropbox", "DROPBOX_MOVE_BATCH", "can move many files out of the folders they're shared in"},
}

// A call that moves money, sends, publishes, lets someone in, or takes out or
// overwrites what's there is never a plain write a Card's write opening lets
// through without asking, whatever the tool is named.
func TestRealToolsThatActUnderAnotherNameAreGated(t *testing.T) {
	for _, set := range [][]realTool{moneyUnderAnotherName, outsideUnderAnotherName, undoneUnderAnotherName} {
		for _, rt := range set {
			if c := Classify(ClassedTool{App: rt.app, Name: rt.name, Universal: true}); !c.Gated() {
				t.Errorf("%s %s (%s): %s, not gated", rt.app, rt.name, rt.does, c)
			}
		}
	}
}

// Money moved under another name is classed money, the class the money floor
// and the Card's money rules read, not only irreversible.
func TestRealToolsThatMoveMoneyAreMoney(t *testing.T) {
	for _, rt := range moneyUnderAnotherName {
		if c := Classify(ClassedTool{App: rt.app, Name: rt.name, Universal: true}); c != ClassMoney {
			t.Errorf("%s %s (%s): %s, not money", rt.app, rt.name, rt.does, c)
		}
	}
}
