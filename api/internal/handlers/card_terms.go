package handlers

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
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
func withTerms(v map[string]any, drawn json.RawMessage, terms []cardTerm) {
	lines, _ := v["category_lines"].([]map[string]any)
	if len(lines) == 0 || len(terms) == 0 {
		return
	}
	var byKind []cardlines.Line
	_ = json.Unmarshal(drawn, &byKind)
	said := make([]map[string]any, 0, len(terms))
	seen := map[[2]string]bool{}
	var bounded []cardTerm // the terms that say how much money goes ahead
	for _, t := range terms {
		group := cardlines.Cant
		if t.asks {
			group = cardlines.AsksFirst
		}
		// The lines are in their groups' order within a kind and not across them, so what goes ahead is looked for first.
		for _, ahead := range []bool{true, false} {
			i := slices.IndexFunc(byKind, func(l cardlines.Line) bool {
				return l.Category != cardlines.DataOut && (!ahead || l.Group == cardlines.GoesAhead) && slices.ContainsFunc(l.Actions, t.of)
			})
			if i >= 0 {
				group = byKind[i].Group
				break
			}
		}
		if group == cardlines.GoesAhead && t.Money {
			bounded = append(bounded, t)
		}
		if one := [2]string{group, t.Words}; !seen[one] {
			seen[one] = true
			line := map[string]any{"group": group, "category": "limit", "words": t.Words}
			if t.suggested {
				line["suggested"] = true
			}
			said = append(said, line)
		}
	}
	lines = withoutMoneySaid(lines, byKind, bounded)
	at := slices.IndexFunc(lines, func(l map[string]any) bool { return l["category"] == "unclear" || l["category"] == "closed" })
	if at < 0 {
		at = len(lines)
	}
	v["category_lines"] = slices.Insert(slices.Clone(lines), at, said...)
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
