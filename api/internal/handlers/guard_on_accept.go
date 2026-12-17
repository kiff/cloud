package handlers

import (
	"encoding/json"
	"net/http"
	"slices"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// WithGuardOnAccept turns on KIFF adding its own safety ceiling to a drafted
// Card (mandate.NeedsGuard) and stripping a draft's own. Off, a draft's
// guard is accepted as validateGuard allows, as before.
func WithGuardOnAccept(on bool) MandatesOption {
	return func(h *MandatesHandler) { h.guardOnAccept = on }
}

// guardsOnAccept is raw with KIFF's ceiling as KIFF's rules give it: each
// Card's own guard stripped, then KIFF's added where NeedsGuard says, so it
// is in the bytes the person reads and signs. A Card that revises one in
// force holding a guard keeps a guard unless it now holds a total of the
// owner's own: a signed ceiling is never taken away. changed says whether
// raw differs from what came in.
func guardsOnAccept(raw []json.RawMessage, cards, inForce []mandate.Mandate, classOf func(string) string, now time.Time) ([]json.RawMessage, bool) {
	if len(raw) != len(cards) {
		return raw, false
	}
	out := make([]json.RawMessage, len(raw))
	changed := false
	for i, c := range cards {
		others := make([]mandate.Mandate, 0, len(cards))
		for j, o := range cards {
			if j != i {
				others = append(others, o)
			}
		}
		add := kiffWantsGuard(c, others, inForce, classOf, now)
		var body map[string]any
		if err := json.Unmarshal(raw[i], &body); err != nil {
			return raw, false
		}
		aggs, _ := body["aggregates"].([]any)
		kept := make([]any, 0, len(aggs)+1)
		for _, a := range aggs {
			if m, ok := a.(map[string]any); ok && m["origin"] == string(mandate.OriginGuard) {
				continue
			}
			kept = append(kept, a)
		}
		// A draft that already carries exactly KIFF's one ceiling where KIFF
		// would add it keeps its own bytes.
		if add && len(kept) == len(aggs)-1 {
			out[i] = raw[i]
			continue
		}
		if add {
			kept = append(kept, map[string]any{"quantity": "count", "limit": mandate.GuardLimit, "window": string(mandate.WindowCalendarDay), "origin": string(mandate.OriginGuard)})
		}
		if len(kept) == len(aggs) && !add {
			out[i] = raw[i]
			continue
		}
		if len(kept) == 0 {
			delete(body, "aggregates")
		} else {
			body["aggregates"] = kept
		}
		b, err := json.Marshal(body)
		if err != nil {
			return raw, false
		}
		out[i] = b
		changed = changed || string(b) != string(raw[i])
	}
	return out, changed
}

// kiffWantsGuard says whether KIFF's ceiling belongs on c, read without any
// guard c carries: KIFF's rules (mandate.NeedsGuard) against the other
// Cards drafted with it and those in force, or a signed guard on the Card
// in force that c revises, kept while c holds no total of the owner's own.
func kiffWantsGuard(c mandate.Mandate, drafted, inForce []mandate.Mandate, classOf func(string) string, now time.Time) bool {
	stripped := c
	stripped.Aggregates = slices.DeleteFunc(slices.Clone(c.Aggregates), mandate.Aggregate.Guard)
	others := slices.Clone(drafted)
	for _, o := range inForce {
		if o.ID != c.ID {
			others = append(others, o)
		}
	}
	if mandate.NeedsGuard(stripped, others, classOf, now) {
		return true
	}
	if len(stripped.Aggregates) > 0 {
		return false
	}
	return slices.ContainsFunc(inForce, func(o mandate.Mandate) bool {
		return o.ID == c.ID && slices.ContainsFunc(o.Aggregates, mandate.Aggregate.Guard)
	})
}

// guardMismatch is why a Card issued directly is refused with the switch on:
// it carries KIFF's ceiling where KIFF's rules wouldn't put it, or lacks it
// where they would. The Card stored is the body signed, byte for byte, so
// KIFF never writes the ceiling in after the signature; it refuses instead.
func guardMismatch(c mandate.Mandate, inForce []mandate.Mandate, classOf func(string) string, now time.Time) string {
	want := kiffWantsGuard(c, nil, inForce, classOf, now)
	has := slices.ContainsFunc(c.Aggregates, mandate.Aggregate.Guard)
	switch {
	case want && !has:
		return "KIFF adds its own safety ceiling to this Card (count, 10000, calendar_day, origin guard): draft it again through the agent drafts, or sign it with that ceiling"
	case has && !want:
		return "this Card carries KIFF's safety ceiling where KIFF puts none (its own totals bind it): sign it without the guard"
	}
	return ""
}

// guardRefusal is guardMismatch for a Card issued directly, against the
// account's Cards in force and its tools' stored classes.
func (h *MandatesHandler) guardRefusal(r *http.Request, tenantID string, m mandate.Mandate) (int, string) {
	existing, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		return http.StatusServiceUnavailable, "the account's Cards could not be read; try again"
	}
	inForce := slices.DeleteFunc(existing, func(o mandate.Mandate) bool { return !o.Active(h.now()) })
	if why := guardMismatch(m, inForce, h.storedClassOf(r, tenantID), h.now()); why != "" {
		return http.StatusUnprocessableEntity, why
	}
	return 0, ""
}

// storedClassOf is the class KIFF decides an action's calls in, from the
// gateway's stored classes; "" for a tool it has no known class for.
func (h *MandatesHandler) storedClassOf(r *http.Request, tenantID string) func(string) string {
	classes, _ := h.toolClassesRead(r, tenantID)
	return func(action string) string {
		tc, ok := toolClassOf(classes, action)
		if !ok || tc.Unknown {
			return ""
		}
		return tc.Class
	}
}

// WithTotalsForActions turns on taking a Card total that counts only some
// actions' calls (contract.CardAggregate.Actions). Off, such a Card is
// refused wherever it is made, so none is in force while a reader of
// Cards still reads every total as one of every call.
func WithTotalsForActions(on bool) MandatesOption {
	return func(h *MandatesHandler) { h.totalsForActions = on }
}
