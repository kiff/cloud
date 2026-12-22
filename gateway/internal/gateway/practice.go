package gateway

import (
	"slices"
	"strings"
)

// A practice run (a trial that sends nothing, trial.go) reads for real, so its
// person sees their taf at work on their own things. Only what the same signed
// Card would let the taf read once it's at work: the read is decided on the
// practice's own Cards first, then on the Cards in force, counted and recorded
// as any read is. Everything else is decided and never sent.

// Nothing on the call says it's practice: KIFF's own path does
// (kiffapi.Proposal.Practice), and it only makes the decision stricter. A read
// that would ask its owner after all is refused, and nobody is asked.

// surelyReads says whether KIFF is sure this call only reads: its reviewed row
// says which vendor call it makes (looks), KIFF classes the call a read, at its floor too, it's on one of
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
	if row, ok := tableEntry(t.App, t.classedName()); ok {
		return row.class == ClassRead && row.looks
	}
	return reviewedRead(t.classedTool())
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
	// Known is one of howKnown.
	Known string `json:"known"`
}

// howKnown are the ways we know which call a tool makes: "stated", the tool's
// own page names it; "matched", its description and inputs fit one call of the
// vendor's and no other; "seen", it was made once on a test account and nothing
// there changed.
var howKnown = []string{"stated", "matched", "seen"}

// LooksInPractice says whether a practice run makes this tool's call for real,
// as far as the tool alone says: the same rule, on a call that sends no
// argument. A Card may still refuse a call, or hold it, and so may what a call
// asks for. It's said before the run, so a person hears what their taf won't be
// able to look at before they wait for it.
func (t Tool) LooksInPractice() bool {
	params, err := t.params(map[string]any{})
	return err == nil && t.surelyReads(params)
}

// lookedUp says whether t's reviewed row says which vendor call it makes, on one
// of planque's own grants that marks it read-only. A server that borrows an
// app's name isn't one. Money and a destructive mark are settled before this.
func lookedUp(t ClassedTool) bool {
	row, ok := tableEntry(t.App, t.Name)
	return ok && row.looks && t.Planque && t.ReadOnly
}

func (l looks) fault(class Class) string {
	method, path, _ := strings.Cut(l.Call, " ")
	switch {
	case class != ClassRead:
		return "is on a tool that doesn't only read"
	case method != "GET" && method != "POST" || !strings.HasPrefix(path, "/"):
		return "names no call: a GET, or a POST the page says only reads, and its path"
	case !strings.HasPrefix(l.Page, "https://"):
		return "names no page of the vendor's"
	case !slices.Contains(howKnown, l.Known):
		return "doesn't say how we know the tool makes that call"
	}
	return ""
}
