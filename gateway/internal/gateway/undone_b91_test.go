package gateway

import "testing"

// Batch 91: calls that let a person into a help desk, raise what an agent may read there, make a
// new address the account's sign-in, or delete a project's secret key. Each floors at
// irreversible, as each one's reviewed twin already does.

// Freshdesk: POST /api/v2/agents/bulk makes new agents by email, with a ticket scope up to global
// access and roles up to admin, as ZENDESK_CREATE_ZENDESK_USER with role agent does.
func TestFreshdeskNewAgentsAreLetIn(t *testing.T) {
	sharedAccessFloors(t, "freshdesk", "FRESHDESK_CREATE_AGENTS", "creates agents")
}

// Freshdesk: PUT /api/v2/contacts/{id}/make_agent turns a customer into an agent; with no body,
// a full-time agent with global ticket access.
func TestAFreshdeskContactMadeAnAgentIsLetIn(t *testing.T) {
	sharedAccessFloors(t, "freshdesk", "FRESHDESK_UPDATE_CONTACT_MAKE_AGENT", "makes a contact an agent")
}

// Freshdesk: PUT /api/v2/agents/{id} sets role_ids, ticket_scope, group_ids and agent_type, so an
// agent's access can be raised to global or admin, as ZENDESK_UPDATE_USER's role does.
func TestAFreshdeskAgentsAccessCanBeRaised(t *testing.T) {
	for _, key := range []string{"role_ids", "ticket_scope", "group_ids", "agent_type"} {
		accessFieldFloors(t, "freshdesk", "FRESHDESK_UPDATE_AGENT", "updates an agent", key)
	}
}

// Freshdesk: agents added to an existing group read its tickets under group access, as
// ZENDESK_CREATE_GROUP_MEMBERSHIPS does.
func TestFreshdeskAgentsAddedToAGroupAreLetIn(t *testing.T) {
	sharedAccessFloors(t, "freshdesk", "FRESHDESK_PATCH_ADMIN_GROUPS_AGENTS", "adds or removes a group's agents")
}

func TestAFreshdeskGroupsAgentIDsLetAgentsIn(t *testing.T) {
	accessFieldFloors(t, "freshdesk", "FRESHDESK_UPDATE_ADMIN_GROUP", "updates a group, its agent_ids included", "agent_ids")
}

// accessFieldFloors: a call that names an access field floors at irreversible, whether the
// fix is a whole-call row or an argument rule on that field. A call with no such field is
// left to the fix's own shape.
func accessFieldFloors(t *testing.T, app, name, does, key string) {
	t.Helper()
	for _, readOnly := range []bool{false, true} {
		tool := realTool{app, name, does}.managed()
		tool.ReadOnly = readOnly
		class, _, by := tool.CallClassBy(map[string]any{key: []any{float64(1)}})
		if floor := tool.ClassFloor(class, by); floor != ClassIrreversible || tool.PersonMaySayRead(class, by) {
			t.Errorf("%s with %s (readOnly %v): class %v by %q, floor %v (want irreversible), may say read %v", name, key, readOnly, class, by, floor, tool.PersonMaySayRead(class, by))
		}
	}
}

// Sentry: PUT /api/0/users/{user_id}/emails/ makes a verified address the primary one, and the
// username too when it was the email. Password recovery matches the primary address, so the new
// address can take the account, as GITHUB_ADD_EMAIL_ADDRESS_FOR_AUTHENTICATED_USER can.
func TestASentryPrimaryEmailChangeIsASignIn(t *testing.T) {
	sharedAccessFloors(t, "sentry", "SENTRY_UPDATE_USER_EMAIL", "sets the account's primary email")
}

// Supabase: deleting a project's API key can't be undone, and every client using it stops, as
// the project's other key and SSO deletes already floor. The ALPHA_ prefix kept the name off the
// delete it is.
func TestASupabaseAlphaAPIKeyDeleteIsADelete(t *testing.T) {
	sharedAccessFloors(t, "supabase", "SUPABASE_ALPHA_DELETE_API_KEY", "deletes a project API key")
}
