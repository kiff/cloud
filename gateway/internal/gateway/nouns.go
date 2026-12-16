package gateway

import (
	"fmt"
	"slices"
	"strings"
)

// nounRow is one of an app's reviewed noun rows: a universal money or
// people-and-access noun that means something else in that app, so it
// doesn't raise that app's own tools (Trello's card is a card on a board, a
// to-do item, never a payment card). Everything else still raises: every
// verb, irreversible word and other noun, the vendor's destructive mark, a
// tool that hands out access, and every reviewed row. A read still needs
// planque's read-only mark and a read verb. It is reviewed as a money row
// is: Security, and a Money ✅.
type nounRow struct {
	// Noun is the universal noun, as the rules hold it ("card", "member").
	Noun string `json:"noun"`
	// On is where it doesn't raise: "all", every tool of the app, for a
	// money noun; or "reads", only a tool planque marks read-only whose name
	// after the app starts with a read verb (a two-signal read). A people
	// and access noun is "reads" only: a write of people lets one in.
	On string `json:"on"`
	// Means is what the noun names in the app.
	Means string `json:"means"`
	// Reference is the vendor's own page that shows it.
	Reference string `json:"reference"`
	Why       string `json:"why"`
	// Tools are the exact tools, by the vendor's name, the row was reviewed
	// for: the noun doesn't raise these and no other. A tool the vendor adds
	// later that names the noun keeps every raise until a review lists it
	// here (sr-vendor-live-list). A row with none stops the tables loading.
	Tools []string `json:"tools"`
}

// Where a noun row applies (nounRow.On).
const (
	nounOnAll   = "all"
	nounOnReads = "reads"
)

// credentialWords are the words that say a name reads or grants a
// credential or who can get in: a name holding one keeps every noun's
// raise, whatever its app's noun rows say (Trello's
// GET_MEMBERS_TOKENS_BY_ID_MEMBER).
var credentialWords = []string{"token", "secret", "password", "credential", "api_key", "apikey", "_key", "oauth", "session", "webhook", "invite", "invitation", "permission", "bank_account"}

// fault says what's wrong with the noun row on app's table, or "".
func (n nounRow) fault(app string) string {
	money := slices.Contains(moneyWords, n.Noun) || slices.Contains(universalMoneyNouns, n.Noun)
	access := slices.Contains(accessNouns, n.Noun)
	slug := strings.ReplaceAll(strings.ToLower(app), "-", "_")
	switch {
	case !money && !access:
		return "isn't one of the universal money or access nouns"
	case strings.Trim(n.Noun, "_") != n.Noun:
		return "is part of a word, not a noun"
	case containsAny(n.Noun, credentialWords) || containsAny(n.Noun, irreversibleWords):
		return "is a credential, access-grant or irreversible word: it always raises"
	case strings.Contains(slug, n.Noun):
		return "is in the app's own name, which still raises"
	case n.On != nounOnAll && n.On != nounOnReads:
		return `says neither "all" nor "reads"`
	case access && n.On != nounOnReads:
		return `is a people and access noun: "reads" only`
	case strings.TrimSpace(n.Means) == "":
		return "says nothing of what it means"
	case !strings.HasPrefix(n.Reference, "https://"):
		return "has no link to the vendor's reference"
	case strings.TrimSpace(n.Why) == "":
		return "has no why"
	case len(n.Tools) == 0:
		return "names no tools: a noun row covers only the tools it lists"
	}
	for i, tool := range n.Tools {
		switch {
		case !strings.Contains(strings.ToLower(tool), n.Noun):
			return fmt.Sprintf("lists %s, whose name doesn't hold the noun", tool)
		case slices.Contains(n.Tools[:i], tool):
			return fmt.Sprintf("lists %s twice", tool)
		}
	}
	return ""
}

// droppedNouns are the nouns that don't raise the tool name, whose rest is
// cut by app's own name: app's reviewed noun rows that list name on every
// tool, and with read (rest is a two-signal read) those on reads too. A row
// that doesn't list name drops nothing for it. None on a name holding a
// credential word, and none with no app (a sealed or direct connection).
func droppedNouns(app, name, rest string, read bool) []string {
	tablesOnce.Do(loadTables)
	if tablesErr != nil || app == "" || containsAny(rest, credentialWords) {
		return nil
	}
	var out []string
	for _, n := range appNouns[strings.ToLower(app)] {
		if !slices.Contains(n.Tools, name) {
			continue
		}
		if n.On == nounOnAll || (n.On == nounOnReads && read) {
			out = append(out, n.Noun)
		}
	}
	return out
}

// without is ws less the words in drop.
func without(ws, drop []string) []string {
	if len(drop) == 0 {
		return ws
	}
	out := make([]string, 0, len(ws))
	for _, w := range ws {
		if !slices.Contains(drop, w) {
			out = append(out, w)
		}
	}
	return out
}
