package handlers

import (
	"cmp"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// A Card may sign a kind for a gateway tool (Grant.Kind), never below the
// floor the gateway stored for it (gateway.tools.class_floor): the class
// itself where anything but the tool's name says what it does, else one
// step down, never to a read. Each call still sends its own floor, which
// KIFF gates on (the worse of the kind and that floor), so a kind below it
// would only say less than the call then asks. It's refused when the Card
// is drafted, previewed or issued instead, so the person never signs a kind
// KIFF won't keep.

// kindFloorRefusal is why m's kinds can't be issued, and its status; 0
// when they can: a kind below its tool's floor, a lowering KIFF has no words
// for, or a kind on a tool with no class stored yet (kindUnworded), since
// KIFF can't tell whether it lowers it. A grant with no kind isn't checked.
func (h *MandatesHandler) kindFloorRefusal(r *http.Request, tenantID string, m mandate.Mandate) (int, string) {
	if !gatewayCard(m) || !slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Kind != "" }) {
		return 0, ""
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return http.StatusServiceUnavailable, "KIFF couldn't read what this Card's tools do, so the kinds it signs can't be checked; try again"
	}
	if msg := kindBelowFloor(m, classes); msg != "" {
		return http.StatusBadRequest, msg
	}
	if msg := kindUnworded(m, classes); msg != "" {
		return http.StatusBadRequest, msg
	}
	return 0, ""
}

// kindUnworded is why one of m's grants lowers a kind KIFF has no "You
// said…" line for, or signs a kind for a tool with no class stored, or "".
// No line, no Card: a Card never signs a lowering its words don't say, and a
// kind against no class can't be read as lowered or not (a tool whose class
// is being recorded again, as a relay's change clears it). A grant with no
// kind is unaffected.
func kindUnworded(m mandate.Mandate, classes map[string]tooloutcome.ToolClass) string {
	for _, g := range m.Grants {
		if strings.TrimSpace(g.Kind) == "" {
			continue
		}
		tc, ok := toolClassOf(classes, g.Action)
		if !ok || tc.Class == "" {
			return g.Action + "'s kind is " + g.Kind + ", but KIFF has no class stored for it yet, so it can't say whether that lowers it; try again once the tool is recorded, or sign it with no kind"
		}
		if cardwords.Worded(g.Kind, tc.Class) {
			continue
		}
		return g.Action + "'s kind is " + g.Kind + ", below its class (" + tc.Class +
			"), and KIFF has no words to show the owner for that, so no Card signs it"
	}
	return ""
}

// kindsSaid is the digest of the kinds m lowers (cardwords.Lowered): each
// such grant's action, kind and its tool's class, in the Card's order,
// hashed. The lines say exactly these, so a Card issued with its digest is
// one whose "You said…" lines the owner read. Nothing lowered is "".
func kindsSaid(id string, grants []kindOf) string {
	var b strings.Builder
	for _, g := range grants {
		if cardwords.Lowered(g.kind, g.class) {
			b.WriteString(id + "\x00" + g.action + "\x00" + g.kind + "\x00" + g.class)
			if g.saidOf != "" { // and which tool they gave their whole word on
				b.WriteString("\x00" + g.saidOf)
			}
			b.WriteString("\n")
		}
	}
	if b.Len() == 0 {
		return ""
	}
	sum := sha256.Sum256([]byte(b.String()))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// kindOf is one grant's signed kind, its tool's class, and the tool its owner gave their whole word on (mandate.Grant.SaidOf).
type kindOf struct{ action, kind, class, saidOf string }

// kindsSaidOf is m's kindsSaid against the stored classes.
func kindsSaidOf(m mandate.Mandate, classes map[string]tooloutcome.ToolClass) string {
	gs := make([]kindOf, 0, len(m.Grants))
	for _, g := range m.Grants {
		tc, _ := toolClassOf(classes, g.Action)
		if g.LooksByMark() {
			continue // no kind of theirs: the Card's own line says it, and its version holds it
		}
		gs = append(gs, kindOf{g.Action, strings.TrimSpace(g.Kind), tc.Class, g.SaidOf})
	}
	return kindsSaid(m.ID, gs)
}

// kindsSaidRefusal is why a Card issued with said (its kinds_said) can't be
// issued, and its status; 0 when it can. A Card that lowers a kind carries
// the digest KIFF answered with its lines, equal to the one KIFF works out
// now, so the lowering signed is the one the owner read: a body that drops
// it, or a class that moved since, is refused and read again.
func (h *MandatesHandler) kindsSaidRefusal(r *http.Request, tenantID string, m mandate.Mandate, said string) (int, string) {
	if !gatewayCard(m) || !slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Kind != "" }) {
		return 0, ""
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return http.StatusServiceUnavailable, "KIFF couldn't read what this Card's tools do, so the kinds it signs can't be checked; try again"
	}
	want := kindsSaidOf(m, classes)
	if want == "" || said == want {
		return 0, ""
	}
	return http.StatusConflict, errReadAgain
}

// gatewayCard is whether m covers gateway calls: a gateway Card, or one
// scoped to no domain.
func gatewayCard(m mandate.Mandate) bool {
	return m.Domain == "" || strings.EqualFold(m.Domain, gatewayDomain)
}

// kindBelowFloor is why one of m's grants signs a kind below its tool's
// floor, or "".
func kindBelowFloor(m mandate.Mandate, classes map[string]tooloutcome.ToolClass) string {
	for _, g := range m.Grants {
		tc, ok := toolClassOf(classes, g.Action)
		if g.Kind == "" || !ok || tc.Class == "" {
			continue
		}
		if g.SaidOf != "" && g.SaidOf != tc.SaidOf {
			return g.Action + "'s tool isn't the one its owner said that of any more: read it again, and ask them again"
		}
		if g.SaidOf != "" && g.LooksByMark() != tc.LooksByMark() {
			return g.Action + " is signed as another kind of tool than it is: read it again"
		}
		if g.SaidOf != "" {
			continue // their whole word on this very tool, or the look its app marks it as (mandate.Validate)
		}
		if tc.LooksByMark() && !tc.Unknown && g.Kind == mandate.ClassRead {
			return g.Action + "'s kind is read with nothing of which tool that was read of: draft it with no kind, and KIFF names it as its app marks it"
		}
		if floor := tc.KindFloor(); mandate.ClassRank(g.Kind) < mandate.ClassRank(floor) {
			return g.Action + "'s kind is " + g.Kind + ", below the lowest a Card may sign for it (" + floor +
				"): something other than its name says what it does, so its kind stays " + floor
		}
		// A tool no rule knows whose floor is a read (its vendor marks it
		// read-only): the person says it only reads, or leaves it as it is.
		// Never a write, which KIFF has no words for there.
		if (tc.Unknown || !tc.LooksByMark()) && tc.KindFloor() == mandate.ClassRead && g.Kind == mandate.ClassWrite {
			return g.Action + "'s kind is write, but KIFF doesn't know what it does: say it only reads (read), or leave its kind as it is"
		}
		if g.Kind == mandate.ClassRead && g.KindFrom != "person" {
			return g.Action + "'s kind is read, which only the person signs: its kind_from is person"
		}
	}
	return ""
}

// draftKindRefusal is why a drafted Card's kinds can't be drafted, and its
// status; 0 when they can. A draft, whoever submits it, carries no kind
// below its tool's stored class: only the person lowers a kind, on their own
// signed change of the Card (the issue route, held to the floor alone), so a
// drafter can never put a lowering in their mouth. What they signed already
// for this agent and this tool (signed) is carried, held to the floor as it is now: a
// change of anything else isn't refused for it. Every draft path reads
// it: create, preview, confirm, redraft and a trial's Cards.
func (h *MandatesHandler) draftKindRefusal(r *http.Request, tenantID string, m mandate.Mandate, signed func(mandate.Grant) bool) (int, string) {
	if !gatewayCard(m) || !slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Kind != "" || g.SaidOf != "" }) {
		return 0, ""
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return http.StatusServiceUnavailable, "KIFF couldn't read what this Card's tools do, so the kinds it drafts can't be checked; try again"
	}
	var theirs, drafted mandate.Mandate
	for _, g := range m.Grants {
		if signed(g) {
			theirs.Grants = append(theirs.Grants, g)
		} else {
			drafted.Grants = append(drafted.Grants, g)
		}
	}
	if msg := cmp.Or(kindBelowClass(drafted, classes), kindBelowFloor(theirs, classes)); msg != "" {
		return http.StatusBadRequest, msg
	}
	return 0, ""
}

// kindSigned says of a grant whether a Card in force of held, one agent's, signs the very same of its tool: the kind, from the person, and
// the tool they gave their whole word on, or none.
func kindSigned(held map[string]mandate.Mandate, now time.Time) func(mandate.Grant) bool {
	return func(g mandate.Grant) bool {
		if g.KindFrom != "person" {
			return false
		}
		for _, m := range held {
			if m.Active(now) && slices.ContainsFunc(m.Grants, func(o mandate.Grant) bool {
				return strings.EqualFold(o.Action, g.Action) && o.Kind == g.Kind && o.KindFrom == g.KindFrom && o.SaidOf == g.SaidOf
			}) {
				return true
			}
		}
		return false
	}
}

// kindBelowClass is why one of m's grants drafts a kind below its tool's
// class, or "".
func kindBelowClass(m mandate.Mandate, classes map[string]tooloutcome.ToolClass) string {
	for _, g := range m.Grants {
		tc, ok := toolClassOf(classes, g.Action)
		if g.LooksByMark() && tc.LooksByMark() && g.SaidOf == tc.SaidOf {
			continue // the app's own mark on this very tool, which KIFF wrote (draftLooks) and the yes confirms
		}
		if g.SaidOf != "" {
			return g.Action + " carries what only its owner says of a tool: a draft never says it for them"
		}
		if g.Kind == "" || !ok || tc.Class == "" {
			continue
		}
		if mandate.ClassRank(g.Kind) < mandate.ClassRank(tc.Class) {
			return g.Action + "'s kind is " + g.Kind + ", below its class (" + tc.Class +
				"): a draft never lowers a kind; only the person does, on their own signed change of the Card. Draft it at " + tc.Class + " or stricter"
		}
	}
	return ""
}

// withKindFloors puts each gateway tool's class (tool_class) and floor
// (kind_floor) on a drafted Card's grants as shown, for reading only. KIFF
// refuses a drafted kind below the class (kindBelowClass) and any kind below
// the floor (kindBelowFloor); tafs cloud's draft check reads tool_class as a
// second layer, and the apps offer the kinds from kind_floor up. A tool
// whose floor is its class is one no Card may lower.
func withKindFloors(card map[string]any, classes map[string]tooloutcome.ToolClass) {
	withKindFloorsBeside(card, nil, classes, nil, time.Time{})
}

// currencyOf is the currency every call of a tool is known to carry its amount
// in (mandate.AsSignedNow): "" for another argument, or where a call may not
// say it, whatever its connection names.
func currencyOf(classes map[string]tooloutcome.ToolClass) func(action, param string) string {
	return func(action, param string) string {
		if tc, ok := toolClassOf(classes, action); ok && strings.EqualFold(tc.Amount, param) {
			return tc.AmountUnit
		}
		return ""
	}
}

// signedNow is m, a Card read from what its owner is about to sign, with KIFF's
// marks for the words they read (mandate.AsSignedNow). With the tools unread it
// carries none, so it asks.
func (h *MandatesHandler) signedNow(r *http.Request, tenantID string, m mandate.Mandate) mandate.Mandate {
	if !gatewayCard(m) {
		return m
	}
	classes, _ := h.toolClassesRead(r, tenantID)
	return mandate.AsSignedNow(m, currencyOf(classes))
}

// withKindFloorsBeside is withKindFloors with the Cards read beside the Card
// on a call (gateOfBeside): a Card in force's money gate is read with the
// account's other Cards in force, as the decision reads it.
func withKindFloorsBeside(card map[string]any, self *mandate.Mandate, classes map[string]tooloutcome.ToolClass, beside []mandate.Mandate, now time.Time) {
	if d, _ := card["domain"].(string); d != "" && !strings.EqualFold(d, gatewayDomain) {
		return
	}
	gs := []kindOf{}
	// The Card's terms, decoded once, for the predicates KIFF decides by.
	m, decoded := shownMandate(card)
	// A Card in force is read beside the others as itself: its id, tenant,
	// holders, domain, environment and validity are the Card's, so the
	// decision's beside read (sameReader, appliesBeside) takes the account's
	// other Cards and skips this one, as it does for a call. Only the terms
	// come from the shown JSON, which is this Card's own view.
	if self == nil {
		// A Card its owner would sign now; one in force keeps its own marks,
		// below.
		m = mandate.AsSignedNow(m, currencyOf(classes))
	}
	if decoded && self != nil {
		grants, aggs := m.Grants, m.Aggregates
		m = *self
		m.Grants, m.Aggregates = grants, aggs
		// The words each opening was signed under are its own too
		// (mandate.Opening.Total), which its view doesn't carry.
		for i := range m.Grants {
			if i < len(self.Grants) && strings.EqualFold(self.Grants[i].Action, m.Grants[i].Action) && len(self.Grants[i].Opens) == len(m.Grants[i].Opens) {
				m.Grants[i].Opens = self.Grants[i].Opens
			}
		}
	}
	for i, g := range jsonObjects(card["grants"]) {
		action, _ := g["action"].(string)
		// On a Card that refuses past its limits, a grant whose calls a Card
		// in force beside it comes home for: KIFF holds the ask on them for
		// the owner (withOwnerAsk), so its openings never read "refused".
		// For its lines alone (homeBesideKey), never served.
		delete(g, homeBesideKey)
		if decoded && self != nil && !self.ComesHome() && mandate.HomeBeside(m, grantOf(*self, m.Grants[i], i), beside, now) {
			g[homeBesideKey] = true
		}
		if tc, ok := toolClassOf(classes, action); ok && tc.Class != "" {
			g["tool_class"], g["kind_floor"] = tc.Class, tc.KindFloor()
			// A read floor (a tool no rule knows, its vendor's read-only) is
			// offered only where it changes something: the grant opens the
			// tool for every call and the Card counts its calls, so the
			// person's read lets it run within that count. Elsewhere it would
			// still ask each call, so the apps offer nothing below its class.
			if tc.LooksByMark() && !tc.Unknown || tc.KindFloor() == mandate.ClassRead && !(decoded && m.Grants[i].OpensEveryCall(mandate.ClassIrreversible) && m.OwnerCountsFor(action)) {
				g["kind_floor"] = tc.Class
			}
			// What the person may sign it as, from that floor: the apps offer exactly these.
			withKindChoices(g)
			// Whether review says what the tool does, so the apps mark its
			// kind known or guessed, and its app, so each row names its own.
			// Display only: neither changes a class, a floor or a gate.
			g["kind_known"] = tc.Known
			// A tool no rule knows (irreversible by "unknown is closed"
			// alone): the apps draw its kind "not known", where a tool whose
			// write no review proves reads "guessed". Display only.
			if tc.Unknown && !(tc.LooksByMark() && jsonStr(g["kind"]) == mandate.ClassRead && jsonStr(g["said_of"]) == tc.SaidOf) {
				g["kind_unknown"] = true // but for a look its Card names: what it does is said there
			}
			// One its owner may give their whole word on, with the kind write: the apps ask them then, and offer it nowhere else.
			delete(g, "may_say_alone")
			if tc.SaidOf != "" && !tc.LooksByMark() {
				g["may_say_alone"] = true
			}
			// Their word stands while the tool is the one they said it of: false on one that changed, which asks again.
			delete(g, "said_stands")
			if of := jsonStr(g["said_of"]); of != "" {
				g["said_stands"] = of == tc.SaidOf
			}
			if tc.App != "" {
				g["app"] = tc.App
			}
			// What KIFF does with the grant's calls, for the apps' "may do"
			// row (gateOf): drawn from here, never worked out again by an app.
			gv := gateView{gate: gateUnknown}
			if decoded {
				gv = gateOfBeside(m, m.Grants[i], tc, beside, now)
			}
			g["gate"] = gv.gate
			delete(g, "gate_why")
			delete(g, "gate_else")
			if gv.why != "" {
				g["gate_why"] = gv.why
			}
			if gv.otherwise != "" {
				g["gate_else"] = gv.otherwise
			}
			delete(g, "gate_within")
			if len(gv.within) > 0 {
				g["gate_within"] = gv.within
			}
			// Where the limits gate comes from the person's signed read
			// (gateFrom), so the apps say "you said it only reads", never
			// that KIFF asks each time.
			delete(g, "gate_from")
			if from := gateFrom(g, tc, gv); from != "" {
				g["gate_from"] = from
			}
			// A limits row whose only count is KIFF's safety ceiling: the
			// ceiling counts the calls, and the Card says it only in words
			// with no figure (cardwords), so the row says the limit is
			// KIFF's (gate_limit: guard) rather than pointing at a count the
			// Card doesn't draw.
			delete(g, "gate_limit")
			if (gv.gate == gateLimits || gv.otherwise == gateLimits) && decoded && m.OnlyGuardCountsFor(action) && !m.Grants[i].Purchase.DecidesAlone() {
				g["gate_limit"] = gateLimitGuard
			}
			if gv.limit != "" {
				g["gate_limit"] = gv.limit
			}
		}
		if (mandate.Grant{Kind: strings.TrimSpace(jsonStr(g["kind"])), SaidOf: jsonStr(g["said_of"])}).LooksByMark() {
			continue
		}
		gs = append(gs, kindOf{action, strings.TrimSpace(jsonStr(g["kind"])), jsonStr(g["tool_class"]), jsonStr(g["said_of"])})
	}
	// What a Card that lowers a kind is issued with (kindsSaidRefusal).
	if said := kindsSaid(jsonStr(card["id"]), gs); said != "" {
		card["kinds_said"] = said
	}
}

// toolClassOf is the stored class of the tool a grant names, found as a call
// finds its grant: by every stored name equal to it but for case
// (Mandate.grantsFor matches with EqualFold, and validation upper-cases
// names), the exact one no different from the rest. A grant naming REFUND is
// held to refund's class, never let past it, and of stored tools that differ
// only in case (gateway.tools' names are case-sensitive), the strictest
// decides, class first, then floor, since a call to any of them meets the
// grant.
func toolClassOf(classes map[string]tooloutcome.ToolClass, action string) (tooloutcome.ToolClass, bool) {
	var out tooloutcome.ToolClass
	found, known, app, apps, byItself := false, true, "", 0, ""
	// Hands out when any tool the grant meets may, on every call only when
	// every one does, read only when every one's is.
	handsOut, handsOutEvery, handsOutRead := false, true, true
	for name, tc := range classes {
		if !strings.EqualFold(name, action) {
			continue
		}
		handsOut, handsOutEvery, handsOutRead = handsOut || tc.HandsOut, handsOutEvery && tc.HandsOutEvery, handsOutRead && tc.HandsOutRead
		// Known only when every tool the grant meets is, and an app only when
		// they all have the same one.
		known = known && tc.Known
		if !found {
			byItself = tc.ByItself
		} else {
			byItself = contract.ByItselfStricter(byItself, tc.ByItself)
		}
		if apps == 0 || tc.App != app {
			app, apps = tc.App, apps+1
		}
		c, oc := mandate.ClassRank(tc.Class), mandate.ClassRank(out.Class)
		if !found || c > oc || (c == oc && mandate.ClassRank(tc.KindFloor()) > mandate.ClassRank(out.KindFloor())) {
			out, found = tc, true
		}
	}
	out.Known, out.ByItself = found && known, byItself
	out.HandsOut, out.HandsOutEvery, out.HandsOutRead = handsOut, found && handsOutEvery, found && handsOutRead
	if apps != 1 {
		app = ""
	}
	out.App = app
	return out, found
}

// gateLimitGuard is gate_limit for a limits row whose only count is KIFF's
// safety ceiling (an aggregate of origin guard).
const gateLimitGuard = "guard"

// grantOf is g, the shown grant at i, with the entity states of the Card's
// own grant there: the shown terms don't carry them, and which calls a Card
// beside covers (mandate.AppliesBeside) is read by them.
func grantOf(self mandate.Mandate, g mandate.Grant, i int) mandate.Grant {
	if i < len(self.Grants) && strings.EqualFold(self.Grants[i].Action, g.Action) {
		g.EntityStates = self.Grants[i].EntityStates
	}
	return g
}
