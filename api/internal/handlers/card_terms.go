package handlers

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// cardTerm is one of a Card's terms in words, and whether past it the Card asks its owner.
type cardTerm struct {
	cardwords.Said
	card string // its Card's id
	asks bool
	// suggested is that it was the assistant's idea; its words say so.
	suggested bool
}

// withTerms puts each of the Cards' terms among a draft's lines by category, in the Card's own words: those lines say
// what goes ahead, asks or can't by kind, and hold no figure, no address and nothing a tool is kept to. The apps draw
// them in place of the Cards' own lines, so a term that isn't here is one its person signs unread.
//
// A tool's term stands in the group of the tool's own calls (drawn, the lines as KIFF stores them), since it says how
// far they go. So does a total, with the calls it counts: where any of them goes ahead, there. One of the whole Card,
// such as how long a question waits, stands where its calls go once it's reached. The terms come before what KIFF says
// of everything else. They're worded from the Cards, which the draft's version holds. With no lines there are none.
//
// That money goes ahead isn't said by kind where each of the line's tools has a term there with its figure of that
// money: the term says it, and how far. What the draft keeps is as it was (cardlines.Says).
func withTerms(v map[string]any, drawn json.RawMessage, terms []cardTerm, classes map[string]tooloutcome.ToolClass) {
	lines, _ := v["category_lines"].([]map[string]any)
	if len(lines) == 0 || len(terms) == 0 {
		return
	}
	var byKind []cardlines.Line
	_ = json.Unmarshal(drawn, &byKind)
	alone := allLeaveAlone(byKind, classes)
	said := make([]map[string]any, 0, len(terms))
	seen := map[[2]string]bool{}
	var bounded []cardTerm // the terms that say how much money goes ahead
	for _, t := range terms {
		group := t.group(byKind)
		if group == cardlines.GoesAhead && t.Money {
			bounded = append(bounded, t)
		}
		if one := [2]string{group, t.Words}; seen[one] {
			had := said[slices.IndexFunc(said, func(l map[string]any) bool { return l["group"] == group && l["words"] == t.Words })]
			if !t.Folded { // the only limit of another Card
				delete(had, "folded")
			}
			if t.inSight(group, alone) { // said of another tool too
				had[inSightKey] = true
			}
		} else {
			seen[one] = true
			line := map[string]any{"group": group, "category": "limit", "words": t.Words}
			if t.suggested {
				line["suggested"] = true
			}
			if t.AsksPast && group == cardlines.GoesAhead {
				line["asks_past"] = true // under any other heading, the heading says that it asks
			}
			if t.Folded {
				line["folded"] = true
			}
			if t.inSight(group, alone) {
				line[inSightKey] = true
			}
			if len(t.Terms) > 0 {
				line["terms"] = termsView(t.Terms, t.inSight(group, alone))
			}
			said = append(said, line)
		}
	}
	lines = withoutMoneySaid(lines, byKind, bounded)
	purchasesSayIt(lines, byKind, terms, alone)
	at := slices.IndexFunc(lines, func(l map[string]any) bool { return l["category"] == "unclear" || l["category"] == "closed" })
	if at < 0 {
		at = len(lines)
	}
	v["category_lines"] = slices.Insert(slices.Clone(lines), at, said...)
}

// termsView is a line's own terms beside it, for the apps to lay out: the line is exactly their words joined by " · ", and stays
// what's signed. An app that doesn't know them draws the line whole. inSight is whether the line stays in sight: each term that
// has to is then marked.
func termsView(terms []cardwords.Term, inSight bool) []map[string]any {
	out := make([]map[string]any, len(terms))
	for i, t := range terms {
		out[i] = map[string]any{"kind": t.Kind, "words": t.Words}
		if t.Folded {
			out[i]["folded"] = true
		}
		if inSight && t.InSight {
			out[i][inSightKey] = true
		}
	}
	return out
}

// group is where t stands: with its own tool's calls, whichever line of byKind is about them. What goes ahead is looked for
// first, since the lines are in their groups' order within a kind and not across them; then one whose every call lets something
// out; then a tool KIFF doesn't know, whose line may hold others that do otherwise. With no line it asks: nobody reads "can't"
// of what no line says is refused. A term of the whole Card, or one past which its calls ask, is where they go once it's
// reached.
func (t cardTerm) group(byKind []cardlines.Line) string {
	for _, about := range []func(cardlines.Line) bool{
		func(l cardlines.Line) bool { return l.Category != cardlines.DataOut && l.Group == cardlines.GoesAhead },
		func(l cardlines.Line) bool { return l.Category != cardlines.DataOut },
	} {
		if i := slices.IndexFunc(byKind, func(l cardlines.Line) bool { return about(l) && slices.ContainsFunc(l.Actions, t.of) }); i >= 0 {
			return byKind[i].Group
		}
	}
	if i := slices.IndexFunc(byKind, func(l cardlines.Line) bool { return slices.ContainsFunc(l.Actions, t.of) }); i >= 0 {
		return byKind[i].Group
	}
	if t.asks {
		return cardlines.AsksFirst
	}
	if t.Action == "" && len(t.Counts) == 0 {
		return cardlines.Cant
	}
	if i := slices.IndexFunc(byKind, func(l cardlines.Line) bool { return l.Category == "unclear" }); i >= 0 && !slices.ContainsFunc(byKind[i].Shut, t.of) {
		return byKind[i].Group
	} else if i >= 0 {
		return cardlines.Cant
	}
	return cardlines.AsksFirst
}

// of is whether t is about action's calls: its tool's term, or a total that counts them.
func (t cardTerm) of(action string) bool {
	same := func(a string) bool { return strings.EqualFold(a, action) }
	return t.Action != "" && same(t.Action) || slices.ContainsFunc(t.Counts, same)
}

// withoutMoneySaid is lines, drawn from byKind in its order, without the one that money goes ahead where bounded has a
// term for each of its tools.
func withoutMoneySaid(lines []map[string]any, byKind []cardlines.Line, bounded []cardTerm) []map[string]any {
	money := func(group, category any) bool { return group == cardlines.GoesAhead && category == "money" }
	var drawn []cardlines.Line
	for _, l := range byKind {
		if money(l.Group, l.Category) {
			drawn = append(drawn, l)
		}
	}
	at := -1
	return slices.DeleteFunc(slices.Clone(lines), func(v map[string]any) bool {
		if !money(v["group"], v["category"]) {
			return false
		}
		if at++; at >= len(drawn) || len(drawn[at].Actions) == 0 {
			return false
		}
		return !slices.ContainsFunc(drawn[at].Actions, func(a string) bool {
			return !slices.ContainsFunc(bounded, func(t cardTerm) bool { return t.of(a) })
		})
	})
}

// withTermsByCard puts "terms" on a draft's view: for each of its Cards, by id,
// the words of each of its terms, just as they stand among the lines by
// category. So whoever takes the person's yes holds each Card's terms as
// drawn, and keeps no rule of its own for which of a Card's lines is one. A
// Card KIFF drew no lines for isn't in it, and one with no term beyond what the
// lines by kind say has an empty list. It's on the draft and never on a Card:
// the apps refuse a Card with a key they don't know.
func withTermsByCard(v map[string]any, cards []map[string]any, terms []cardTerm) {
	if lines, _ := v["category_lines"].([]map[string]any); len(lines) == 0 {
		return
	}
	by := map[string][]string{}
	for _, c := range cards {
		if _, ok := c["lines"].([]string); ok {
			by[jsonStr(c["id"])] = []string{}
		}
	}
	for _, t := range terms {
		by[t.card] = append(by[t.card], t.Words)
	}
	v["terms"] = by
}
