package handlers

import (
	"net/http"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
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
// when they can. A tool with no class stored yet isn't checked here: its
// calls are gated on their own floor all the same.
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
	return 0, ""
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
		if floor := tc.KindFloor(); mandate.ClassRank(g.Kind) < mandate.ClassRank(floor) {
			return g.Action + "'s kind is " + g.Kind + ", below the lowest a Card may sign for it (" + floor +
				"): something other than its name says what it does, so its kind stays " + floor
		}
	}
	return ""
}

// draftKindRefusal is why a drafted Card's kinds can't be drafted, and its
// status; 0 when they can. A draft, whoever submits it, carries no kind
// below its tool's stored class: only the person lowers a kind, on their own
// signed change of the Card (the issue route, held to the floor alone), so a
// drafter can never put a lowering in their mouth. Every draft path reads
// it: create, preview, confirm, redraft and a trial's Cards.
func (h *MandatesHandler) draftKindRefusal(r *http.Request, tenantID string, m mandate.Mandate) (int, string) {
	if !gatewayCard(m) || !slices.ContainsFunc(m.Grants, func(g mandate.Grant) bool { return g.Kind != "" }) {
		return 0, ""
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return http.StatusServiceUnavailable, "KIFF couldn't read what this Card's tools do, so the kinds it drafts can't be checked; try again"
	}
	if msg := kindBelowClass(m, classes); msg != "" {
		return http.StatusBadRequest, msg
	}
	return 0, ""
}

// kindBelowClass is why one of m's grants drafts a kind below its tool's
// class, or "".
func kindBelowClass(m mandate.Mandate, classes map[string]tooloutcome.ToolClass) string {
	for _, g := range m.Grants {
		tc, ok := toolClassOf(classes, g.Action)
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
	if d, _ := card["domain"].(string); d != "" && !strings.EqualFold(d, gatewayDomain) {
		return
	}
	for _, g := range jsonObjects(card["grants"]) {
		action, _ := g["action"].(string)
		if tc, ok := toolClassOf(classes, action); ok && tc.Class != "" {
			g["tool_class"], g["kind_floor"] = tc.Class, tc.KindFloor()
		}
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
	found := false
	for name, tc := range classes {
		if !strings.EqualFold(name, action) {
			continue
		}
		c, oc := mandate.ClassRank(tc.Class), mandate.ClassRank(out.Class)
		if !found || c > oc || (c == oc && mandate.ClassRank(tc.KindFloor()) > mandate.ClassRank(out.KindFloor())) {
			out, found = tc, true
		}
	}
	return out, found
}
