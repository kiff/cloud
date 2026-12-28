package handlers

import (
	"net/http"
	"slices"
	"sort"
	"strings"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
)

// The person's kinds, picked in the one approval of a setup (the owner's row
// 7 B): a confirm may carry kinds, {"<action>": "<kind>"}, one for a tool the
// draft grants, and kinds_said, {"<card id>": "sha256:…"}, the digest KIFF
// answered with the "You said…" lines for those picks. KIFF writes each pick
// into the Cards it issues from the draft, as the grant's Kind with KindFrom
// "person", and holds them to what the issue route holds a person's own
// signed Card to: the floor (kindBelowFloor), words for every lowering
// (kindUnworded) and the digest of the lines read (kindsSaidRefusal). A
// confirm that lowers any kind takes the approval key behind the
// fingerprint, never a tap in an approval window. A confirm with no kinds is
// the confirm it always was.

// alone, ["<action>"], are the tools the person gave their whole word on beside the kind write: nobody else can see what it does, and
// it isn't billed and starts nothing elsewhere. "I don't know", and no answer, name none. KIFF writes the digest of the tool as it's
// stored into the Card (mandate.Grant.SaidOf), and its own stop beside it, so what's signed is of the tool they read.

// kindPicks are a confirm's or a preview's picks, by action as the draft
// grants it, the digests the person read, by Card, and the tools they gave
// their whole word on.
type kindPicks struct {
	kinds map[string]string
	said  map[string]string
	alone map[string]bool
}

// pickedKinds reads kinds as given, or why they can't be picked: each
// action named once whatever its case, and each kind one a person may sign
// (mandate.KindValid, from the person: never money).
func pickedKinds(kinds, said map[string]string, alone []string) (*kindPicks, string) {
	if len(kinds) == 0 {
		if len(alone) > 0 {
			return nil, errAloneAlone
		}
		if len(said) > 0 {
			return nil, "kinds_said goes with the kinds it was read for"
		}
		return nil, ""
	}
	seen := map[string]bool{}
	out := &kindPicks{kinds: map[string]string{}, said: said, alone: map[string]bool{}}
	for action, kind := range kinds {
		action, kind = strings.TrimSpace(action), strings.TrimSpace(kind)
		key := strings.ToLower(action)
		if action == "" || seen[key] {
			return nil, "each kind names one of the draft's tools, once"
		}
		if !mandate.KindValid(kind, "person") {
			return nil, action + "'s kind is " + kind + ": a person picks read, write, irreversible or delete"
		}
		seen[key] = true
		out.kinds[action] = kind
	}
	for _, action := range alone {
		action = strings.TrimSpace(action)
		if k, ok := out.pickFor(action); !ok || k != mandate.ClassWrite || out.alone[strings.ToLower(action)] {
			return nil, errAloneAlone
		}
		out.alone[strings.ToLower(action)] = true
	}
	return out, ""
}

// errAloneAlone is an answer on who sees a tool with none on what it does.
const errAloneAlone = "alone names a tool once, beside its kind write: that only its owner sees what it does is said of one that only changes something"

// pickedKindsQuery reads a preview's picks from its query, kind=<action>:<kind>
// once for each.
func pickedKindsQuery(r *http.Request) (*kindPicks, string) {
	vs, alone := r.URL.Query()["kind"], r.URL.Query()["alone"]
	if len(vs) == 0 && len(alone) == 0 {
		return nil, ""
	}
	kinds := map[string]string{}
	for _, v := range vs {
		action, kind, ok := strings.Cut(v, ":")
		if !ok {
			return nil, "each kind is <action>:<kind>"
		}
		if _, dup := kinds[action]; dup {
			return nil, "each kind names one of the draft's tools, once"
		}
		kinds[action] = kind
	}
	return pickedKinds(kinds, nil, alone)
}

// pickFor is the kind picked for action, matched as a call finds its grant
// (whatever the case), and whether one was.
func (p *kindPicks) pickFor(action string) (string, bool) {
	if p == nil {
		return "", false
	}
	for a, k := range p.kinds {
		if strings.EqualFold(a, action) {
			return k, true
		}
	}
	return "", false
}

// applyTo writes the picks into cards, the draft's Cards as they would be
// issued, or why it can't: a pick for a tool no Card grants.
func (p *kindPicks) applyTo(cards []mandate.Mandate, classes map[string]tooloutcome.ToolClass) string {
	if p == nil {
		return ""
	}
	found := map[string]bool{}
	for i := range cards {
		for j := range cards[i].Grants {
			g := &cards[i].Grants[j]
			if k, ok := p.pickFor(g.Action); ok {
				g.Kind, g.KindFrom, g.SaidOf = k, "person", "" // in place of what its app's mark says, too
				found[strings.ToLower(g.Action)] = true
				if p.alone[strings.ToLower(g.Action)] {
					tc, _ := toolClassOf(classes, g.Action)
					if tc.SaidOf == "" || tc.LooksByMark() {
						return errNotTheirs(g.Action)
					}
					g.SaidOf = tc.SaidOf
				}
			}
		}
		if slices.ContainsFunc(cards[i].Grants, func(g mandate.Grant) bool { return g.SaidOf != "" }) && !cards[i].StopsEveryTry() {
			cards[i].Aggregates = append(slices.Clone(cards[i].Aggregates), mandate.KIFFGuard())
		}
	}
	return p.missing(found)
}

// errNotTheirs is a whole word given on a tool that something else speaks for.
func errNotTheirs(action string) string {
	return action + " isn't a tool its owner's word alone decides: KIFF knows what it does, or it names money, an address, access or a delete"
}

// applyToJSON writes the picks into a drafted Card as shown (a preview), and
// says which actions it granted.
func (p *kindPicks) applyToJSON(card map[string]any, found map[string]bool, classes map[string]tooloutcome.ToolClass) string {
	if p == nil {
		return ""
	}
	said := false
	for _, g := range jsonObjects(card["grants"]) {
		action := jsonStr(g["action"])
		if k, ok := p.pickFor(action); ok {
			g["kind"], g["kind_from"] = k, "person"
			delete(g, "said_of")
			found[strings.ToLower(action)] = true
			if p.alone[strings.ToLower(action)] {
				tc, _ := toolClassOf(classes, action)
				if tc.SaidOf == "" || tc.LooksByMark() {
					return errNotTheirs(action)
				}
				g["said_of"], said = tc.SaidOf, true
			}
		}
	}
	if m, ok := shownMandate(card); said && ok && !m.StopsEveryTry() {
		guard := mandate.KIFFGuard()
		aggs, _ := card["aggregates"].([]any)
		card["aggregates"] = append(slices.Clone(aggs), map[string]any{"quantity": guard.Quantity.String(), "limit": guard.Limit, "window": string(guard.Window), "origin": string(guard.Origin)})
	}
	return ""
}

// missing is why some pick names no tool the draft grants, or "".
func (p *kindPicks) missing(found map[string]bool) string {
	var out []string
	for a := range p.kinds {
		if !found[strings.ToLower(a)] {
			out = append(out, a)
		}
	}
	if len(out) == 0 {
		return ""
	}
	sort.Strings(out)
	return "the draft grants no tool named " + strings.Join(out, ", ") + ": a kind is picked only for a tool it grants"
}

// pickedRefusal is why the picked cards can't be issued, and its status; 0
// when they can. lowers says whether any pick lowers a kind below its tool's
// class, which only the approval key confirms.
func (h *MandatesHandler) pickedRefusal(r *http.Request, tenantID string, cards []mandate.Mandate, p *kindPicks) (lowers bool, status int, msg string) {
	if p == nil {
		return false, 0, ""
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return false, http.StatusServiceUnavailable, "KIFF couldn't read what this Card's tools do, so the kinds picked can't be checked; try again"
	}
	for _, m := range cards {
		if status, msg := h.kindFloorRefusal(r, tenantID, m); status != 0 {
			return false, status, msg
		}
		if status, msg := h.kindsSaidRefusal(r, tenantID, m, p.said[m.ID]); status != 0 {
			return false, status, msg
		}
		for _, g := range m.Grants {
			tc, _ := toolClassOf(classes, g.Action)
			if g.KindFrom == "person" && cardwords.Lowered(g.Kind, tc.Class) {
				lowers = true
			}
		}
	}
	return lowers, 0, ""
}

// errKindCriticalKey is a confirm whose picks lower a kind, signed without
// the approval key.
const errKindCriticalKey = "critical_key_required: a kind you lower is confirmed with the phone's approval key, behind its fingerprint or face"

// errReaskCriticalKey refuses a re-ask of Setup's reads approved by anything
// but the approval key: the device's signing key, or a tap in a window.
const errReaskCriticalKey = "critical_key_required: a re-ask of Setup's reads is approved with the phone's approval key, behind its fingerprint or face"
