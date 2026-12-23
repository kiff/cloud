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
	asks bool
}

// withTerms puts each of the Cards' terms among a draft's lines by category, in the Card's own words: those lines say
// what goes ahead, asks or can't by kind, and hold no figure, no address and nothing a tool is kept to. The apps draw
// them in place of the Cards' own lines, so a term that isn't here is one its person signs unread.
//
// A tool's term stands in the group of the tool's own calls (drawn, the lines as KIFF stores them), since it says how
// far they go. One of the whole Card stands where its calls go once it's reached. The terms come before what KIFF says
// of everything else. They're worded from the Cards, which the draft's version holds. With no lines there are none.
func withTerms(v map[string]any, drawn json.RawMessage, terms []cardTerm) {
	lines, _ := v["category_lines"].([]map[string]any)
	if len(lines) == 0 || len(terms) == 0 {
		return
	}
	var byKind []cardlines.Line
	_ = json.Unmarshal(drawn, &byKind)
	said := make([]map[string]any, 0, len(terms))
	seen := map[[2]string]bool{}
	for _, t := range terms {
		group := cardlines.Cant
		if t.asks {
			group = cardlines.AsksFirst
		}
		if i := slices.IndexFunc(byKind, func(l cardlines.Line) bool {
			return t.Action != "" && l.Category != cardlines.DataOut && slices.Contains(l.Actions, strings.ToLower(t.Action))
		}); i >= 0 {
			group = byKind[i].Group
		}
		if one := [2]string{group, t.Words}; !seen[one] {
			seen[one] = true
			said = append(said, map[string]any{"group": group, "category": "limit", "words": t.Words})
		}
	}
	at := slices.IndexFunc(lines, func(l map[string]any) bool { return l["category"] == "unclear" || l["category"] == "closed" })
	if at < 0 {
		at = len(lines)
	}
	v["category_lines"] = slices.Insert(slices.Clone(lines), at, said...)
}
