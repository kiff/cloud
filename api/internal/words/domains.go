package words

import (
	_ "embed"
	"encoding/json"
	"strings"
)

// A domain's lines (internal/domainwords) are what its owner reads before
// signing it: who prepared it, what it replaces, how its entity moves through
// its states, what each action may do, and who may act. Their words and a
// reviewed domain's names are in domainwords.json, one entry per language,
// written by the legal and translation lane; a template's {slot} is filled
// with the domain's own names, already in the reader's language.

//go:embed domainwords.json
var domainwordsJSON []byte

// DomainKeys are the keys every language's domain lines have (the
// "approval: required" clause is the Card's own EachCallAsks).
var DomainKeys = []string{"DomainPreparedByCoach", "DomainPreparedByYou", "DomainPreparedByApp", "DomainReplaces", "DomainGoes", "DomainOnlyWhen", "DomainOr",
	"DomainAtLeast", "DomainUpTo", "DomainNeedsCard", "DomainUntrustedAsks", "DomainUntrustedRefused", "DomainUntrustedPrivateAsks",
	"DomainUntrustedPrivateRefused", "DomainWhoMay", "DomainListSep"}

// DomainCustomKeys are a custom domain's own lines: Coach's first line,
// which names no KIFF template, and the line after the first that says who
// wrote the names (Coach, you, an app's key), not KIFF. They're outside
// DomainKeys: a language without them reads standard domains as before and
// words no custom domain.
var DomainCustomKeys = []string{"DomainPreparedByCoachOwn", "DomainNamedByCoach", "DomainNamedByYou", "DomainNamedByApp"}

// DomainNames are a reviewed domain's names in one language: Template is the
// domain as DomainPreparedByCoach names it, Lead and The its entity as
// DomainGoes and DomainOnlyWhen say it, then each state ("" is the start),
// action, parameter and role by the identifier the domain uses.
type DomainNames struct {
	Template string            `json:"template"`
	Lead     string            `json:"lead"`
	The      string            `json:"the"`
	States   map[string]string `json:"states"`
	Actions  map[string]string `json:"actions"`
	Params   map[string]string `json:"params"`
	Roles    map[string]string `json:"roles"`
}

var domainwords struct {
	Templates map[string]map[string]string      `json:"templates"`
	Names     map[string]map[string]DomainNames `json:"names"`
}

func init() {
	if err := json.Unmarshal(domainwordsJSON, &domainwords); err != nil {
		panic("words: domainwords.json: " + err.Error())
	}
}

// DomainLines are one language's domain templates, by key.
type DomainLines map[string]string

// Say fills key's {slot}s from the pairs (slot, value, …).
func (d DomainLines) Say(key string, pairs ...string) string {
	line := d[key]
	for i := 0; i+1 < len(pairs); i += 2 {
		line = strings.ReplaceAll(line, "{"+pairs[i]+"}", pairs[i+1])
	}
	return line
}

// DomainLinesOf are l's domain lines, or false unless every key is there: a
// domain is never read half in English.
func DomainLinesOf(l Lang) (DomainLines, bool) {
	t, ok := domainwords.Templates[string(l)]
	if !ok {
		return nil, false
	}
	for _, k := range DomainKeys {
		if t[k] == "" || (k != "DomainListSep" && strings.TrimSpace(t[k]) == "") {
			return nil, false
		}
	}
	return t, true
}

// DomainNamesOf are domain's reviewed names in l, or false when KIFF has
// none: a domain no one named isn't read, so it isn't signed unread.
func DomainNamesOf(l Lang, domain string) (DomainNames, bool) {
	n, ok := domainwords.Names[domain][string(l)]
	return n, ok
}

// DomainLanguages are the languages with domain templates, for the
// coverage tests.
func DomainLanguages() []string {
	out := make([]string, 0, len(domainwords.Templates))
	for l := range domainwords.Templates {
		out = append(out, l)
	}
	return out
}
