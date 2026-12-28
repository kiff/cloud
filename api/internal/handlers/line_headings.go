package handlers

import (
	"encoding/json"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/words"
)

// A Card is read in one language, and an app's own headings are in its phone's: so each line says its heading in words, and what
// its calls do, beside the group and the category that an app goes by. An app that knows neither draws its own, as before.
const (
	groupWordsKey    = "group_words"
	categoryWordsKey = "category_words"
)

// withHeadings puts on each of v's lines by category the heading of its group, in w's language. A line that says what a change does
// has none: "No longer: list files" is no thing that an agent can't do.
func withHeadings(v map[string]any, w *words.Words) {
	lines, _ := v["category_lines"].([]map[string]any)
	for _, l := range lines {
		switch l["category"] {
		case moreCategory, goneCategory, movedCategory:
			continue
		}
		group, _ := l["group"].(string)
		if said := w.GroupHeading(group); said != "" {
			l[groupWordsKey] = said
		}
	}
}

// saysKind is what l's calls do, in w's language, for the small line beside it on an approval; or "" where the Card leaves its
// calls less than that: a tool that adds an event could invite somebody, and on a Card that lets it add one with no guest,
// "Send" beside "with no guest" would say two things. narrowed are the tools a Card opens for one value of a call (narrowedTools).
func saysKind(l cardlines.Line, narrowed map[string]bool, w *words.Words) string {
	if slices.ContainsFunc(l.Actions, func(a string) bool { return narrowed[strings.ToLower(a)] }) {
		return ""
	}
	return cardwords.Kind(l.Category, l.Act, l.Actions, nil, w)
}

// narrowedTools are the tools that a draft's cards open for one value of a call alone, by their action in lower case.
func narrowedTools(cards json.RawMessage) map[string]bool {
	var cs []struct {
		Grants []struct {
			Action string `json:"action"`
			Opens  []struct {
				Argument string `json:"argument"`
			} `json:"opens"`
		} `json:"grants"`
	}
	_ = json.Unmarshal(cards, &cs)
	out := map[string]bool{}
	for _, c := range cs {
		for _, g := range c.Grants {
			for _, o := range g.Opens {
				if o.Argument != "" {
					out[strings.ToLower(g.Action)] = true
				}
			}
		}
	}
	return out
}
