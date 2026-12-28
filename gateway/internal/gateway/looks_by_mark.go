package gateway

import (
	"slices"
	"strings"
)

// looksByItsMark says whether a call of t, of class c by why, is a look by its vendor's own read-only mark, held for its name alone:
// "list my notebooks" asked at each call for the word "user" in it. A Card may then name it, and the one yes to that Card lets it go
// (SaidOf). A noun in its name neither opens nor holds it, and its mark alone opens nothing: until a Card names it, it asks as before.
//
// What KIFF can read for itself holds it whatever its mark says: the vendor's "destructive", a sum, an address or a send, a link or a
// key in its answer, a description or an argument that says it can change things, and any row of ours. So does a name that says it
// answers a key or lets somebody in, and one that begins with a change: a vendor's mark on such a name has been wrong.
func (t Tool) looksByItsMark(c Class, by string) bool {
	if c != ClassIrreversible || by != "" && by != ClassByUnknown || !t.ReadOnly || t.DestructiveHint || t.Money || t.AmountArg != "" || t.AmountPath != "" ||
		t.Control || t.caseRead || t.known() || t.accessNamed() || t.answerHandsOut() || t.reachesUnbound() || t.pinnedOperation() != "" ||
		MayChange(t.classedName(), t.Description, t.InputSchema) {
		return false
	}
	if _, draft := draftEntry(t.App, t.classedName()); draft {
		return false
	}
	return !namesAChange(t.App, t.classedName())
}

// namesAChange says whether a tool's name says that it changes something, or that it answers what lets somebody in: a verb of change
// first, with or without its app before it; one anywhere where no read verb is first; or a word for a key.
func namesAChange(app, name string) bool {
	whole := ruleName(name)
	if containsAny(whole, credentialWords) {
		return true
	}
	changes := slices.Concat(irreversibleVerbs, deleteVerbs, writeVerbs)
	names := []string{whole}
	if rest, _, ok := withoutApp(app, whole); ok {
		names = append(names, rest)
	}
	looks := false
	for _, n := range names {
		if hasPrefix(n, changes) {
			return true
		}
		looks = looks || hasPrefix(n, readVerbs) || hasPrefix(n, universalReadVerbs) || hasPrefix(n, markedReadVerbs)
	}
	if looks {
		return false
	}
	words := strings.Split(whole, "_")
	for i := range words {
		if hasPrefix(strings.Join(words[i:], "_")+"_", changes) {
			return true
		}
	}
	return false
}
