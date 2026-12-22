package gateway

import (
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

// surelyReads says whether KIFF is sure this call only reads: it classes it a
// read, at its floor too, on one of planque's own grants, with nothing on it
// that asks, reaches someone or moves money, and either a reviewed row says so
// or the mark beside its name comes from a list the app can't write
// (contract.ReadMark). An app's own read-only hint is no such mark. A browser's
// step is never one: opening a page can act on a site.
func (t Tool) surelyReads(params map[string]any) bool {
	if !onPlanqueGrant(t) || t.Money || strings.HasPrefix(t.UpstreamTool, "browse_") {
		return false
	}
	if params[ClassParam] != string(ClassRead) || params[ClassFloorParam] != string(ClassRead) || params[ReachesUnboundParam] != nil || params[OwnerAskParam] != nil {
		return false
	}
	if c, ok := tableClass(t.App, t.classedName()); ok {
		return c == ClassRead
	}
	if reviewedRead(t.classedTool()) {
		return true
	}
	return contract.ValidReadMark(t.ReadMark) && !t.namesAnEffect()
}

// effectWords are what a read-only mark doesn't rule out: it says a tool writes
// nothing, not that it starts nothing. A tool whose name holds one is read in a
// practice run only when a reviewed row says it's a read.
var effectWords = []string{"export", "sync", "watch", "subscribe", "webhook", "trigger", "mark", "run", "send", "start"}

func (t Tool) namesAnEffect() bool {
	return slices.ContainsFunc(strings.Split(strings.ToLower(camelWords(t.classedName())), "_"), func(w string) bool {
		return slices.ContainsFunc(effectWords, func(e string) bool { return w == e || w == e+"s" || w == e+"ed" || w == e+"ing" })
	})
}
