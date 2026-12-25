package gateway

import "strings"

// looksAfresh says whether a call asked again with no id of its own is made again: it only looks, as far as KIFF knows, so
// an answer minutes old serves nobody. Any other is a repeat of the first within the window, and its taf is told so, and
// how to ask for a second one. Where KIFF can't say, it's a repeat: that costs a call, and the other way costs a change
// made twice.
//
// It goes by what KIFF made of this call (params, as Tool.params made them), and never by its connection's mark alone. A look is:
//   - a call KIFF classes a read;
//   - one of a tool the person may say only reads (PersonMaySayRead): with that said, it's theirs to say, and without it
//     each call asks;
//   - a marked look KIFF classes higher for what it shows and not for what it changes: a payment, a colleague, a link in
//     its answer. It's marked, nothing says it destroys or moves money, and its row or what it's named for says a look.
//
// The browser's steps that read a page (browseWrites) aren't among them: each opens the page, which can act on a site.
func (t Tool) looksAfresh(params map[string]any) bool {
	class := Class(classSent(params))
	by, _ := params[ClassByParam].(string)
	if changesNothing(string(class)) || t.PersonMaySayRead(class, by) {
		return true
	}
	if !t.ReadOnly || t.DestructiveHint || t.Money || (class != ClassMoney && class != ClassIrreversible) {
		return false
	}
	return t.answersRecords() || t.namedALook()
}

// answersRecords says somebody read the tool and found that it answers records and changes none, whatever class its row
// keeps it at. A row speaks for the whole tool, so for none that pins an operation of a broader one.
func (t Tool) answersRecords() bool {
	row, ok := tableEntry(t.App, t.rowName())
	return ok && t.pinnedOperation() == "" && (row.does == "held" || row.does == "read")
}

// namedALook says what the tool is named for is a look: the operation it pins, where it pins one, whatever the tool that
// carries it is called; else its name, or its name without its app's in front. In a name nobody reviewed, no other verb
// may follow: never find_and_replace.
func (t Tool) namedALook() bool {
	_, reviewed := tableEntry(t.App, t.rowName())
	looks := func(n string) bool {
		_, rest, _ := strings.Cut(n, "_")
		return (hasPrefix(n, readVerbs) || hasPrefix(n, universalReadVerbs)) && (reviewed || !holdsAVerb(rest))
	}
	if op := t.pinnedOperation(); op != "" {
		reviewed = false
		return looks(snake(op))
	}
	name := strings.ToLower(camelWords(t.classedName()))
	if hasPrefix(name, allVerbs()) {
		return looks(name)
	}
	rest, _, ok := withoutApp(t.App, name)
	return ok && looks(rest)
}
