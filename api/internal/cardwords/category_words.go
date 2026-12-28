package cardwords

import (
	"cmp"
	"fmt"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/words"
)

// CategoryWords are the lines in w's language: a category's name labelled
// with its group's words ("Money: asks you first"), and the unclear line as
// its own sentence for its group, and a line for one tool by its name ("Open a
// page: asks you first"). What lets something or somebody out is said first, and then
// whose calls it's about ("Share something, or invite someone or let them in, with Drive · Read a file: can't"). A group or category KIFF has no words for
// is an error, never a guessed line.
// beyond says the taf may act past these lines: it holds Cards already, which may send or change by those, or it hands its
// work on to another agent. What it can't do is then "anything else", as it is wherever a line does more than look.
func CategoryWords(lines []cardlines.Line, beyond bool, w *words.Words) ([]string, error) {
	groups := map[string]string{cardlines.GoesAhead: w.GroupGoesAhead, cardlines.AsksFirst: w.GroupAsksFirst, cardlines.HandsToYou: w.GroupHandsToYou, cardlines.Cant: w.GroupCant}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		group, ok := groups[l.Group]
		if !ok || group == "" {
			return nil, fmt.Errorf("a group %q, which KIFF has no words for", l.Group)
		}
		l.Tool = phoneName(l, w)
		switch {
		case l.Site != "":
			line := w.SearchesAlone(l.Site)
			if line == "" || l.Category != "search" || l.Group != cardlines.GoesAhead {
				return nil, fmt.Errorf("a search on %q under %q, which KIFF has no words for", l.Site, l.Group)
			}
			out = append(out, line)
		case l.Tool != "" && l.Category == cardlines.DataOut:
			// Only the calls that would let data leave, of tools whose other calls have a line of their own. With the tool
			// first, "Look up a charge · Data leaving: can't" was read as a taf that can't look up a charge.
			kind := Kind(l.Category, l.Act, l.Actions, l.Apps, w)
			if kind == "" {
				return nil, fmt.Errorf("a category %q under %q, which KIFF has no words for", l.Category, l.Group)
			}
			out = append(out, labelled(kind+" · "+l.Tool, group, w))
		case l.Tool != "":
			out = append(out, labelled(appended(l.Tool, l.Apps), group, w))
		case l.Category == "unclear" && l.Group == cardlines.AsksFirst:
			out = append(out, w.LineUnclearAsks)
		case l.Category == "unclear" && l.Group == cardlines.Cant:
			out = append(out, w.LineUnclearCant)
		case l.Category == "closed" && l.Group == cardlines.Cant && OnlyLooks(lines, beyond):
			out = append(out, w.LineClosedCantAll)
		case l.Category == "closed" && l.Group == cardlines.Cant:
			out = append(out, w.LineClosedCant)
		default:
			name := Kind(l.Category, l.Act, l.Actions, l.Apps, w)
			if name == "" {
				return nil, fmt.Errorf("a category %q under %q, which KIFF has no words for", l.Category, l.Group)
			}
			out = append(out, labelled(name, group, w))
		}
	}
	return out, nil
}

// Kind is what calls of category do, in w's language, with the apps they're about ("Read in Outlook"), or "" where KIFF has
// no words for it. A look's own words are the browser's, pages and results: where none of actions is one of its tools, and no
// app is known, it's a look and no more ("Read").
func Kind(category, act string, actions, apps []string, w *words.Words) string {
	name := map[string]string{"read": w.CatRead, "search": w.CatSearch, "change": w.CatChange, "send": w.CatSend,
		cardlines.Identity: w.CatIdentity, cardlines.DataOut: w.CatDataOut, "money": w.CatMoney}[category]
	if name == "" {
		return ""
	}
	if category == "read" && len(apps) == 0 && !slices.ContainsFunc(actions, cardlines.Browser) {
		return cmp.Or(w.ReadAny(), name)
	}
	return cmp.Or(w.KindIn(category, act, apps), appended(name, apps))
}

// appended is a name with the apps it's about after it.
func appended(name string, apps []string) string {
	if len(apps) == 0 {
		return name
	}
	return name + " · " + strings.Join(apps, ", ")
}

// OnlyLooks says a draft's lines are those of a new taf that only looks: each line reads or searches, and nothing else is on
// it but what it can't do, the step it can't tell among it. A step it can't tell that asks first is more than a look, since a
// yes may let it change something. A taf that holds Cards already, or hands its work on, never only looks (beyond).
func OnlyLooks(lines []cardlines.Line, beyond bool) bool {
	if beyond {
		return false
	}
	for _, l := range lines {
		switch {
		case l.Category == "read" || l.Category == "search":
		case (l.Category == "closed" || l.Category == "unclear") && l.Group == cardlines.Cant:
		default:
			return false
		}
	}
	return true
}

// Folded says a line stands under Details on the card before a yes, on the same card and word for word: the step it can't
// tell, which is what a person would expect. A line on money, a change, a send, a share or what's closed never is.
func Folded(l cardlines.Line) bool {
	return l.Category == "unclear" && l.Group == cardlines.Cant
}
