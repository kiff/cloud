package handlers

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/contract"
)

// GatewayToolClasses reads the class the gateway recorded for each of an
// account's tools (K4). The tool titles reader may implement it.
type GatewayToolClasses interface {
	ToolClasses(ctx context.Context, tenantID string) (map[string]tooloutcome.ToolClass, error)
}

// toolClasses is the account's tools' recorded classes, by the name a Card
// grants them under. None when they can't be read: a draft then opens
// nothing, and its tool's gated calls are refused until the owner opens them.
func (h *MandatesHandler) toolClasses(r *http.Request, tenantID string) map[string]tooloutcome.ToolClass {
	m, _ := h.toolClassesRead(r, tenantID)
	return m
}

// withSignedSites is classes with the sites that each browser's connection was signed for, for its page tool, from that tool's
// profile in force. Where the profiles can't be read none is known, so no search goes by itself and no line says that one does.
func (h *MandatesHandler) withSignedSites(r *http.Request, tenantID string, classes map[string]tooloutcome.ToolClass) map[string]tooloutcome.ToolClass {
	tp, ok := h.titles.(GatewayToolProfiles)
	if !ok || !slices.ContainsFunc(slices.Collect(maps.Keys(classes)), contract.PageTool) {
		return classes
	}
	profiles, err := readOnce(r.Context(), "profiles of "+tenantID, func() (map[string][]byte, error) { return tp.ToolProfiles(r.Context(), tenantID) })
	if err != nil {
		h.logger.WarnContext(r.Context(), "drafts: tool profiles unreadable", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		return classes
	}
	out := maps.Clone(classes)
	for name, tc := range classes {
		var p struct {
			Vendor string `json:"vendor"`
		}
		if contract.PageTool(name) && json.Unmarshal(profiles[name], &p) == nil {
			tc.Sites = contract.SitesNamed(p.Vendor)
			out[name] = tc
		}
	}
	return out
}

// toolClassesRead is toolClasses, and whether they were read: false when
// the gateway's record can't be read, so a Card's words can't tell what a
// tool's write does.
func (h *MandatesHandler) toolClassesRead(r *http.Request, tenantID string) (map[string]tooloutcome.ToolClass, bool) {
	var m map[string]tooloutcome.ToolClass
	if tc, ok := h.titles.(GatewayToolClasses); ok && h.titles != nil {
		stored, err := readOnce(r.Context(), "classes of "+tenantID, func() (map[string]tooloutcome.ToolClass, error) {
			return tc.ToolClasses(r.Context(), tenantID)
		})
		if err != nil {
			h.logger.WarnContext(r.Context(), "drafts: tool classes unreadable", slog.String("tenant", tenantID), slog.String("err", err.Error()))
			return nil, false
		}
		m = h.withSignedSites(r, tenantID, stored)
	}
	// A batch's preview: its tools' classes, as connecting them would store
	// them, over the stored ones (a tool the batch replaces gets its new one).
	if o := overlayOf(r); o != nil && len(o.classes) > 0 {
		m = maps.Clone(m)
		if m == nil {
			m = map[string]tooloutcome.ToolClass{}
		}
		maps.Copy(m, o.classes)
	}
	m = withSites(m, connectsFrom(r))
	// What each tool's contract declares, for a count of 0 per item
	// (tooloutcome.ToolClass.Declares): unread, each stays nil.
	if len(m) > 0 {
		if actions, _, err := h.actionsFor(r, tenantID, gatewayDomain); err == nil {
			m = maps.Clone(m)
			spec := domain.Spec{Actions: actions}
			for name, tc := range m {
				tc.Declares = declaredStrings(spec, name)
				if tc.Declares == nil {
					tc.Declares = map[string]bool{}
				}
				m[name] = tc
			}
		}
	}
	return m, true
}

// draftOpenings fills a drafted gateway Card's openings (K4) for the tools
// it grants whose irreversible calls would be refused unopened: the narrowest the tool's
// reviewed table gives (change_client_invoice_status for operation =
// finalize), and its whole class only when there is none. A tool whose
// table lowers its class on a condition is opened nothing: a call that
// fixes the condition (create_client_invoice with status draft) is a write
// already, and its whole class would open every other call, finalising
// included. Delete and money are never filled: they start closed and open
// only when the grant names them itself, as the owner asked (28 Nov
// ruling). Nor is a tool irreversible by "unknown is closed" alone, on no
// reviewed route (ToolClass.Unknown): each of its calls asks its owner
// whatever a Card counts, so no Card says it opens them; the owner opens it
// on the grant if the taf needs it.
// A grant that names its own openings keeps them. Each opening is a widening the owner
// reads, line by line, before the fingerprint (OpensOnNew, Widens). It
// reports whether it opened anything.
func draftOpenings(body *mandateBody, classes map[string]tooloutcome.ToolClass) bool {
	if body.Domain != gatewayDomain || len(classes) == 0 {
		return false
	}
	filled := false
	for i := range body.Grants {
		g := &body.Grants[i]
		tc, ok := classes[g.Action]
		if len(g.Opens) > 0 || !ok || tc.LooksByMark() && g.Kind == mandate.ClassRead || tc.Conditioned || tc.Unknown || tc.Class != mandate.ClassIrreversible || tc.About() != "" {
			continue
		}
		if len(tc.Opens) == 0 {
			g.Opens = []mandateOpeningBody{{Class: tc.Class}}
		} else {
			for _, o := range tc.Opens {
				g.Opens = append(g.Opens, mandateOpeningBody{Class: tc.Class, Argument: o.Argument, Value: o.Value})
			}
		}
		if len(g.Opens) > mandate.MaxOpens {
			// More one-value openings than a grant holds: none, and the
			// owner opens what the taf needs.
			g.Opens = nil
			continue
		}
		filled = true
	}
	return filled
}

// draftLooks names, on a drafted gateway Card, each tool that its app marks as one that only looks and that KIFF held for its name alone
// (ToolClass.LooksByMark): its line says so, and the yes to the Card lets its calls go. A grant that says something else of its tool keeps
// it, a stricter kind among them, and so does one with an opening of its own. A name from before is written again of the tool as it is
// now, so a change is read of today's tool, and goes where the mark did. It reports whether it wrote anything.
func draftLooks(body *mandateBody, classes map[string]tooloutcome.ToolClass) bool {
	if body.Domain != gatewayDomain || len(classes) == 0 {
		return false
	}
	wrote := false
	for i := range body.Grants {
		g := &body.Grants[i]
		tc, _ := toolClassOf(classes, g.Action)
		named := g.Kind == mandate.ClassRead && g.KindFrom == "app"
		switch {
		case !tc.LooksByMark() && named:
			g.Kind, g.KindFrom, g.SaidOf = "", "", ""
		case !tc.LooksByMark() || named && g.SaidOf == tc.SaidOf || !named && (g.Kind != "" || g.SaidOf != "" || len(g.Opens) > 0 || g.Purchase != nil):
			continue
		default:
			g.Kind, g.KindFrom, g.SaidOf = mandate.ClassRead, "app", tc.SaidOf
		}
		wrote = true
	}
	return wrote
}

// unprovedTools are the account's tools whose write no review proves
// (tooloutcome.ToolClass.Unproved), by the name a Card grants them under:
// a Card's irreversible opening on one reads that its app doesn't say what
// it does, never that it can't be undone. When the classes can't be read,
// every tool is (everyTool): KIFF can't tell what any of them does either,
// so no opening says only that it can't be undone.
func (h *MandatesHandler) unprovedTools(r *http.Request, tenantID string) map[string]bool {
	return unprovedOf(h.toolClassesRead(r, tenantID))
}

// everyTool, in unprovedTools, stands for every tool: no tool is named
// with a NUL byte.
const everyTool = "\x00every tool"

// isUnproved is whether action's irreversible openings read OpensUnproved.
func isUnproved(unproved map[string]bool, action string) bool {
	return unproved[everyTool] || unproved[action]
}

// cardTools is what a Card's lines read of the account's tools: those whose
// write no review proves (unprovedOf), and each tool's amount argument
// (tooloutcome.ToolClass.Amount), the one a money cap bounds.
type cardTools struct {
	unproved map[string]bool
	amounts  map[string]string
	// only is who each tool's calls go to and nobody else, where that's settled (tooloutcome.Reaches.Only).
	only map[string][]string
	// sites are those each page tool's connection names (tooloutcome.ToolClass.Sites).
	sites map[string][]string
	// unpaid says that KIFF doesn't pay what a Card of the account decides by itself in a currency. Nil where the Card at hand
	// can't say that it buys alone (prepareCard).
	unpaid func(currency string) bool
}

// toolsOf is cardTools from the account's classes, read or not: unread, every
// tool is unproved and none has an amount argument, so no money maximum is
// said.
func toolsOf(classes map[string]tooloutcome.ToolClass, read bool) cardTools {
	t := cardTools{unproved: unprovedOf(classes, read)}
	if read {
		for name, tc := range classes {
			if tc.Amount != "" {
				if t.amounts == nil {
					t.amounts = map[string]string{}
				}
				t.amounts[name] = tc.Amount
			}
			if len(tc.Sites) > 0 {
				if t.sites == nil {
					t.sites = map[string][]string{}
				}
				t.sites[name] = tc.Sites
			}
			if tc.Reaches != nil && len(tc.Reaches.Only) > 0 {
				if t.only == nil {
					t.only = map[string][]string{}
				}
				t.only[name] = tc.Reaches.Only
			}
		}
	}
	return t
}

func unprovedOf(classes map[string]tooloutcome.ToolClass, read bool) map[string]bool {
	if !read {
		return map[string]bool{everyTool: true}
	}
	var out map[string]bool
	for name, tc := range classes {
		if tc.Unproved && tc.Class == mandate.ClassIrreversible {
			if out == nil {
				out = map[string]bool{}
			}
			out[name] = true
		}
	}
	return out
}

// fillOpenings fills the openings of a draft's Cards as it is made or
// previewed (draftOpenings), never as it is confirmed: the Cards confirmed
// are the ones the owner read. A Card that doesn't decode is left for
// draftCards to refuse. On every account, and never for an Allow from
// a held call: that offer is the held call's terms, which the app compares
// key by key.
func (h *MandatesHandler) fillOpenings(r *http.Request, tenantID string, raw []json.RawMessage, fromHold string) ([]json.RawMessage, int, string) {
	if fromHold != "" || len(raw) == 0 {
		return raw, 0, ""
	}
	classes := h.toolClasses(r, tenantID)
	if len(classes) == 0 {
		return raw, 0, ""
	}
	out := slices.Clone(raw)
	for i, c := range raw {
		var body mandateBody
		dec := json.NewDecoder(bytes.NewReader(c))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil {
			continue
		}
		if looks := draftLooks(&body, classes); !draftOpenings(&body, classes) && !looks {
			continue
		}
		filled, err := json.Marshal(body)
		if err != nil {
			return nil, http.StatusInternalServerError, "fill the draft's openings failed"
		}
		out[i] = filled
	}
	return out, 0, ""
}

// openingsDigest is what KIFF filled into before to make after: each look it named
// (draftLooks), with its tool's digest, each filled grant's Card id, action and openings (class, argument, value), in the
// body's own order, then each Card KIFF added its safety ceiling to
// (guarded, by index), with the ceiling itself, then each new Card it wrote
// how long a question waits on (waited), with the wait, hashed. The preview answers
// it, and a submit carries it back in its signed body
// (agentDraftBody.OpeningsDigest), so what KIFF adds to the Cards signed is
// what the owner read. Nothing filled is the digest of nothing, never absent.
//
// Each line is one JSON array, so no field can spell another line: a
// draft's argument or value may carry any byte, a newline included.
func openingsDigest(before, after []json.RawMessage, guarded []int, waited ...int) string {
	var b bytes.Buffer
	line := func(fields ...any) {
		l, _ := json.Marshal(fields)
		b.Write(l)
		b.WriteByte('\n')
	}
	for i := range after {
		if i >= len(before) || bytes.Equal(before[i], after[i]) {
			continue
		}
		var was, now mandateBody
		if json.Unmarshal(before[i], &was) != nil || json.Unmarshal(after[i], &now) != nil {
			continue
		}
		for j, g := range now.Grants {
			if j < len(was.Grants) && (g.Kind != was.Grants[j].Kind || g.SaidOf != was.Grants[j].SaidOf) {
				line("look", now.ID, g.Action, g.Kind, g.SaidOf)
			}
			if len(g.Opens) == 0 || (j < len(was.Grants) && len(was.Grants[j].Opens) > 0) {
				continue
			}
			for _, o := range g.Opens {
				line("opening", now.ID, g.Action, o.Class, o.Argument, o.Value)
			}
		}
	}
	id := func(i int) string {
		var c struct {
			ID string `json:"id"`
		}
		if i < len(after) {
			_ = json.Unmarshal(after[i], &c)
		}
		return c.ID
	}
	for _, i := range waited {
		line("wait", i, id(i), mandate.DefaultHoldExpiry.String())
	}
	for _, i := range guarded {
		g := mandate.KIFFGuard()
		line("guard", i, id(i), string(g.Quantity.Kind), g.Limit, string(g.Window), string(g.Origin))
	}
	sum := sha256.Sum256(b.Bytes())
	return "sha256:" + hex.EncodeToString(sum[:])
}

// openingsWant is what a submit said of the openings it read: the digest
// its body carries, and whether it must carry one (it confirms, so no one
// reads the draft again before it's in force).
type openingsWant struct {
	digest   string
	required bool
}

type openingsWantKey struct{}

func withOpeningsWant(r *http.Request, w openingsWant) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), openingsWantKey{}, w))
}

// errReadAgain is newDraft's answer when the openings KIFF fills aren't the
// ones the submit read (openingsDigest).
const errReadAgain = "read_again"

// openingsRead says whether what KIFF filled (got) is what the submit read:
// its digest equal when it carries one, and, when it must carry one,
// carried unless nothing was filled. A signed submit KIFF adds a ceiling to
// (guardAdded) must carry one, confirming or not.
func openingsRead(r *http.Request, got string, guardAdded bool) bool {
	w, ok := r.Context().Value(openingsWantKey{}).(openingsWant)
	if !ok {
		return !guardAdded
	}
	if w.digest != "" {
		return w.digest == got
	}
	return !w.required && !guardAdded || got == openingsDigest(nil, nil, nil)
}
