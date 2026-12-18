// Package domainwords reads a domain to its owner before they sign it, in
// their language: who prepared it and what signing replaces, how its entity
// moves through its states, what each action may do, and who may act. The
// lines come from the parsed domain.Spec alone, the same bytes a signature
// binds, and the words from words.DomainLinesOf and words.DomainNamesOf.
//
// It fails closed, as cardwords does: a value KIFF can't word truly (a name
// no one gave, an approval or a disposition it doesn't know, money with no
// currency in the domain) is an error, and a domain with no lines can't be shown, so it
// can't be signed unread. The lines word; they never decide.
package domainwords

import (
	"errors"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/words"
)

// PreparedBy says who wrote a draft, as its row records it.
type PreparedBy string

const (
	PreparedByCoach  PreparedBy = "coach"
	PreparedByPerson PreparedBy = "person"
	// PreparedByObserved is a draft an app saved with the account's key
	// (KIFF Guard's observe mode): its line says which key saved it, never
	// who wrote it.
	PreparedByObserved PreparedBy = "observed"
)

// Context is what the lines need beyond the Spec: who prepared the draft,
// and whether signing it replaces an active domain. Every figure comes from
// the Spec itself, so the lines say nothing the signed bytes don't.
type Context struct {
	PreparedBy PreparedBy
	Replaces   bool
}

// ErrUnworded is why a domain has no lines.
var ErrUnworded = errors.New("KIFF can't word this domain")

// sep joins an action's clauses after its name, as a Card's line does.
const sep = " · "

// Lines are spec's lines in l, or an error when any part can't be worded.
func Lines(spec domain.Spec, l words.Lang, c Context) ([]string, error) {
	say, ok := words.DomainLinesOf(l)
	if !ok {
		return nil, fmt.Errorf("%w: no domain lines in %s", ErrUnworded, l)
	}
	// A standard domain's reviewed names come first; a custom domain is
	// read by the names its author wrote in the signed bytes, in the
	// reader's language only, and its first line says who named them.
	names, ok := words.DomainNamesOf(l, spec.Domain)
	custom := false
	if !ok {
		own, has := spec.Names[string(l)]
		if !has {
			return nil, fmt.Errorf("%w: no names for %q in %s, reviewed or its own", ErrUnworded, spec.Domain, l)
		}
		if err := safeNames(own); err != nil {
			return nil, fmt.Errorf("%w: %v", ErrUnworded, err)
		}
		names, custom = words.DomainNames(own), true
	}
	var out []string
	switch {
	case c.PreparedBy == PreparedByCoach && (custom || !asShipped(spec)):
		// "from KIFF's … rules" is said only of a template as shipped;
		// Coach's change to one makes the rules Coach's own.
		out = append(out, say.Say("DomainPreparedByCoachOwn"))
	case c.PreparedBy == PreparedByCoach:
		out = append(out, say.Say("DomainPreparedByCoach", "template", names.Template))
	case c.PreparedBy == PreparedByPerson:
		out = append(out, say.Say("DomainPreparedByYou"))
	case c.PreparedBy == PreparedByObserved:
		out = append(out, say.Say("DomainPreparedByApp"))
	default:
		return nil, fmt.Errorf("%w: who prepared it is %q", ErrUnworded, c.PreparedBy)
	}
	if custom {
		// Right after the first line: who wrote the names, not KIFF.
		key := map[PreparedBy]string{PreparedByCoach: "DomainNamedByCoach", PreparedByPerson: "DomainNamedByYou", PreparedByObserved: "DomainNamedByApp"}[c.PreparedBy]
		if strings.TrimSpace(say[key]) == "" || strings.TrimSpace(out[0]) == "" {
			return nil, fmt.Errorf("%w: no lines for a custom domain in %s", ErrUnworded, l)
		}
		if strings.TrimSpace(names.Lead) == "" || strings.TrimSpace(names.The) == "" {
			return nil, fmt.Errorf("%w: the domain names no entity in %s", ErrUnworded, l)
		}
		out = append(out, say.Say(key))
	}
	if c.Replaces {
		out = append(out, say.Say("DomainReplaces"))
	}
	flow, err := flowLines(spec, names, say)
	if err != nil {
		return nil, err
	}
	out = append(out, flow...)
	for _, a := range spec.Actions {
		line, err := actionLine(a, names, say, l)
		if err != nil {
			return nil, err
		}
		out = append(out, line)
	}
	who, err := whoMayLines(spec, names, say, l)
	if err != nil {
		return nil, err
	}
	return append(out, who...), nil
}

// flowLines are the entity's states as it moves: one line along its main
// path, from the start ("") taking the first declared transition to a state
// not yet on it, then one line for each other move (a branch, or a return),
// so no arrow ever joins two states the domain doesn't join. A move from a
// state to itself says nothing new and isn't drawn.
func flowLines(spec domain.Spec, n words.DomainNames, say words.DomainLines) ([]string, error) {
	name := func(s string) (string, error) { return named(n.States, s, "state") }
	line := func(states ...string) (string, error) {
		names := make([]string, 0, len(states))
		for _, s := range states {
			v, err := name(s)
			if err != nil {
				return "", err
			}
			names = append(names, v)
		}
		return say.Say("DomainGoes", "lead", n.Lead, "states", strings.Join(names, " → ")), nil
	}
	used := make([]bool, len(spec.Transitions))
	path, on := []string{""}, map[string]bool{"": true}
	for cur := ""; ; {
		next := -1
		for i, t := range spec.Transitions {
			if t.From == cur && !on[t.To] {
				next = i
				break
			}
		}
		if next < 0 {
			break
		}
		used[next] = true
		cur = spec.Transitions[next].To
		path, on[cur] = append(path, cur), true
	}
	if len(path) == 1 {
		return nil, fmt.Errorf("%w: no move from the start", ErrUnworded)
	}
	first, err := line(path...)
	if err != nil {
		return nil, err
	}
	out := []string{first}
	for i, t := range spec.Transitions {
		if used[i] || t.From == t.To {
			continue
		}
		l, err := line(t.From, t.To)
		if err != nil {
			return nil, err
		}
		if !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out, nil
}

// actionLine is an action's name, then each clause that applies.
func actionLine(a domain.ActionSpec, n words.DomainNames, say words.DomainLines, l words.Lang) (string, error) {
	name, err := named(n.Actions, a.Name, "action")
	if err != nil {
		return "", err
	}
	var clauses []string
	if len(a.AllowedStates) > 0 {
		states := make([]string, 0, len(a.AllowedStates))
		for _, s := range a.AllowedStates {
			sn, err := named(n.States, s, "state")
			if err != nil {
				return "", err
			}
			states = append(states, sn)
		}
		clauses = append(clauses, say.Say("DomainOnlyWhen", "the", n.The, "states", strings.Join(states, say["DomainOr"])))
	}
	for _, p := range a.Parameters {
		if p.Min == nil && p.Max == nil {
			continue
		}
		pn, err := named(n.Params, p.Name, "parameter")
		if err != nil {
			return "", err
		}
		if p.Min != nil {
			amount, err := figure(p, *p.Min, l)
			if err != nil {
				return "", err
			}
			clauses = append(clauses, say.Say("DomainAtLeast", "param", pn, "amount", amount))
		}
		if p.Max != nil {
			amount, err := figure(p, *p.Max, l)
			if err != nil {
				return "", err
			}
			clauses = append(clauses, say.Say("DomainUpTo", "param", pn, "amount", amount))
		}
	}
	switch a.Approval {
	case "", "never":
	case "required":
		clauses = append(clauses, words.Of(l).EachCallAsks)
	default:
		return "", fmt.Errorf("%w: approval %q on %s", ErrUnworded, a.Approval, a.Name)
	}
	if a.RequiresAuthority {
		clauses = append(clauses, say.Say("DomainNeedsCard"))
	}
	if rc := a.RunContext; rc != nil {
		cl, err := disposition(rc.OnUntrustedInput, "DomainUntrustedAsks", "DomainUntrustedRefused", say, a.Name)
		if err != nil {
			return "", err
		}
		clauses = append(clauses, cl...)
		cl, err = disposition(rc.OnUntrustedSensitiveRead, "DomainUntrustedPrivateAsks", "DomainUntrustedPrivateRefused", say, a.Name)
		if err != nil {
			return "", err
		}
		clauses = append(clauses, cl...)
	}
	return strings.Join(append([]string{name}, clauses...), sep), nil
}

// disposition is a run-context rule's clause: none when unset, an error when
// KIFF doesn't know it.
func disposition(d, asks, refused string, say words.DomainLines, action string) ([]string, error) {
	switch d {
	case "":
		return nil, nil
	case domain.RunContextApproval:
		return []string{say.Say(asks)}, nil
	case domain.RunContextBlock:
		return []string{say.Say(refused)}, nil
	}
	return nil, fmt.Errorf("%w: run-context disposition %q on %s", ErrUnworded, d, action)
}

// figure is a bound in words, as KIFF's other lines show the same parameter
// (reasonInUnit, inUnit): the domain's own unit at its declared scale, else
// the number. A declared scale finer than the currency's minor unit (¥0.01),
// a cents parameter whose scale isn't 2 (a whole-euro scale on amount_cents
// would read a limit a hundred times off), cents of a unit that isn't a
// currency, or a cents parameter with no unit is an error: never "at least
// 1", and never a currency or a scale KIFF supplied.
func figure(p domain.ParameterSpec, v int64, l words.Lang) (string, error) {
	unit := strings.TrimSpace(p.Unit)
	cents := strings.HasSuffix(p.Name, "_cents")
	if unit == "" {
		if cents {
			return "", fmt.Errorf("%w: %s is money and the domain names no currency", ErrUnworded, p.Name)
		}
		return strconv.FormatInt(v, 10), nil
	}
	exp, isCurrency := currency.Exponent(unit)
	switch {
	case cents && !isCurrency:
		return "", fmt.Errorf("%w: %s counts cents of %q, which isn't a currency", ErrUnworded, p.Name, unit)
	case cents && p.Scale != 2:
		return "", fmt.Errorf("%w: %s counts cents but its scale is %d", ErrUnworded, p.Name, p.Scale)
	case isCurrency && p.Scale > exp:
		return "", fmt.Errorf("%w: %s in %s has scale %d, finer than %s's %d", ErrUnworded, p.Name, unit, p.Scale, unit, exp)
	}
	return cardwords.Money(v, unit, p.Scale, words.Of(l)), nil
}

// whoMayLines are each role and the actions its permissions cover, in role
// order; a role that covers none has no line.
func whoMayLines(spec domain.Spec, n words.DomainNames, say words.DomainLines, l words.Lang) ([]string, error) {
	roles := make([]string, 0, len(spec.Permissions.Roles))
	for r := range spec.Permissions.Roles {
		roles = append(roles, r)
	}
	sort.Strings(roles)
	var out []string
	for _, r := range roles {
		has := map[string]bool{}
		for _, p := range spec.Permissions.Roles[r] {
			has[p] = true
		}
		var actions []string
		for _, a := range spec.Actions {
			if covers(has, a.RequiredPermissions, a.ReviewerPermission()) {
				an, err := named(n.Actions, a.Name, "action")
				if err != nil {
					return nil, err
				}
				actions = append(actions, listed(an, l))
			}
		}
		if len(actions) == 0 {
			continue
		}
		rn, err := named(n.Roles, r, "role")
		if err != nil {
			return nil, err
		}
		out = append(out, say.Say("DomainWhoMay", "role", rn, "actions", strings.Join(actions, say["DomainListSep"])))
	}
	return out, nil
}

// covers says whether has holds every permission an action's proposer needs:
// its reviewer permission is the approver's, not the proposer's, so a role
// that may propose a held action is listed without it.
func covers(has map[string]bool, need []string, reviewer string) bool {
	for _, p := range need {
		if p != reviewer && !has[p] {
			return false
		}
	}
	return true
}

// listed is an action's name inside a list: its first letter lowered,
// except in German, where a noun keeps its capital.
func listed(name string, l words.Lang) string {
	if l == words.DE {
		return name
	}
	r, size := utf8.DecodeRuneInString(name)
	return string(unicode.ToLower(r)) + name[size:]
}

// named is id's reviewed name, or an error: an identifier is never shown in
// place of a name.
func named(m map[string]string, id, what string) (string, error) {
	if v := strings.TrimSpace(m[id]); v != "" {
		return v, nil
	}
	return "", fmt.Errorf("%w: no name for %s %q", ErrUnworded, what, id)
}

// zwnj and zwj, the zero-width non-joiner and joiner, are the two format
// characters a name may hold: languages KIFF ships spell with them
// (KIFF's own Sinhala lines use U+200D), and neither reorders a line,
// breaks one or starts a new one.
const (
	zwnj = '\u200C'
	zwj  = '\u200D'
)

// maxNameRunes bounds one custom name: a thing, a state, an action, a
// parameter or a role, as a person reads it in a signed line.
const maxNameRunes = 64

// safeNames refuses a custom domain's names that would not read as what
// they are in a signed line: an empty name, one with leading or trailing
// space, one over maxNameRunes, or one holding a control, format (bidi
// overrides and isolates, LRM and RLM, the zero-width space, word joiner,
// BOM, soft hyphen; never the two joiners) or line/paragraph separator
// character, which could reorder a line, break it, or forge one beneath it.
func safeNames(n domain.NamesSpec) error {
	check := func(field, v string) error {
		switch {
		case v == "":
			return fmt.Errorf("%s is empty", field)
		case strings.TrimSpace(v) != v:
			return fmt.Errorf("%s has leading or trailing space", field)
		case utf8.RuneCountInString(v) > maxNameRunes:
			return fmt.Errorf("%s is over %d characters", field, maxNameRunes)
		}
		for _, r := range v {
			if r == zwnj || r == zwj {
				continue // spelling in Sinhala, Persian, Urdu, Bengali, Hindi, Nepali
			}
			if unicode.In(r, unicode.Cc, unicode.Cf, unicode.Zl, unicode.Zp) || r == utf8.RuneError {
				return fmt.Errorf("%s holds the character %U", field, r)
			}
		}
		return nil
	}
	for _, f := range []struct{ field, v string }{{"template", n.Template}, {"lead", n.Lead}, {"the", n.The}} {
		if err := check(f.field, f.v); err != nil {
			return err
		}
	}
	for kind, m := range map[string]map[string]string{"states": n.States, "actions": n.Actions, "params": n.Params, "roles": n.Roles} {
		// Two of a kind that read alike (the same, or the same but for a
		// joiner, which shows nothing) would let a line name one while the
		// rules mean the other: "new → watered → watered".
		seen := make(map[string]string, len(m))
		for _, k := range slices.Sorted(maps.Keys(m)) {
			v := m[k]
			if err := check(kind+"."+k, v); err != nil {
				return err
			}
			read := strings.NewReplacer(string(zwnj), "", string(zwj), "").Replace(v)
			if other, ok := seen[read]; ok {
				return fmt.Errorf("%s.%s reads as %s.%s", kind, k, kind, other)
			}
			seen[read] = k
		}
	}
	return nil
}
