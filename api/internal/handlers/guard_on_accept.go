package handlers

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/mandate"
)

// WithGuardOnAccept turns on KIFF adding its own safety ceiling to a drafted
// Card (mandate.NeedsGuard) and stripping a draft's own. Off, a draft's
// guard is accepted as validateGuard allows, as before.
func WithGuardOnAccept(on bool) MandatesOption {
	return func(h *MandatesHandler) { h.guardOnAccept = on }
}

// tenantSet is ids as a set; blank ids are passed over.
func tenantSet(tenants []string) map[string]bool {
	var out map[string]bool
	for _, t := range tenants {
		if t = strings.TrimSpace(t); t != "" {
			if out == nil {
				out = map[string]bool{}
			}
			out[t] = true
		}
	}
	return out
}

// WithGuardOnAcceptFor turns KIFF's own ceiling on for these accounts alone
// (KIFF_GUARD_ON_ACCEPT_TENANTS): a test account tries it before every account
// takes it. Blank ids are passed over.
func WithGuardOnAcceptFor(tenants []string) MandatesOption {
	return func(h *MandatesHandler) {
		for _, t := range tenants {
			if t = strings.TrimSpace(t); t != "" {
				if h.guardOnAcceptTenants == nil {
					h.guardOnAcceptTenants = map[string]bool{}
				}
				h.guardOnAcceptTenants[t] = true
			}
		}
	}
}

// guardsOn says whether KIFF's own ceiling is on for tenantID: on every
// account (WithGuardOnAccept), or on that one (WithGuardOnAcceptFor).
func (h *MandatesHandler) guardsOn(tenantID string) bool {
	return h.guardOnAccept || h.guardOnAcceptTenants[tenantID]
}

// guardsOnAccept is raw with KIFF's ceiling as KIFF's rules give it: each
// Card's own guard stripped, then KIFF's added where NeedsGuard says, so it
// is in the bytes the person reads and signs. A Card that revises one in
// force holding a guard keeps a guard unless it now holds a total of the
// owner's own: a signed ceiling is never taken away. changed says whether
// raw differs from what came in.
func guardsOnAccept(raw []json.RawMessage, cards, inForce []mandate.Mandate, classOf func(string) string, now time.Time) ([]json.RawMessage, bool) {
	out, ch := guardsApplied(raw, cards, inForce, classOf, now)
	return out, ch.changed()
}

// guardChange is what guardsApplied did to a draft's Cards: the index of
// each Card KIFF added its ceiling to, carrying none before, and whether it
// removed or reshaped a ceiling a Card carried. Adding only narrows, so a
// signed draft takes it when the digest it signed names it (guardLine);
// removing widens past the signature, so a signed draft never takes it.
type guardChange struct {
	added    []int
	reshaped bool
}

func (c guardChange) changed() bool { return len(c.added) > 0 || c.reshaped }

// guardsApplied is guardsOnAccept, saying what it changed (guardChange).
func guardsApplied(raw []json.RawMessage, cards, inForce []mandate.Mandate, classOf func(string) string, now time.Time) ([]json.RawMessage, guardChange) {
	var ch guardChange
	if len(raw) != len(cards) {
		return raw, ch
	}
	out := make([]json.RawMessage, len(raw))
	for i, c := range cards {
		others := make([]mandate.Mandate, 0, len(cards))
		for j, o := range cards {
			if j != i {
				others = append(others, o)
			}
		}
		add := kiffWantsGuard(c, others, inForce, classOf, now)
		// Numbers stay as sent (UseNumber): a Card KIFF adds its ceiling to
		// is re-encoded, and every term but the ceiling must keep its signed
		// value, an int64 above 2^53 included, never rounded through float64.
		var body map[string]any
		dec := json.NewDecoder(bytes.NewReader(raw[i]))
		dec.UseNumber()
		if err := dec.Decode(&body); err != nil || dec.More() {
			return raw, guardChange{}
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
			return raw, guardChange{}
		}
		out[i] = b
		if string(b) == string(raw[i]) {
			continue
		}
		if add && len(kept) == len(aggs)+1 {
			ch.added = append(ch.added, i)
		} else {
			ch.reshaped = true
		}
	}
	return out, ch
}

// kiffWantsGuard says whether KIFF's ceiling belongs on c, read without any
// guard c carries: KIFF's rules (mandate.NeedsGuard) against the other
// Cards drafted with it and those in force, or a signed guard on the Card
// in force that c revises, kept while c holds no total of the owner's own.
func kiffWantsGuard(c mandate.Mandate, drafted, inForce []mandate.Mandate, classOf func(string) string, now time.Time) bool {
	stripped := asStored(c, inForce)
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

// asStored is c with what happens past its limits as the store will write it: a
// Card that doesn't say keeps the policy of the one in force it revises, and a
// new one asks its owner (mandate.OnExceedKeep). A rule that reads whether a
// Card comes home reads the Card that will be in force.
func asStored(c mandate.Mandate, inForce []mandate.Mandate) mandate.Mandate {
	if c.OnExceed != mandate.OnExceedKeep && c.OnExceed != "" {
		return c
	}
	c.OnExceed = mandate.OnExceedOwner
	for _, o := range inForce {
		if o.ID == c.ID {
			c.OnExceed = o.OnExceed
		}
	}
	return c
}

// ceilingNotKIFFs is why a signed draft, or a preview, is refused with the
// switch on: KIFF's rules would remove or reshape its ceiling, and a signed
// draft's Cards are never wider than the bytes signed.
const ceilingNotKIFFs = "these Cards' safety ceiling isn't the one KIFF's rules give (count, 10000, calendar_day, origin guard, only where they put it): draft them again as KIFF words them, then sign"

// guardsForDraft is a draft's Cards with KIFF's ceiling as its rules give it
// (guardsOnAccept), and what that changed. A signed draft, or a preview of
// one to sign, is never made wider: a ceiling removed or reshaped refuses it
// (409). A ceiling only added is taken, bound by the digest the owner signs
// (openingsDigest's guard lines): it narrows, answers nothing and is never
// drawn. Anything that could widen goes in the Cards and is shown. An
// unsigned draft is rewritten, and waits for its owner to confirm it as it
// now reads.
//
// The Cards in force are read here, before the draft is stored, as the
// rest of the draft's checks read them; the issue that follows locks only
// the Cards it writes, revises and retires.
func (h *MandatesHandler) guardsForDraft(r *http.Request, tenantID string, raw []json.RawMessage, cards []mandate.Mandate, signed bool) ([]json.RawMessage, guardChange, int, string) {
	existing, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		return nil, guardChange{}, http.StatusServiceUnavailable, "the account's Cards could not be read; try again"
	}
	inForce := slices.DeleteFunc(existing, func(m mandate.Mandate) bool { return !m.Active(h.now()) })
	guarded, ch := guardsApplied(raw, cards, inForce, h.storedClassOf(r, tenantID), h.now())
	if ch.reshaped && signed {
		return nil, guardChange{}, http.StatusConflict, ceilingNotKIFFs
	}
	return guarded, ch, 0, ""
}

// ceilingFirst is guardsForDraft over raw read as drafted Cards, before
// they're checked: a Card KIFF's rules bound by its ceiling alone holds no
// total of its own, so it's a Card only once the ceiling is in. A Card that
// can't be read is left as it came, for draftCards to say why.
//
// Each Card carries its domain's id as prepareCard records it, so rule 1
// reads it beside the Cards in force (sameReader matches on the id whenever
// either Card has one, and a Card in force always does).
func (h *MandatesHandler) ceilingFirst(r *http.Request, tenantID string, raw []json.RawMessage, signed bool) ([]json.RawMessage, guardChange, int, string) {
	cards := make([]mandate.Mandate, len(raw))
	ids := map[string]string{}
	for i, c := range raw {
		var body mandateBody
		if json.Unmarshal(c, &body) != nil {
			return raw, guardChange{}, 0, ""
		}
		m, err := draftMandate(body, tenantID)
		if err != nil {
			return raw, guardChange{}, 0, ""
		}
		if m.Domain != "" {
			id, ok := ids[m.Domain]
			if !ok {
				if _, id, err = h.actionsFor(r, tenantID, m.Domain); err != nil {
					return raw, guardChange{}, 0, ""
				}
				ids[m.Domain] = id
			}
			m.DomainID = id
		}
		cards[i] = m
	}
	return h.guardsForDraft(r, tenantID, raw, cards, signed)
}

type rewriteMarkKey struct{}

// withRewriteMark lets newDraft say it rewrote the draft (draftRewrote), for
// the submit to read (rewroteDraft).
func withRewriteMark(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), rewriteMarkKey{}, new(bool)))
}

func draftRewrote(r *http.Request) {
	if p, ok := r.Context().Value(rewriteMarkKey{}).(*bool); ok {
		*p = true
	}
}

func rewroteDraft(r *http.Request) bool {
	p, ok := r.Context().Value(rewriteMarkKey{}).(*bool)
	return ok && *p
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
// gateway's stored classes; "" for a tool it has none for. A tool no rule
// knows is irreversible, as KIFF decides it: opened, each of its calls asks.
func (h *MandatesHandler) storedClassOf(r *http.Request, tenantID string) func(string) string {
	classes, _ := h.toolClassesRead(r, tenantID)
	return func(action string) string {
		tc, ok := toolClassOf(classes, action)
		if !ok {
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

// unmarkedCeiling says whether a holds KIFF's ceiling's shape (a count of
// 10,000 calls a calendar day, of every call) with no origin: KIFF would read
// it as the owner's own count, which answers an opened irreversible call on
// its own and is drawn as the owner's line, though no owner set it.
func unmarkedCeiling(a mandate.Aggregate) bool {
	g := mandate.KIFFGuard()
	return !a.Guard() && a.Quantity.Kind == mandate.KindCount && a.Quantity.AllCalls() && a.Limit == g.Limit && a.Window == g.Window
}

// unmarkedCeilingWhy is why cards are refused: one holds KIFF's ceiling's
// shape with no origin, and the Card of its id in force doesn't already hold
// that total as signed (a revision keeps a term it was signed with).
func unmarkedCeilingWhy(cards, inForce []mandate.Mandate) string {
	for _, c := range cards {
		for _, a := range c.Aggregates {
			if !unmarkedCeiling(a) {
				continue
			}
			kept := slices.ContainsFunc(inForce, func(o mandate.Mandate) bool {
				return o.ID == c.ID && slices.ContainsFunc(o.Aggregates, unmarkedCeiling)
			})
			if !kept {
				return "a count of 10000 calls a calendar_day is KIFF's own safety ceiling: send it with origin guard, or set a count of your own"
			}
		}
	}
	return ""
}

// unmarkedCeilingRefusal is unmarkedCeilingWhy against the account's Cards
// in force, for a Card issued directly or drafted. It refuses only with KIFF's
// ceiling on (KIFF_GUARD_ON_ACCEPT): until then a client may still send the
// shape unmarked, as some did until the ceiling's mark was written, and its
// Card is issued as before.
func (h *MandatesHandler) unmarkedCeilingRefusal(r *http.Request, tenantID string, cards []mandate.Mandate) (int, string) {
	if !h.guardsOn(tenantID) || !slices.ContainsFunc(cards, func(c mandate.Mandate) bool { return slices.ContainsFunc(c.Aggregates, unmarkedCeiling) }) {
		return 0, ""
	}
	existing, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		return http.StatusServiceUnavailable, "the account's Cards could not be read; try again"
	}
	inForce := slices.DeleteFunc(existing, func(o mandate.Mandate) bool { return !o.Active(h.now()) })
	if why := unmarkedCeilingWhy(cards, inForce); why != "" {
		return http.StatusUnprocessableEntity, why
	}
	return 0, ""
}
