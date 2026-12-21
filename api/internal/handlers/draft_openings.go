package handlers

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/contract"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/tooloutcome"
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

// toolClassesRead is toolClasses, and whether they were read: false when
// the gateway's record can't be read, so a Card's words can't tell what a
// tool's write does.
func (h *MandatesHandler) toolClassesRead(r *http.Request, tenantID string) (map[string]tooloutcome.ToolClass, bool) {
	var m map[string]tooloutcome.ToolClass
	if tc, ok := h.titles.(GatewayToolClasses); ok && h.titles != nil {
		stored, err := tc.ToolClasses(r.Context(), tenantID)
		if err != nil {
			h.logger.WarnContext(r.Context(), "drafts: tool classes unreadable", slog.String("tenant", tenantID), slog.String("err", err.Error()))
			return nil, false
		}
		m = stored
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
	return h.servedObjects(tenantID, m), true
}

// servedObjects sets each money tool's Object (objectOf) where one call per
// object bounds money: on the accounts named alone, and only where the
// tool's contract declares the object's argument, so a count per it counts
// the call as the decision does.
func (h *MandatesHandler) servedObjects(tenantID string, m map[string]tooloutcome.ToolClass) map[string]tooloutcome.ToolClass {
	if !h.oncePerObjectTenants[tenantID] || len(m) == 0 {
		return m
	}
	m = maps.Clone(m)
	for name, tc := range m {
		if o := objectOf(tc); o != "" && tc.Declares[o] {
			tc.Object = o
		}
		m[name] = tc
	}
	return m
}

// objectOf is the argument tc's tool acts on one existing object by, from
// KIFF's tool data: its declared resource, when it moves money and its
// lookup reads that same argument (a refund of a charge). "" otherwise.
// The decision then counts the call by it only where the call's contract
// declares it (mandate.onceBounds reads Request.Declares).
func objectOf(tc tooloutcome.ToolClass) string {
	if tc.Class != mandate.ClassMoney || !looksUpItsObject(tc) {
		return ""
	}
	return strings.ToLower(tc.Resource)
}

// looksUpItsObject says whether tc's lookup reads the object tc names, compared in the vendor's own names: a narrowed
// read may rename its argument (planque's "id" for Stripe's "charge"), and its schema then says the vendor's name
// (x-vendor-param). The gateway always calls the lookup with the call's resource, so the names are what tells a refund
// of a charge (the lookup reads that charge) from a payout to an account whose lookup reads something else.
func looksUpItsObject(tc tooloutcome.ToolClass) bool {
	if tc.Resource == "" || tc.LookupArg == "" {
		return false
	}
	return cmp.Or(tc.ResourceVendor, tc.Resource) == cmp.Or(tc.LookupVendor, tc.LookupArg)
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
		if len(g.Opens) > 0 || !ok || tc.Conditioned || tc.Unknown || tc.Class != mandate.ClassIrreversible {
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
	// The account's Cards in force: a revision that names no policy keeps
	// its Card's own (OnExceedKeep), so only a new Card's is filled. Unread,
	// none is filled.
	// A signed draft is stored as it was signed: its policy is never filled.
	_, signed := auth.SignedWithFrom(r.Context())
	inForce, listed := map[string]bool{}, false
	if h.store == nil {
		// No store: no Card is known to be new.
	} else if ms, err := h.store.List(r.Context(), tenantID); err == nil {
		listed = true
		for _, m := range ms {
			inForce[m.ID] = true
		}
	}
	out := slices.Clone(raw)
	for i, c := range raw {
		var body mandateBody
		dec := json.NewDecoder(bytes.NewReader(c))
		dec.DisallowUnknownFields()
		if dec.Decode(&body) != nil {
			continue
		}
		opened := draftOpenings(&body, classes)
		// Only on an account named (KIFF_GUARD_ON_ACCEPT_TENANTS), never by the
		// every-account switch: a new fill reaches the accounts it's tried on alone.
		policed := h.guardOnAcceptTenants[tenantID] && listed && !signed && !inForce[body.ID] && draftPolicy(&body, tenantID, classes)
		// One per object, the same way: named accounts, new unsigned Cards.
		counted := h.guardOnAcceptTenants[tenantID] && listed && !signed && !inForce[body.ID] && draftOnePerObject(&body, classes)
		if !counted && h.guardOnAcceptTenants[tenantID] {
			// Which condition left a money Card unfilled, by name and count only, so a run says it without a read.
			if why := onePerObjectSkip(&body, classes, listed, signed, inForce[body.ID]); why != "" {
				noteFillSkip(r, fillSkip{Card: body.ID, Fill: "one_per_object", Condition: why})
				if h.logger != nil {
					h.logger.InfoContext(r.Context(), "drafts: one per object not filled", slog.String("condition", why), slog.Int("grants", len(body.Grants)))
				}
			}
		}
		if !opened && !policed && !counted {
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

// openingsDigest is what KIFF filled into before to make after: each filled
// grant's Card id, action and openings (class, argument, value), in the
// body's own order, then each Card KIFF added its safety ceiling to
// (guarded, by index), with the ceiling itself, hashed. The preview answers
// it, and a submit carries it back in its signed body
// (agentDraftBody.OpeningsDigest), so what KIFF adds to the Cards signed is
// what the owner read. Nothing filled is the digest of nothing, never absent.
//
// Each line is one JSON array, so no field can spell another line: a
// draft's argument or value may carry any byte, a newline included.
func openingsDigest(before, after []json.RawMessage, guarded []int) string {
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
			if len(g.Opens) == 0 || (j < len(was.Grants) && len(was.Grants[j].Opens) > 0) {
				continue
			}
			for _, o := range g.Opens {
				line("opening", now.ID, g.Action, o.Class, o.Argument, o.Value)
			}
		}
	}
	for i := range after {
		if i >= len(before) || bytes.Equal(before[i], after[i]) {
			continue
		}
		var was, now mandateBody
		if json.Unmarshal(before[i], &was) != nil || json.Unmarshal(after[i], &now) != nil {
			continue
		}
		if strings.TrimSpace(was.OnExceed) == "" && now.OnExceed != "" {
			line("on_exceed", now.ID, now.OnExceed)
		}
		if len(now.Aggregates) > len(was.Aggregates) {
			for _, ag := range now.Aggregates[len(was.Aggregates):] {
				b, _ := json.Marshal(ag)
				line("total", now.ID, string(b))
			}
		}
	}
	for _, i := range guarded {
		var c struct {
			ID string `json:"id"`
		}
		if i < len(after) {
			_ = json.Unmarshal(after[i], &c)
		}
		g := mandate.KIFFGuard()
		line("guard", i, c.ID, string(g.Quantity.Kind), g.Limit, string(g.Window), string(g.Origin))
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

// draftPolicy fills what happens past a new gateway Card's limits when its
// draft names none, from its tools' classes and the decided defaults, and
// reports whether it filled anything: a Card whose every grant is a plain
// read refuses past its count, as a reads Card under KIFF's count does, not
// holding a read for its owner. Any other Card is left as drafted (the
// owner's hold, the default for a new Card): a write past a figure the person
// names alone holds for them, and a pay's Card always does. A tool whose
// class isn't read, or isn't known, leaves the Card as it is, and so does a
// count of 0 (the person's "ask me each time").
func draftPolicy(body *mandateBody, tenantID string, classes map[string]tooloutcome.ToolClass) bool {
	if strings.TrimSpace(body.OnExceed) != "" || body.Domain != gatewayDomain || len(body.Grants) == 0 {
		return false
	}
	for _, g := range body.Grants {
		tc, ok := classes[g.Action]
		if !ok || tc.Class != mandate.ClassRead || len(g.Opens) > 0 || g.Purchase != nil {
			return false
		}
	}
	// A count of 0 is the person's "ask me each time": it holds every call
	// for them, so the Card keeps the owner's hold. A Card that doesn't read
	// as one is left too.
	m, err := draftMandate(*body, tenantID)
	if err != nil {
		return false
	}
	for _, g := range m.Grants {
		if m.StopsCallsOf(g.Action, nil) || m.StopsPerItemOf(g.Action) {
			return false
		}
	}
	body.OnExceed = mandate.OnExceedRefuse
	return true
}

// draftOnePerObject adds one call per object, for ever, to a new gateway
// Card whose every grant is one money tool acting on one existing object: KIFF
// classes it money, its relay names the argument it acts on by (Resource,
// from the vendor's own schema), and its lookup reads that same object
// (LookupArg): a refund of a charge. A charge refunded once is never
// refunded again on that Card, whatever Coach drafted. Every grant must be
// such a tool on the same argument: a total counts every call on its Card, so
// a read beside it would spend the refund's one. A Card that already counts
// per that argument, or holds anything else, is left as drafted. It reports
// whether it added it.
// onePerObjectSkip names why a new Card holding a money grant wasn't counted one per object: "" for a Card with no
// money grant (nothing was to be filled) or one that was. The names are conditions, never a tool's arguments.
func onePerObjectSkip(body *mandateBody, classes map[string]tooloutcome.ToolClass, listed, signed, inForce bool) string {
	money := slices.ContainsFunc(body.Grants, func(g mandateGrantBody) bool { return classes[g.Action].Class == mandate.ClassMoney })
	if body.Domain != gatewayDomain || !money {
		return ""
	}
	switch {
	case !listed:
		return "cards_unread"
	case signed:
		return "signed"
	case inForce:
		return "in_force"
	}
	per := ""
	for _, g := range body.Grants {
		tc := classes[g.Action]
		switch {
		case tc.Class != mandate.ClassMoney:
			return "another_grant_beside"
		case g.Purchase != nil:
			return "purchase"
		case tc.Resource == "":
			return "no_object"
		case tc.LookupArg == "":
			return "no_lookup"
		case !looksUpItsObject(tc):
			return "lookup_reads_another"
		case per != "" && per != tc.Resource:
			return "two_objects"
		}
		per = tc.Resource
	}
	for _, a := range body.Aggregates {
		if a.Per == per {
			return "already_counted"
		}
	}
	return ""
}

func draftOnePerObject(body *mandateBody, classes map[string]tooloutcome.ToolClass) bool {
	if body.Domain != gatewayDomain || len(body.Grants) == 0 {
		return false
	}
	per := ""
	for _, g := range body.Grants {
		tc, ok := classes[g.Action]
		if !ok || tc.Class != mandate.ClassMoney || !looksUpItsObject(tc) || g.Purchase != nil {
			return false
		}
		if per != "" && per != tc.Resource {
			return false
		}
		per = tc.Resource
	}
	for _, a := range body.Aggregates {
		if a.Per == per {
			return false
		}
	}
	body.Aggregates = append(body.Aggregates, contract.CardAggregate{Quantity: "count", Limit: 1, Window: "lifetime", Per: per, Origin: string(mandate.OriginData)})
	return true
}

// fillSkip is a fill KIFF tried on a draft's Card and left out, and why (onePerObjectSkip's condition name): served in
// the draft's answer as fills_skipped, so the agent and a run's report count it rather than read it from KIFF's log.
// Names only: the Card's id, the fill's and the condition's.
type fillSkip struct {
	Card      string `json:"card"`
	Fill      string `json:"fill"`
	Condition string `json:"condition"`
}

type fillSkipsKey struct{}

// withFillSkips gives r a place for the fills its draft's Cards skip (noteFillSkip), read back by fillSkipsOf.
func withFillSkips(r *http.Request) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), fillSkipsKey{}, new([]fillSkip)))
}

func noteFillSkip(r *http.Request, s fillSkip) {
	if p, ok := r.Context().Value(fillSkipsKey{}).(*[]fillSkip); ok {
		*p = append(*p, s)
	}
}

// fillSkipsOf is what the request's fills skipped, in the Cards' order; nil for none.
func fillSkipsOf(r *http.Request) []fillSkip {
	if p, ok := r.Context().Value(fillSkipsKey{}).(*[]fillSkip); ok && len(*p) > 0 {
		return *p
	}
	return nil
}
