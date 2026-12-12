package gateway

import "testing"

// Agent Mail's draft tools take send_at, the time Agent Mail sends the draft
// by itself, to the draft's recipients: a draft made or changed with it goes
// out with no send tool called. So making or changing a draft reaches people
// outside the account, and it is never a plain write a Card's write opening
// lets through without asking.
func TestAgentMailDraftThatSchedulesItsSendIsGated(t *testing.T) {
	for _, rt := range []realTool{
		{"agent-mail", "AGENT_MAIL_CREATE_DRAFT", "sends at send_at, to the draft's recipients"},
		{"agent-mail", "AGENT_MAIL_UPDATE_DRAFT", "sets send_at, and the draft goes at that time"},
	} {
		if c, why := rt.managed().ClassBy(); !c.Gated() {
			t.Errorf("%s %s (%s): served as %s (%s), not gated", rt.app, rt.name, rt.does, c, why)
		}
	}
}
