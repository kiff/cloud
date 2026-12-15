package gateway

import "testing"

// Batch 92: webhook calls batch 77's rows missed. Each one sets up, re-points, widens or resumes
// a standing send of the account's records to a URL the call names, so it should be approved at
// the irreversible floor, as batch 77's webhook twins are. No vendor below checks who owns the
// URL: Trello's HEAD check and Mailchimp's GET only need a 200 answer.

// ClickUp POST /team/{team_id}/webhook: task events with each changed field's before and after
// values go to the endpoint the call names.
func TestAClickUpWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "clickup", "CLICKUP_CREATE_WEBHOOK", "subscribes a URL to a workspace's task changes")
}

// PUT /webhook/{webhook_id} takes a replacement endpoint and events.
func TestAClickUpWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "clickup", "CLICKUP_UPDATE_WEBHOOK", "moves a ClickUp webhook to another URL")
}

// Mailchimp POST /lists/{list_id}/webhooks: each subscribe, unsubscribe and profile change posts
// the subscriber's email and merge fields to the URL.
func TestAMailchimpListWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "mailchimp", "MAILCHIMP_ADD_WEBHOOK", "subscribes a URL to an audience's subscribers")
}

// PATCH /lists/{list_id}/webhooks/{webhook_id} takes a replacement url.
func TestAMailchimpListWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "mailchimp", "MAILCHIMP_UPDATE_WEBHOOK", "moves an audience webhook to another URL")
}

// POST /batch-webhooks: each finished batch posts a response_body_url, which links to the batch's
// results (the API's answers, member data included) for ten minutes.
func TestAMailchimpBatchWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "mailchimp", "MAILCHIMP_ADD_BATCH_WEBHOOK", "subscribes a URL to every batch's results")
}

// PATCH /batch-webhooks/{batch_webhook_id} takes a replacement url.
func TestAMailchimpBatchWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "mailchimp", "MAILCHIMP_UPDATE_BATCH_WEBHOOK", "moves the batch results webhook to another URL")
}

// MailerLite POST /api/webhooks: subscriber events carry the full subscriber (email, name, phone,
// city and the other fields).
func TestAMailerLiteWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "mailerlite", "MAILERLITE_CREATE_WEBHOOK", "subscribes a URL to subscriber events")
}

// PUT /api/webhooks/{id} takes a replacement url and events.
func TestAMailerLiteWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "mailerlite", "MAILERLITE_UPDATE_WEBHOOK", "moves a MailerLite webhook to another URL")
}

// Trello POST /1/webhooks: every action on the model (a board or card) posts the action and the
// updated model, comments included, to the callbackURL.
func TestATrelloWebhookCreateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "trello", "TRELLO_CREATE_WEBHOOK", "subscribes a URL to a board's or card's changes")
}

// PUT /1/webhooks/{id} takes callbackURL, idModel and active.
func TestATrelloWebhookUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "trello", "TRELLO_UPDATE_WEBHOOKS_BY_ID_WEBHOOK", "re-points a Trello webhook")
}

// PUT /1/webhooks/{id}/callbackURL: the same stream to another URL.
func TestATrelloWebhookCallbackUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "trello", "TRELLO_UPDATE_WEBHOOKS_CALLBACK_URL_BY_ID_WEBHOOK", "moves a Trello webhook to another URL")
}

// PUT /1/webhooks/{id}/idModel: another board's changes to the URL already set.
func TestATrelloWebhookModelUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "trello", "TRELLO_UPDATE_WEBHOOKS_ID_MODEL_BY_ID_WEBHOOK", "points a Trello webhook at another board")
}

// PUT /1/webhooks/{id}/active: turns a stopped stream back on.
func TestATrelloWebhookActivateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "trello", "TRELLO_UPDATE_WEBHOOKS_ACTIVE_BY_ID_WEBHOOK", "turns a Trello webhook back on")
}

// Typeform PUT /forms/{form_id}/webhooks/{tag}: each response's answers and hidden fields go to
// the URL; verify_ssl may even be off.
func TestATypeformWebhookIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "typeform", "TYPEFORM_CREATE_OR_UPDATE_WEBHOOK", "subscribes a URL to a form's responses")
}

// Sentry PUT /api/0/sentry-apps/{id_or_slug}/: sets the integration's webhookUrl and events, so
// the full issue (and, on Business plans, each error event with its stack and request headers)
// goes to that URL for every organization that installed it.
func TestASentryCustomIntegrationUpdateIsAStandingSend(t *testing.T) {
	standingSendFloorsIrreversible(t, "sentry", "SENTRY_UPDATE_AN_EXISTING_CUSTOM_INTEGRATION", "points an integration's webhook at a URL")
}

// Supabase POST /v1/projects/{ref}/config/auth/third-party-auth: the project's APIs then trust
// JWTs from the issuer or JWKS the call names "similar to how it trusts JWTs issued by Supabase
// Auth", so another identity provider signs people in.
func TestASupabaseThirdPartyAuthLetsSomeoneIn(t *testing.T) {
	sharedAccessFloors(t, "supabase", "SUPABASE_CREATE_THIRD_PARTY_AUTH_INTEGRATION", "trusts another issuer's sign-ins")
}
