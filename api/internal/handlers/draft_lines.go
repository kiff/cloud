package handlers

import (
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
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
	// What the Cards open, by category, and whether every tool of a category
	// is stopped each call before it runs: KIFF's own gate on the grant (asks,
	// or closed), or a Card that counts 0 calls a day. A tool with no class KIFF can find is a
	// category KIFF can't name: unclear, never skipped.
	var opened []string
	held := map[string]bool{}
	open := func(c string, hold bool) {
		if !slices.Contains(opened, c) {
			opened = append(opened, c)
			held[c] = hold
			return
		}
		held[c] = held[c] && hold
	}
	for _, m := range cards {
		if !strings.EqualFold(m.Domain, gatewayDomain) {
			continue
		}
		shown := cardJSON(m, h.now())
		every := holdsEveryCallJSON(shown)
		grants := jsonObjects(shown["grants"])
		for i, g := range m.Grants {
			tc, ok := toolClassOf(classes, g.Action)
			if !ok || (tc.Class == "" && !tc.Unknown) {
				// No class KIFF can find: the gateway closes a tool no rule
				// knows, so it's gated as one (irreversible, unknown), in
				// its browser category or unclear.
				ok = false
				tc = tooloutcome.ToolClass{Class: mandate.ClassIrreversible, Unknown: true, HandsOutRead: true}
			}
			var gv gateView
			if i < len(grants) {
				gv = gateOf(shown, grants[i], tc)
			}
			c := cardlines.CategoryOf(g.Action, "", false, false)
			if ok {
				c = cardlines.CategoryOf(g.Action, tc.Class, tc.Unknown, readOnly[g.Action])
			}
			if !tc.Unknown && gv.why == gateWhyAccess {
				// Calls that hand out access open data leaving, as gate_why
				// says on the Card tafs cloud and the apps read. Where only
				// some do, the others open the tool's own category too, held
				// by what KIFF does with them (gate_else).
				open(cardlines.DataOut, every || stops(gv.gate))
				if gv.otherwise == "" {
					continue
				}
				gv.gate = gv.otherwise
			}
			open(c, every || stops(gv.gate))
		}
	}
	if c, bad := cardlines.Understates(lines, opened, held); bad {
		return nil, http.StatusUnprocessableEntity, "lines_understate: the Cards open " + c + ", and no line says what KIFF does with it (a line asks first only where the Cards hold every call)"
	}
	out, _ := json.Marshal(lines)
	return out, 0, ""
}

// cardJSON is m as KIFF shows a Card, for the gate it serves (gateOf).
func cardJSON(m mandate.Mandate, now time.Time) map[string]any {
	var out map[string]any
	b, _ := json.Marshal(mandateView(m, now))
	_ = json.Unmarshal(b, &out)
	return out
}

// holdsEveryCallJSON says whether card stops every call before it runs: a
// count of 0 calls a calendar day over every call. Past its limit a call is
// held for its owner or refused, as the Card's policy says; either way no
// call runs unasked, so a line that asks first says no less than the Card.
func holdsEveryCallJSON(card map[string]any) bool {
	for _, a := range jsonObjects(card["aggregates"]) {
		if strings.EqualFold(jsonStr(a["quantity"]), "count") && jsonStr(a["per"]) == "" && jsonStr(a["window"]) == "calendar_day" && zeroLimit(a["limit"]) {
			return true
		}
	}
	return false
}

// zeroLimit says whether a count's limit is a number and 0.
func zeroLimit(v any) bool {
	switch n := v.(type) {
	case float64:
		return n == 0
	case json.Number:
		f, err := n.Float64()
		return err == nil && f == 0
	}
	return false
}

// stops says whether a gate stops every call before it runs: KIFF asks its
// owner, or the grant doesn't open the call.
func stops(gate string) bool { return gate == gateAsks || gate == gateClosed }
