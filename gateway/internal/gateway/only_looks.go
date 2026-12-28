package gateway

import (
	"regexp"
	"slices"
	"strings"

	"github.com/kiff/cloud/contract"
)

// onlyLooks are an app's tools that only look, by their names at the vendor: somebody read each against the vendor's own API,
// and Read says what they found. A word in a name says nothing of what a call does (LIST_ISSUES_BY_TEAM_ID lists issues), so
// on planque's grants these are reads whatever their names say (onlyLooksAt).
//
// A row of the same tool stands wherever this doesn't: off planque's grants, or where the vendor doesn't mark it read-only.
type onlyLooks struct {
	Read  string   `json:"read"`
	Tools []string `json:"tools"`
	// About is what a look on the list tells of people, by its tool's name (contract.AboutValue): it asks until a Card opens it by
	// that, and is a look like the others then (lookAbout).
	About map[string][]string `json:"about"`
}

// fault is why the list can't stand beside its app's rows, or "". A tool whose row says it hands out a key, changes
// something, moves money, deletes, or is another class by what a call sends isn't one that only looks, and neither is one
// nobody reviewed (a draft row): the two would say different things. One whose row says it hands out a link may be on it
// where the row says where that link is (linkPlace): it holds wherever the answer comes whole, and on planque's grants the
// link is left out of a look's (rowHolds).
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
		case ok && row.handsOut == HandsOutLink && !row.linkSaid:
			return "names " + name + ", whose row says it hands out a link, and not where in its answer that is"
		}
	}
	for name, words := range o.About {
		if !slices.Contains(o.Tools, name) || contract.AboutValue(words) == "" {
			return "says of " + name + " what it tells of people, and it isn't on the list, or the words aren't KIFF's"
		}
	}
	return ""
}

// lookAbout is what t's answer tells of people where t is a look somebody read (onlyLooksAt), or "".
func lookAbout(t ClassedTool) string {
	if !onlyLooksAt(t) {
		return ""
	}
	name := t.Name
	if t.Operation != "" {
		name = sameLook(t)
	}
	return looksAbout[strings.ToLower(t.App)][name]
}

// about is what the answer of t's calls tells of people, or "". A refund case's own look tells the agent nothing: its answer stays
// with KIFF.
func (t Tool) about() string {
	if t.caseRead {
		return ""
	}
	if about := lookAbout(t.classedTool()); about != "" {
		return about
	}
	row, _ := tableEntry(t.App, t.rowName())
	return row.about
}

// linkPlace reads what a row says of where the link it hands out is: in fields by name, or signed the way a published format
// says; and kept, the fields beside them whose link stays. said is whether it says where, and ok whether what it says can be:
// a row that hands out no link has no place for one, one that keeps some says where the other is, no field is named twice, and
// each is letters, digits and the marks a vendor writes names with.
func linkPlace(handsOut string, in, kept []string, signed bool) (said, ok bool) {
	if len(in) == 0 && !signed {
		return false, len(kept) == 0
	}
	if handsOut != HandsOutLink {
		return false, false
	}
	named := slices.Concat(in, kept)
	for i, field := range named {
		if slices.Contains(named[:i], field) || !linkField.MatchString(field) {
			return false, false
		}
	}
	return true, true
}

var linkField = regexp.MustCompile(`^[@_A-Za-z0-9][A-Za-z0-9_.]*[A-Za-z0-9]$`)

// onlyLooksAt says t is a read by two signals and no word: its vendor marks it read-only, and somebody read what it does
// (onlyLooks). Only on one of planque's grants, which leaves out of a look's answer any link that lets its holder in, and
// never for a tool marked destructive or money, or the platform's own. One that pins an operation is the named tool's look it's
// the same call as (sameLook), and otherwise none.
//
// What an answer's shape says still holds (Tool.shapeHandsOut), and so does a rule on what a call sends (handsOutOnCall): a
// key a vendor adds later is seen there.
func onlyLooksAt(t ClassedTool) bool {
	if !t.Planque || !t.ReadOnly || t.Destructive || t.Money || t.Control {
		return false
	}
	name := t.Name
	if t.Operation != "" {
		name = sameLook(t)
	}
	return name != "" && listedLook(t.App, name)
}

// narrowedLook says t pins the operation of a look somebody read (sameLook), and is one.
func (t Tool) narrowedLook() bool { return t.pinnedOperation() != "" && onlyLooksAt(t.classedTool()) }

// listedLook says somebody read app's tool name, by its name at the vendor, and found that it only looks (onlyLooks).
func listedLook(app, name string) bool {
	tablesOnce.Do(loadTables)
	return tablesErr == nil && slices.Contains(looksOnly[strings.ToLower(app)], name)
}

// rowHolds says whether what t's row hands out holds t's calls. A key always does. A link does, but not on a tool somebody
// read and found to only look (onlyLooksAt): the link never reaches the taf, so asking about it protects nobody.
func (t Tool) rowHolds(handsOut string) bool {
	return handsOut != "" && (handsOut != HandsOutLink || !onlyLooksAt(t.classedTool()))
}
