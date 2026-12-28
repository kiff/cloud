package handlers

import (
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// toolsCategory is the category of the line that names a group's tools.
const toolsCategory = "tools"

// withTools puts the names of the tools a yes covers among v's lines by category: each once, in the group where its own calls
// go, on one line for each group that stands under Details. "Read in Outlook" names none of them, so nobody could tell which
// looks they agreed to, nor find one later. drawn are the lines as KIFF stores them, and grants the tools, as the Cards write
// them. One that has a line of its own by its name isn't said again. It answers whether the lines speak for each of grants:
// one they don't would be covered and named nowhere.
func withTools(v map[string]any, drawn []cardlines.Line, grants []string, titles map[string]string, classes map[string]tooloutcome.ToolClass, w *words.Words) bool {
	lines, _ := v["category_lines"].([]map[string]any)
	if len(lines) == 0 {
		return true
	}
	group, seen, all := groupOfEach(drawn), map[string]bool{}, true
	var tools []string
	for _, action := range grants {
		a := strings.ToLower(action)
		if seen[a] {
			continue
		}
		seen[a] = true
		if group[a] == "" {
			all = false
			continue
		}
		tools = append(tools, action)
	}
	in := map[string][]string{}
	for i, name := range toolNames(tools, drawn, titles, classes, w) {
		a := strings.ToLower(tools[i])
		if slices.ContainsFunc(drawn, func(l cardlines.Line) bool { return l.Tool != "" && slices.Contains(l.Actions, a) }) {
			continue
		}
		if g := group[a]; !slices.Contains(in[g], name) { // two with no title, of one kind, are said once
			in[g] = append(in[g], name)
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
	return all
}

// groupOfEach is the group each tool's calls go in by the Cards' lines, by its action in lower case. The line about the calls
// that would let something out is about a few of a tool's calls: its own kind's line says where it goes.
func groupOfEach(lines []cardlines.Line) map[string]string {
	group, own := map[string]string{}, map[string]bool{}
	for _, l := range lines {
		for _, a := range l.Actions {
			if a = strings.ToLower(a); group[a] == "" || !own[a] {
				group[a], own[a] = l.Group, l.Category != cardlines.DataOut
			}
		}
	}
	return group
}

// grantedOf are the tools a yes covers, in their order: those the gateway's Cards as shown grant, and those the connections it
// makes give, whose Card may be of another domain.
func grantedOf(cards []map[string]any, connects []agentdrafts.Connect) []string {
	var out []string
	for _, c := range cards {
		if d := jsonStr(c["domain"]); d != "" && !strings.EqualFold(d, gatewayDomain) {
			continue
		}
		for _, g := range jsonObjects(c["grants"]) {
			out = append(out, jsonStr(g["action"]))
		}
	}
	for _, c := range connects {
		out = append(out, c.Tools...)
	}
	return out
}
