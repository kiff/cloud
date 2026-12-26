package gateway

import (
	"strings"

	"github.com/kiff/cloud/contract"
)

// ClassFloorParam tells KIFF (apps/api GatewayClassFloorParam) the lowest
// class a Card may set for this call's tool (Grant.Kind), worked out now from
// the tables, never from the Card: a person may lower a kind KIFF only
// guessed from the tool's name, one step and never to a read, and nothing
// else. KIFF gates on the worse of the Card's kind and this floor, so a row,
// a mark or a hands_out rule added after the Card was signed raises the call
// at once.
const ClassFloorParam = contract.ParamClassFloor

// ClassFloor is the lowest class a Card's kind may give a call of class c
// (Tool.CallClassBy):
//   - c itself when anything but a name says what the tool does: its app's
//     reviewed table (a row, a condition, hands_out), a reviewed catalog
//     profile, the platform's own tools on their control host, or the app's
//     own destructive mark;
//   - c itself for money, for a name that hands out access
//     (handsOutAccess), and for a call no verb any rule knows made
//     irreversible (ClassByUnknown), which may move money under another
//     name and asks each call;
//   - c itself for a read and a write: a guessed write is never lowered to a
//     read, which runs free and unlimited;
//   - otherwise one step below c: delete to irreversible, irreversible to
//     write.
//
// The one exception is a tool the person may say only reads
// (PersonMaySayRead): its floor is a read, so the setup approval may offer
// it. KIFF never runs such a call as a read: a kind below irreversible on a
// call "unknown is closed" made irreversible only lets a Card that opened it
// and holds a count answer it, and with no count it still asks each call.
func (t Tool) ClassFloor(c Class, by string) Class {
	if t.PersonMaySayRead(c, by) {
		return ClassRead
	}
	if !c.known() || c.rank() <= ClassWrite.rank() || c == ClassMoney || by == ClassByUnknown || t.known() || t.accessNamed() || t.answerHandsOut() {
		return c
	}
	if c == ClassDelete {
		return ClassIrreversible
	}
	return ClassWrite
}

// PersonMaySayRead says whether the person may sign that a call of class c
// only reads: "unknown is closed" alone made it irreversible (by), its vendor
// marks the tool read-only (planque's read_only, the mark Reads() takes,
// never its name), and nothing else says what it does: no reviewed row or
// profile, no destructive or money mark, no name that hands out access and
// no answer shaped like a link. A tool its vendor marks as a write keeps its
// floor, whatever the person signs.
func (t Tool) PersonMaySayRead(c Class, by string) bool {
	return c == ClassIrreversible && by == ClassByUnknown && t.ReadOnly && !t.DestructiveHint && !t.Money &&
		!t.known() && !t.accessNamed() && !t.answerHandsOut()
}

// known says whether something other than the tool's name says what it
// does, so no Card may lower its class: its app's reviewed table has a row
// for it, a reviewed catalog profile declares its effect, it's one of the
// platform's own tools on its control host, or the app marks it destructive.
func (t Tool) known() bool {
	if _, ok := tableEntry(t.App, t.rowName()); ok || onlyLooksAt(t.classedTool()) {
		return true
	}
	return t.ReviewedEffect || t.opensPages() || t.DestructiveHint || (t.Control && OnControlHost(t.UpstreamURL))
}

// accessNamed says the tool's name says it hands out access (handsOutAccess),
// read as the rules read it: lower case, a camelCase name as its words.
func (t Tool) accessNamed() bool {
	name := t.classedName()
	if !strings.ContainsRune(name, '_') && strings.ToLower(name) != name {
		name = snake(name)
	}
	return handsOutAccess(strings.ToLower(name))
}
