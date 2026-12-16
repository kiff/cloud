package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/mandate"
)

// A draft's lines (cardlines): the Card as
// lines by category, which its owner reads and confirms. They're part of
// the draft's version, so what's confirmed is what was read, and they never
// change what a Card enforces. KIFF's own check is the one that can't be
// left to tafs cloud's: no line understates the Cards. Every category a
// gateway Card opens, by the tool's class KIFF enforces, is drawn as one the
// taf may do, never as one it can't, failing closed.

type draftLinesKey struct{}

// withDraftLines carries a submit's lines to newDraft, as withOpeningsWant
// carries its openings: every way a draft is made goes through newDraft.
func withDraftLines(r *http.Request, raw json.RawMessage) *http.Request {
	if len(raw) == 0 {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), draftLinesKey{}, raw))
}

// draftLines reads the submit's lines and checks them against the Cards it
// would issue: nil for a draft with none. A status and message refuse it.
func (h *MandatesHandler) draftLines(r *http.Request, tenantID string, cards []mandate.Mandate) (json.RawMessage, int, string) {
	raw, _ := r.Context().Value(draftLinesKey{}).(json.RawMessage)
	lines, err := cardlines.Parse(raw)
	if err != nil {
		return nil, http.StatusBadRequest, err.Error()
	}
	if len(lines) == 0 {
		return nil, 0, ""
	}
	classes, read := h.toolClassesRead(r, tenantID)
	if !read {
		return nil, http.StatusServiceUnavailable, "the account's tools can't be read now, so the lines can't be checked; try again"
	}
	var readOnly map[string]bool
	if ro, ok := h.titles.(GatewayToolsReadOnly); ok && h.titles != nil {
		if readOnly, err = ro.ReadOnlyTools(r.Context(), tenantID); err != nil {
			return nil, http.StatusServiceUnavailable, "the account's tools can't be read now, so the lines can't be checked; try again"
		}
	}
	var opened []string
	for _, m := range cards {
		if !strings.EqualFold(m.Domain, gatewayDomain) {
			continue
		}
		for _, g := range m.Grants {
			tc, ok := toolClassOf(classes, g.Action)
			if !ok || (tc.Class == "" && !tc.Unknown) {
				continue
			}
			c := cardlines.CategoryOf(g.Action, tc.Class, tc.Unknown, readOnly[g.Action])
			if !slices.Contains(opened, c) {
				opened = append(opened, c)
			}
		}
	}
	if c, bad := cardlines.Understates(lines, opened); bad {
		return nil, http.StatusUnprocessableEntity, "lines_understate: the Cards open " + c + ", and no line says the taf may do it"
	}
	out, _ := json.Marshal(lines)
	return out, 0, ""
}
