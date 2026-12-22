package gateway

import "strings"

// A practice run (a trial that sends nothing, trial.go) reads for real, so its
// person sees their taf at work on their own things. Only what the same signed
// Card would let the taf read once it's at work: the read is decided on the
// practice's own Cards first, then on the Cards in force, counted and recorded
// as any read is. Everything else is decided and never sent.

// Nothing on the call says it's practice: KIFF's own path does
// (kiffapi.Proposal.Practice), and it only makes the decision stricter. A read
// that would ask its owner after all is refused, and nobody is asked.

// surelyReads says whether KIFF is sure this call only reads: a reviewed row
// says so, KIFF classes the call a read, at its floor too, it's on one of
// planque's own grants, and nothing on it asks, reaches someone or moves money.
// A read-only hint, the app's own or a catalogue's, isn't enough: it says a tool
// writes nothing, not that it starts nothing. A browser's step is never one:
// opening a page can act on a site.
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
	return reviewedRead(t.classedTool())
}
