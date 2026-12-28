package handlers

import (
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/words"
)

// toolsCategory is the category of the line that names a group's tools.
const toolsCategory = "tools"

// withTools puts the names of the tools a yes covers among v's lines by category: each once, in the group where its own calls go, on
// one line for each group that stands under Details. "Read in Outlook" names none of them, so nobody could tell which looks they
// agreed to, nor find one later. drawn are the lines as KIFF stores them, and grants the tools the Cards grant, as they write them;
// titles are the names those are read by. One that has a line of its own by its name isn't said again, and none is said that no Card
// grants. A tool that no line speaks for makes the whole list unsaid (false): it would be covered and named nowhere.
func withTools(v map[string]any, drawn []cardlines.Line, grants []string, titles map[string]string, w *words.Words) bool {
	lines, _ := v["category_lines"].([]map[string]any)
	if len(lines) == 0 {
		return true
	}
	// The line about the calls that would let something out is about a few of a tool's calls: its own kind's line says where it goes.
	group, own, named := map[string]string{}, map[string]bool{}, map[string]bool{}
	for _, l := range drawn {
		for _, a := range l.Actions {
			if a = strings.ToLower(a); group[a] == "" || !own[a] {
				group[a], own[a] = l.Group, l.Category != cardlines.DataOut
			}
			named[a] = named[a] || l.Tool != ""
		}
	}
	in, seen := map[string][]string{}, map[string]bool{}
	for _, action := range grants {
		a := strings.ToLower(action)
		if seen[a] {
			continue
		}
		seen[a] = true
		if group[a] == "" {
			return false
		}
		if !named[a] {
			in[group[a]] = append(in[group[a]], toolNamed(action, titleOf(action, titles)))
		}
	}
	for _, g := range []string{cardlines.GoesAhead, cardlines.AsksFirst, cardlines.HandsToYou, cardlines.Cant} {
		if len(in[g]) == 0 {
			continue
		}
		// After that group's last line, or last of all.
		at := len(lines)
		for i, l := range lines {
			if l["group"] == g {
				at = i + 1
			}
		}
		lines = slices.Insert(slices.Clone(lines), at, map[string]any{"group": g, "category": toolsCategory, "words": strings.Join(in[g], w.ListSep), "folded": true})
	}
	v["category_lines"] = lines
	return true
}

// grantedOf are the gateway tools that Cards as shown grant, in their order.
func grantedOf(cards []map[string]any) []string {
	var out []string
	for _, c := range cards {
		if d := jsonStr(c["domain"]); d != "" && !strings.EqualFold(d, gatewayDomain) {
			continue
		}
		for _, g := range jsonObjects(c["grants"]) {
			out = append(out, jsonStr(g["action"]))
		}
	}
	return out
}
