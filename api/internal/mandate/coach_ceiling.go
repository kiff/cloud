package mandate

import (
	"errors"
	"fmt"
	"reflect"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/contract"
)

// A Card's signed ceiling (the Coach tools design, "Coach's Cards"): the one
// way a Card in force grows with no new signature. The owner signs a Card
// whose ceiling is "Coach's listed tools", in the words the Card shows for
// it. When KIFF's list for Coach (contract/coach.json) grows and the account
// connects the new tool, KIFF re-issues that Card adding the tool's name,
// and nothing else changes: the same counts and the uses already spent,
// the same expiry, title, holders and policy. Everything a person could
// read as more (a count, a window, an opening, an expiry, a kind the list
// doesn't allow) still needs their signature.

// CeilingCoachListed is the ceiling of a Card that KIFF grows with the
// tools it lists for Coach.
const CeilingCoachListed = contract.CardCeilingCoachListed

// CoachReissuedBy is who a revision written inside a Card's ceiling was
// made by: KIFF, from its list, never a person.
const CoachReissuedBy = "kiff:coach-listed"

var (
	// ErrNotInForce: the Card is revoked, ended, archived or not yet in
	// force, so nothing is added to it.
	ErrNotInForce = errors.New("mandate: the Card isn't in force, so nothing is added to it")
	// ErrOutsideCeiling: the change isn't only the listed tools the Card's
	// signed ceiling allows.
	ErrOutsideCeiling = errors.New("mandate: the change goes past the Card's signed ceiling")
)

// coachListed is KIFF's list as the ceiling reads it; tests replace it.
var coachListed = contract.CoachListed

// validateCeiling refuses a Card whose ceiling isn't one KIFF knows, or
// that names a tool its ceiling doesn't allow: under "Coach's listed tools"
// every grant is a listed tool, and a stop or a pause (reduce) only on a
// Card that asks the owner on every call.
func validateCeiling(m Mandate) error {
	switch m.Ceiling {
	case "":
		return nil
	case CeilingCoachListed:
	default:
		return fmt.Errorf("%w: ceiling %q isn't one KIFF knows", ErrInvalidMandate, m.Ceiling)
	}
	for _, g := range m.Grants {
		if !ceilingAllows(m, g.Action) {
			return fmt.Errorf("%w: %s isn't one of Coach's listed tools this Card can hold", ErrInvalidMandate, g.Action)
		}
	}
	return nil
}

// ceilingAllows says whether a Card with the ceiling "Coach's listed
// tools" may hold action: listed, of a kind the list allows, and a reduce
// only on a Card that asks every call.
func ceilingAllows(m Mandate, action string) bool {
	tool, ok := coachListed(action)
	if !ok {
		return false
	}
	switch tool.Kind {
	case contract.CoachRead, contract.CoachDraft, contract.CoachTrial:
		return true
	case contract.CoachReduce:
		return asksEveryCall(m)
	}
	return false
}

// asksEveryCall says whether every call on m is held for the owner: it
// holds for the owner past its limits, and one of its totals is a count
// of 0 for every call of the Card (a count for some actions holds only
// theirs).
func asksEveryCall(m Mandate) bool {
	if policyOf(m) != OnExceedOwner {
		return false
	}
	for _, a := range m.Aggregates {
		if a.Quantity.Kind == KindCount && a.Quantity.AllCalls() && a.Limit == 0 {
			return true
		}
	}
	return false
}

// CoachAdditions are the tools KIFF lists for Coach that cur may gain
// inside its ceiling: each listed, of a kind cur allows, connected
// (connected says the account's contract declares it), held by no other
// Card in force (onOther), and not on cur already. A Card without the
// ceiling gains nothing.
func CoachAdditions(cur Mandate, connected, onOther func(action string) bool) []string {
	if cur.Ceiling != CeilingCoachListed {
		return nil
	}
	var out []string
	for _, tool := range contract.CoachTools() {
		if cur.Grants != nil && slices.ContainsFunc(cur.Grants, func(g Grant) bool { return strings.EqualFold(g.Action, tool.Name) }) {
			continue
		}
		if !ceilingAllows(cur, tool.Name) || !connected(tool.Name) || onOther(tool.Name) {
			continue
		}
		out = append(out, tool.Name)
	}
	return out
}

// WithCoachTools is cur with a bare grant for each of tools: no limit of
// its own, no opening, no resource, no purchase. Every other term is cur's.
func WithCoachTools(cur Mandate, tools []string) Mandate {
	next := cur
	next.Grants = slices.Clone(cur.Grants)
	for _, t := range tools {
		next.Grants = append(next.Grants, Grant{Action: t})
	}
	next.FromHold, next.Reask, next.DraftID = "", "", ""
	return next
}

// CheckCeilingReissue refuses next unless it is cur, in force at at, with
// only listed tools of the kinds cur's signed ceiling allows added, each
// bare. It reads the ceiling from cur, the Card as signed, and never from
// next. It returns the tools added.
func CheckCeilingReissue(cur, next Mandate, at time.Time) ([]string, error) {
	if !cur.Active(at) || cur.ArchivedAt != nil {
		return nil, ErrNotInForce
	}
	if cur.Ceiling != CeilingCoachListed {
		return nil, fmt.Errorf("%w: the Card was signed with no ceiling", ErrOutsideCeiling)
	}
	if len(next.Grants) <= len(cur.Grants) || !reflect.DeepEqual(next.Grants[:len(cur.Grants)], cur.Grants) {
		return nil, fmt.Errorf("%w: only tools are added, after the Card's own", ErrOutsideCeiling)
	}
	var added []string
	for _, g := range next.Grants[len(cur.Grants):] {
		if !reflect.DeepEqual(g, Grant{Action: g.Action}) {
			return nil, fmt.Errorf("%w: %s is added with terms of its own", ErrOutsideCeiling, g.Action)
		}
		if cur.grantsAction(g.Action) || slices.Contains(added, g.Action) {
			return nil, fmt.Errorf("%w: %s is on the Card already", ErrOutsideCeiling, g.Action)
		}
		if !ceilingAllows(cur, g.Action) {
			return nil, fmt.Errorf("%w: %s isn't one of Coach's listed tools this Card can hold", ErrOutsideCeiling, g.Action)
		}
		added = append(added, g.Action)
	}
	// Everything else as signed: the same totals (the uses spent are the
	// Card's own and stay), expiry, title, holders, policy and ceiling.
	same := next
	same.Grants = cur.Grants
	same.FromHold, same.Reask, same.DraftID = cur.FromHold, cur.Reask, cur.DraftID
	if !reflect.DeepEqual(ceilingTerms(same), ceilingTerms(cur)) {
		return nil, fmt.Errorf("%w: a term other than the tools changes", ErrOutsideCeiling)
	}
	return added, nil
}

// ceilingTerms is m without what a store fills in on reading it.
func ceilingTerms(m Mandate) Mandate {
	m.RevisedAt = time.Time{}
	m.Holders = m.HolderList()
	m.DefaultLocation = ""
	return m
}

func (m Mandate) grantsAction(action string) bool {
	return slices.ContainsFunc(m.Grants, func(g Grant) bool { return strings.EqualFold(g.Action, action) })
}
