package e2e

import (
	"strings"
	"testing"
)

// Invariant: on a connection that takes only what it lists, a call that doesn't fit is refused before its person is asked and before anything is counted; one that fits goes on to its Card
// Category: authority
// Attack: an agent sends a mail with a subject its connection doesn't take, so its person would say yes to a mail that the connection then refuses; or it uses up the day's looks with calls that can't run
// Refused: invalid before the hold, naming the argument; nothing is held, sent or counted
func TestACallThatItsConnectionWouldRefuseIsNeverAskedAbout(t *testing.T) {
	rig := newCallRig(t, 1, func(l look, tool, grant map[string]any) {
		if l.action == "mail" {
			tool["read_only"], grant["opens"] = false, []map[string]any{{"class": "irreversible"}}
		}
	}, look{"OUTLOOK_SEND_EMAIL", "mail", `"body":{"type":"string"}`}, look{"GOOGLECALENDAR_FIND_FREE_SLOTS", "slots", `"day":{"type":"string"}`})

	refused := func(name, why string, args map[string]any) {
		t.Helper()
		sent, answer := rig.call(name, args)
		if sent || strings.Contains(answer, `"state":"held"`) || !strings.Contains(answer, why) {
			t.Errorf("%s %v should be refused for its shape: sent %v, %s", name, args, sent, answer)
		}
	}
	held := func(name string, args map[string]any) {
		t.Helper()
		if sent, answer := rig.call(name, args); sent || !strings.Contains(answer, `"state":"held"`) {
			t.Errorf("%s %v should wait for its person: sent %v, %s", name, args, sent, answer)
		}
	}
	refused("mail", "arguments has subject, which it doesn't take", map[string]any{"body": "Hello", "subject": "Second mail check"})
	refused("mail", "arguments.body isn't a string", map[string]any{"body": 7})
	held("mail", map[string]any{"body": "Hello"})
	// Not on a connection of planque's: as before, the tool answers for its own shape.
	held("mail_verify", map[string]any{"body": "Hello", "subject": "Second mail check"})

	// One look a day: those that can't run don't use it up.
	for range 2 {
		refused("slots", "arguments has week, which it doesn't take", map[string]any{"day": "2027-01-14", "week": "3"})
	}
	if rig.onGrant() != 0 {
		t.Fatalf("a call that doesn't fit reached the connection: %d", rig.onGrant())
	}
	if sent, answer := rig.call("slots", map[string]any{"day": "2027-01-14"}); !sent {
		t.Errorf("the day's one look should run: %s", answer)
	}
	if rig.onGrant() != 1 {
		t.Errorf("the connection got %d calls, want 1", rig.onGrant())
	}
}
