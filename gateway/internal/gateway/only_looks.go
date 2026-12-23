package gateway

import (
	"slices"
	"strings"
)

// onlyLooks are an app's tools that only look, by their names at the vendor: somebody read each against the vendor's own API,
// and Read says what they found. A word in a name says nothing of what a call does (LIST_ISSUES_BY_TEAM_ID lists issues), so
// on planque's grants these are reads whatever their names say (onlyLooksAt).
//
// A row of the same tool stands wherever this doesn't: off planque's grants, or where the vendor doesn't mark it read-only.
type onlyLooks struct {
	Read  string   `json:"read"`
	Tools []string `json:"tools"`
}

// fault is why the list can't stand beside its app's rows, or "". A tool whose row says it hands out a key, changes
// something, moves money, deletes, or is another class by what a call sends isn't one that only looks, and neither is one
// nobody reviewed (a draft row): the two would say different things. One whose row says it hands out a link may be on it:
// the row holds wherever the answer comes whole, and on planque's grants the link is left out of a look's (rowHolds).
func (o onlyLooks) fault(rows, drafts map[string]tableTool) string {
	if strings.TrimSpace(o.Read) == "" || len(o.Tools) == 0 {
		return "says nothing of what was read, or names no tool"
	}
	for i, name := range o.Tools {
		row, ok := rows[name]
		_, draft := drafts[name]
		switch {
		case strings.TrimSpace(name) == "" || slices.Contains(o.Tools[:i], name):
			return "names a tool twice, or none: " + name
		case draft:
			return "names " + name + ", whose row is a draft"
		case ok && (row.handsOut == HandsOutCredential || row.class == ClassWrite || row.class == ClassMoney || row.class == ClassDelete || row.condition != nil || row.operation != nil || len(row.fixed) > 0):
			return "names " + name + ", whose row says it does more than look"
		}
	}
	return ""
}

// onlyLooksAt says t is a read by two signals and no word: its vendor marks it read-only, and somebody read what it does
// (onlyLooks). Only on one of planque's grants, which leaves out of a look's answer any link that lets its holder in, and
// never for a tool marked destructive or money, one that pins an operation, or the platform's own.
//
// What an answer's shape says still holds (Tool.shapeHandsOut), and so does a rule on what a call sends (handsOutOnCall): a
// key a vendor adds later is seen there.
func onlyLooksAt(t ClassedTool) bool {
	if !t.Planque || !t.ReadOnly || t.Destructive || t.Money || t.Control || t.Operation != "" {
		return false
	}
	tablesOnce.Do(loadTables)
	return tablesErr == nil && slices.Contains(looksOnly[strings.ToLower(t.App)], t.Name)
}

// rowHolds says whether what t's row hands out holds t's calls. A key always does. A link does, but not on a tool somebody
// read and found to only look (onlyLooksAt): the link never reaches the taf, so asking about it protects nobody.
func (t Tool) rowHolds(handsOut string) bool {
	return handsOut != "" && (handsOut != HandsOutLink || !onlyLooksAt(t.classedTool()))
}
