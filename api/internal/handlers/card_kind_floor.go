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
		tc, ok := classes[g.Action]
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

// withKindFloors puts each gateway tool's class (tool_class) and floor
// (kind_floor) on a drafted Card's grants as shown. The class is the lowest
// kind a draft may carry: only the person lowers it, on the phone, never a
// drafter. The floor is the lowest the person may sign, so the app offers
// only the kinds KIFF keeps; a tool whose floor is its class is one nothing
// lets anyone lower.
func withKindFloors(card map[string]any, classes map[string]tooloutcome.ToolClass) {
	if d, _ := card["domain"].(string); d != "" && !strings.EqualFold(d, gatewayDomain) {
		return
	}
	for _, g := range jsonObjects(card["grants"]) {
		action, _ := g["action"].(string)
		if tc, ok := classes[action]; ok && tc.Class != "" {
			g["tool_class"], g["kind_floor"] = tc.Class, tc.KindFloor()
		}
	}
}
