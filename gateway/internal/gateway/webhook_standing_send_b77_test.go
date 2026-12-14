package gateway

import "testing"

// Batch 77: a webhook is a standing send. One call, and the account's later events go to the
// URL the call names, until someone removes it. KIFF's reviewed rows already approve that
// effect at the irreversible floor: Shopify's webhook subscriptions ("Sends the store's events
// to an address outside it") and Agent Mail's webhooks ("A webhook sends every later event,
// messages included, to the address it names"). These have no row, and floor at write.

// Cal.com's event type webhook: each later booking's payload (attendees' names and emails, answers, notes) goes to subscriberUrl.
func TestACalEventTypeWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "cal", "CAL_CREATE_WEBHOOK_FOR_EVENT_TYPE", "subscribes a URL to an event type's bookings")
}

// The same for every booking in the organization.
func TestACalOrganizationWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "cal", "CAL_CREATE_ORGANIZATION_WEBHOOK_BY_ORG_ID", "subscribes a URL to an organization's bookings")
}

// The same for every booking of the user.
func TestACalUserWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "cal", "CAL_POST_WEBHOOK_EVENT", "subscribes a URL to the user's bookings")
}

// Takes a replacement subscriberUrl and triggers: it points the user's booking stream at another URL.
func TestACalWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "cal", "CAL_UPDATE_WEBHOOK_BY_ID", "moves a webhook to another URL")
}

// The same for an organization's webhook.
func TestACalOrganizationWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "cal", "CAL_UPDATE_WEBHOOK_FOR_ORGANIZATION", "moves an organization webhook to another URL")
}

// The same for a team event type's webhook.
func TestACalTeamEventTypeWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "cal", "CAL_UPDATE_TEAM_EVENT_TYPE_WEBHOOK", "moves a team event type webhook to another URL")
}

// The same for a platform OAuth client's webhook, which covers its managed users' bookings.
func TestACalOAuthClientWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "cal", "CAL_UPDATE_OAUTH_CLIENT_WEBHOOK", "moves a platform client webhook to another URL")
}

// The same for an event type's webhook (PATCH).
func TestACalEventTypeWebhookPatchIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "cal", "CAL_PATCH_WEBHOOK_EVENT_TYPE", "moves an event type webhook to another URL")
}

// Calendly's webhook subscription: each later invitee.created or canceled payload (the invitee's name, email and answers), for a user or the whole organization, goes to url.
func TestACalendlyWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "calendly", "CALENDLY_CREATE_WEBHOOKS", "subscribes a URL to invitee events")
}

// Figma's webhook: each later file update, version, comment (with its text) or library publish goes to endpoint.
func TestAFigmaWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "figma", "FIGMA_CREATE_A_WEBHOOK", "subscribes an endpoint to a team's or file's events")
}

// Takes a replacement endpoint and event_type.
func TestAFigmaWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "figma", "FIGMA_UPDATE_A_WEBHOOK", "moves a webhook to another endpoint")
}

// GitHub's repository hook: each later event the hook names (pushes, issues and their bodies, pull requests, a private repository's included) goes to config.url.
func TestAGitHubRepositoryWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "github", "GITHUB_CREATE_A_REPOSITORY_WEBHOOK", "subscribes a URL to a repository's events")
}

// The same for every repository in the organization, members' events included.
func TestAGitHubOrganizationWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "github", "GITHUB_CREATE_AN_ORGANIZATION_WEBHOOK", "subscribes a URL to an organization's events")
}

// Takes a replacement config.url and adds events.
func TestAGitHubRepositoryWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "github", "GITHUB_UPDATE_A_REPOSITORY_WEBHOOK", "moves a repository webhook to another URL")
}

// The same for an organization's hook.
func TestAGitHubOrganizationWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "github", "GITHUB_UPDATE_AN_ORGANIZATION_WEBHOOK", "moves an organization webhook to another URL")
}

// Sets the hook's url (and insecure_ssl) alone.
func TestAGitHubRepositoryWebhookConfigUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "github", "GITHUB_UPDATE_REPOSITORY_WEBHOOK_CONFIGURATION", "moves a repository webhook to another URL")
}

// The same for an organization's hook.
func TestAGitHubOrganizationWebhookConfigUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "github", "GITHUB_UPDATE_ORGANIZATION_WEBHOOK_CONFIGURATION", "moves an organization webhook to another URL")
}

// Pipedrive's webhook: each later change to the objects it names (deals, persons with their emails and phones, notes) goes to subscription_url.
func TestAPipedriveWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "pipedrive", "PIPEDRIVE_CREATE_WEBHOOK", "subscribes a URL to CRM events")
}

// Sentry's service hook: each later event or alert it names, with the event's data, goes to url.
func TestASentryWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "sentry", "SENTRY_CREATE_PROJECT_WEBHOOK_SUBSCRIPTION", "subscribes a URL to a project's events")
}

// Takes a replacement url and events.
func TestASentryWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "sentry", "SENTRY_UPDATE_WEBHOOK_CONFIGURATION_XP", "moves a service hook to another URL")
}

// Wrike's account webhook: each later task, folder or comment event in the account goes to hookUrl.
func TestAWrikeAccountWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "wrike", "WRIKE_CREATE_ACCOUNT_WEBHOOKS", "subscribes a URL to an account's task events")
}

// The same for a folder, its subfolders too when recursive.
func TestAWrikeFolderWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "wrike", "WRIKE_CREATE_FOLDER_WEBHOOK", "subscribes a URL to a folder's task events")
}

// The same for a space.
func TestAWrikeSpaceWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "wrike", "WRIKE_CREATE_SPACE_WEBHOOK", "subscribes a URL to a space's task events")
}

// Zendesk's webhook with subscriptions: each later event it names (a user or organization created or changed, with their details) goes to endpoint.
func TestAZendeskWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "zendesk", "ZENDESK_CREATE_WEBHOOK", "subscribes an endpoint to support events")
}

// Discord's Create Webhook answers the new webhook with its token: whoever holds the id and
// token posts into the channel as the webhook, with no sign-in. Reading a webhook, which
// answers the same token, asks on each call.
func TestADiscordWebhookCreateAsksAsItsReadTwinDoes(t *testing.T) {
	linkAsksAsTwin(t, "discordbot", "DISCORDBOT_CREATE_WEBHOOK", "DISCORDBOT_GET_WEBHOOK")
}

// Supabase's api-keys update takes reveal: with it, the answer is the secret key itself, which
// gives full access to the project's data, bypassing Row Level Security. The key read, which
// answers the same with the same reveal, asks on each call.
func TestASupabaseAPIKeyUpdateAsksAsItsReadTwinDoes(t *testing.T) {
	linkAsksAsTwin(t, "supabase", "SUPABASE_UPDATE_API_KEY", "SUPABASE_GET_PROJECT_API_KEY")
}

// Discord's Modify Webhook answers the updated webhook object, the one Get Webhook answers,
// whose token Discord returns for incoming webhooks; it can also move the webhook to another
// channel. Reading a webhook asks on each call.
func TestADiscordWebhookUpdateAsksAsItsReadTwinDoes(t *testing.T) {
	linkAsksAsTwin(t, "discordbot", "DISCORDBOT_UPDATE_WEBHOOK", "DISCORDBOT_GET_WEBHOOK")
}
