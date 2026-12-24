package cardwords

import (
	"cmp"
	"fmt"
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
func CategoryWords(lines []cardlines.Line, w *words.Words) ([]string, error) {
	groups := map[string]string{cardlines.GoesAhead: w.GroupGoesAhead, cardlines.AsksFirst: w.GroupAsksFirst, cardlines.HandsToYou: w.GroupHandsToYou, cardlines.Cant: w.GroupCant}
	out := make([]string, 0, len(lines))
	for _, l := range lines {
		group, ok := groups[l.Group]
		if !ok || group == "" {
			return nil, fmt.Errorf("a group %q, which KIFF has no words for", l.Group)
		}
		l.Tool = phoneName(l, w)
		switch {
		case l.Tool != "" && l.Category == cardlines.DataOut:
			// Only the calls that would let data leave, of tools whose other calls have a line of their own. With the tool
			// first, "Look up a charge · Data leaving: can't" was read as a taf that can't look up a charge.
			kind := Kind(l.Category, l.Act, l.Apps, w)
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
		default:
			name := Kind(l.Category, l.Act, l.Apps, w)
			if name == "" {
				return nil, fmt.Errorf("a category %q under %q, which KIFF has no words for", l.Category, l.Group)
			}
			out = append(out, labelled(name, group, w))
		}
	}
	return out, nil
}

// Kind is what calls of category do, in w's language, with the apps they're about ("Read in Outlook"), or "" where KIFF has
// no words for it.
func Kind(category, act string, apps []string, w *words.Words) string {
	name := map[string]string{"read": w.CatRead, "search": w.CatSearch, "change": w.CatChange, "send": w.CatSend,
		cardlines.Identity: w.CatIdentity, cardlines.DataOut: w.CatDataOut, "money": w.CatMoney, "closed": w.CatClosed}[category]
	if name == "" {
		return ""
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
