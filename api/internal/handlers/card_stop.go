package handlers

import (
	"net/http"

	"github.com/kiff/cloud/api/internal/mandate"
)

// stopRefusal is why m, a stop on money with no total (mandate.StopsOnly),
// doesn't stop the money its tools move: each tool must move money, as KIFF has
// it classed, and be capped on the amount it moves
// (tooloutcome.ToolClass.Amount). A cap on any other field bounds no money, so
// it counts as none. Any other Card is left to mandate.Validate.
func (h *MandatesHandler) stopRefusal(r *http.Request, tenantID string, m mandate.Mandate) (int, string) {
	if !m.StopsOnly() {
		return 0, ""
	}
	if !gatewayCard(m) {
		return http.StatusBadRequest, errNoAggregate
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return http.StatusServiceUnavailable, "KIFF couldn't read what this Card's tools do, so a Card with no total can't be checked; try again"
	}
	for _, g := range m.Grants {
		tc, _ := toolClassOf(classes, g.Action)
		if class, _ := gateClassOf(tc, g.Kind); class != mandate.ClassMoney || !g.CapsAmount(tc.Amount) {
			return http.StatusBadRequest, errNoAggregate + ": with no total, each tool must move money and be capped on the amount it moves, and " + g.Action + " isn't"
		}
	}
	return 0, ""
}
