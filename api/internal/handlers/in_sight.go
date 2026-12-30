package handlers

import (
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// inSightKey marks, on a line by category, that nobody may be asked for their yes without having it in sight: what the agent does
// by itself that can't be taken back, and how far. An approval that shows a few lines and opens the rest on a tap keeps these. Each
// app reads the mark, so none works it out by itself; one that doesn't know it draws every line, as before.
const inSightKey = "in_sight"

// saysInSightKey says, on a new agent's draft, that its lines carry that mark wherever it's due: with it and no line marked, there's
// nothing that has to stay in sight; without it nobody said, and an app draws the whole card. A change's card isn't one of these.
const saysInSightKey = "says_in_sight"

// leavesAlone are the tools, by their actions in lower case, that by l go ahead by themselves with calls that move money, send,
// delete or can't be undone: l is about what goes ahead, and KIFF's class for the tool says the rest, never its name. all are the
// lines l stands among: of a tool whose plain calls KIFF tells from those that reach somebody (tooloutcome.ToolClass.Sheds), l is
// about the plain ones alone where the others have a line of their own. A tool with no class KIFF can find is one that can't be
// undone.
func leavesAlone(l cardlines.Line, all []cardlines.Line, classes map[string]tooloutcome.ToolClass) []string {
	if l.Group != cardlines.GoesAhead || l.Category == "read" || l.Category == "search" {
		return nil
	}
	if l.Category != "change" || l.Act == cardlines.Delete {
		return l.Actions
	}
	var out []string
	for _, a := range l.Actions {
		tc, ok := toolClassOf(classes, a)
		plain := tc.Sheds && slices.ContainsFunc(all, func(o cardlines.Line) bool { return o.Category == cardlines.DataOut && slices.Contains(o.Actions, a) })
		if !ok || tc.Class != mandate.ClassWrite && tc.Class != mandate.ClassRead && !plain {
			out = append(out, a)
		}
	}
	return out
}

// allLeaveAlone are the tools that any of lines says leavesAlone of.
func allLeaveAlone(lines []cardlines.Line, classes map[string]tooloutcome.ToolClass) []string {
	var out []string
	for _, l := range lines {
		out = append(out, leavesAlone(l, lines, classes)...)
	}
	return out
}

// inSight says whether the term t, standing in group, is how far one of alone goes by itself: a figure, a total or a place of its
// person's own. KIFF's own stop isn't.
func (t cardTerm) inSight(group string, alone []string) bool {
	return group == cardlines.GoesAhead && !t.Folded && !t.Ceiling && slices.ContainsFunc(alone, func(a string) bool { return t.of(strings.ToLower(a)) })
}

// purchasesSayIt takes the mark off the line that money goes ahead where, for each of its tools, the line of what it buys by itself
// stays in sight: that one says it too, and how far.
func purchasesSayIt(lines []map[string]any, byKind []cardlines.Line, terms []cardTerm, alone []string) {
	for _, l := range byKind {
		if l.Group != cardlines.GoesAhead || l.Category != "money" {
			continue
		}
		if slices.ContainsFunc(l.Actions, func(a string) bool {
			return !slices.ContainsFunc(terms, func(t cardTerm) bool {
				return len(t.Terms) > 0 && t.of(a) && t.inSight(t.group(byKind), alone)
			})
		}) {
			return // one of them has no such line
		}
	}
	for _, v := range lines {
		if v["group"] == cardlines.GoesAhead && v["category"] == "money" {
			delete(v, inSightKey)
		}
	}
}
