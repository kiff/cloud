package handlers

import (
	"cmp"
	"context"
	"errors"
	"maps"
	"net/http"
	"slices"
	"strings"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/cardlines"
	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
	"github.com/kiff/cloud/contract"
)

// One job, one yes: a draft names the sign-ins its approval also connects, and its version holds them, so the one
// signature that issues the taf's Cards is over them too. KIFF never connects them and never says they may be: it keeps
// the confirm as signed, and planque reads it (draftApproval) and checks the signature, the version and each connection
// itself.

// errConnectsNewTaf refuses connections on a draft that revises the Cards of a taf at work: it can be tried before it's
// confirmed, and a trial connects nothing.
const errConnectsNewTaf = "connections_new_taf_only"

// errConnectsUnworded refuses connections on a draft KIFF has no lines for: its person would sign what they can't read.
const errConnectsUnworded = "KIFF can't say yet what these connections and Cards do, so nobody could read what they'd approve: " +
	"the account's tools can't be read, or one of them isn't known to KIFF. Submit it again once each connection's tools are declared"

// connectsRefusal is why a draft of plan can't name cs, or 0. worded: KIFF has lines for its Cards.
func connectsRefusal(cs []agentdrafts.Connect, plan draftPlan, worded bool) (int, string) {
	if len(cs) == 0 {
		return 0, ""
	}
	if plan.revision {
		return http.StatusConflict, errConnectsNewTaf
	}
	if err := agentdrafts.CheckConnects(cs, actionsOf(plan.cards)); err != nil {
		return http.StatusBadRequest, err.Error()
	}
	if !worded {
		return http.StatusConflict, errConnectsUnworded
	}
	return 0, ""
}

// connectsUnread says whether d still waits for a yes that would connect an app, and v, as its person is served it, hasn't a
// line for each connection. What was worded when it was made may not be when it's read or answered: such a draft is never
// served to be approved, nor confirmed.
func (h *MandatesHandler) connectsUnread(d agentdrafts.D, v map[string]any) bool {
	if len(d.Connects) == 0 || !h.waitsForYes(d) {
		return false
	}
	lines, _ := v["category_lines"].([]map[string]any)
	said := 0
	for _, l := range lines {
		if l["category"] == connectionCategory {
			said++
		}
	}
	return said != len(d.Connects)
}

// waitsForYes says whether d can still be approved. Once it's answered or has run out, it's a record, and it's read as one.
func (h *MandatesHandler) waitsForYes(d agentdrafts.D) bool {
	return (d.Status == agentdrafts.Draft || d.Status == agentdrafts.Trying) && h.now().Before(d.ExpiresAt)
}

// connectionCategory is the category of a line that says what a yes connects.
const connectionCategory = "connection"

// connectionLines are the lines for the connections a draft's approval makes, one for each; nil when KIFF can't word one of
// them. They're drawn from cs, which the draft's version holds, so what's read is what's signed. The app is the one KIFF
// holds for those tools (appOf); classes are the account's tools'. A line says the app and its account alone where the
// Cards' own lines (card) speak for each of its tools, since each then stands by its name where its calls go (withTools).
// Where they don't speak for one, as on a draft from before a line kept its tools, the line names them itself.
func connectionLines(cs []agentdrafts.Connect, card []cardlines.Line, titles map[string]string, classes map[string]tooloutcome.ToolClass, w *words.Words) []map[string]any {
	out := make([]map[string]any, 0, len(cs))
	spoken := groupOfEach(card)
	for _, c := range cs {
		names := []string{}
		for _, name := range toolNames(c.Tools, card, titles, classes, w) {
			if !slices.Contains(names, name) { // two of one kind are said once
				names = append(names, name)
			}
		}
		app, what, who := appOf(c.Tools, classes), strings.TrimSpace(c.App), strings.TrimSpace(c.Account)
		sites := app == "" && who == "" && !slices.ContainsFunc(c.Tools, func(tool string) bool { return !cardlines.Browser(tool) })
		alone := !slices.ContainsFunc(c.Tools, func(tool string) bool { return spoken[strings.ToLower(tool)] == "" })
		line := ""
		switch {
		case sites && alone:
			line = w.ConnectsSitesAlone(what)
		case sites:
			line = w.ConnectsSites(what, strings.Join(names, w.ListSep))
		case alone:
			line = w.ConnectsAlone(app, what, who)
		default:
			line = w.Connects(app, what, who, strings.Join(names, w.ListSep))
		}
		if line == "" {
			return nil
		}
		out = append(out, map[string]any{"group": cardlines.GoesAhead, "category": connectionCategory, "words": line})
	}
	return out
}

// toolNames are the names tools are read by on a card, one for each, in their order. One with no title is said by its kind,
// as the Cards' own lines (card) have it: its name at its vendor tells its person nothing. A title is the app's own words, so
// a tool that does more than look has KIFF's kind beside it (withKind). Two titled alike are told apart as those lines do.
func toolNames(tools []string, card []cardlines.Line, titles map[string]string, classes map[string]tooloutcome.ToolClass, w *words.Words) []string {
	names, alike := make([]string, len(tools)), map[string]int{}
	for i, tool := range tools {
		names[i] = titleOf(tool, titles)
		alike[strings.ToLower(names[i])]++
	}
	for i, tool := range tools {
		if names[i] == "" {
			names[i] = cmp.Or(kindSaid(tool, appOf(tools[i:i+1], classes), card, w), cardwords.ToolWords(tool))
			continue
		}
		if alike[strings.ToLower(names[i])] > 1 {
			names[i] += " · " + cardwords.ToolWords(tool)
		}
		names[i] = withKind(names[i], tool, card, w)
	}
	return names
}

// titleOf is tool's title as a line shows it, or "" where it has none. A tool is the same one in capitals or not: titles
// are kept by its name as its vendor writes it. A draft keeps an untitled tool by its own name in words, which is no title.
func titleOf(tool string, titles map[string]string) string {
	title := titles[tool]
	if title == "" {
		for name, t := range titles {
			if strings.EqualFold(name, tool) && t != "" && (title == "" || t < title) {
				title = t
			}
		}
	}
	if title == "" || title == toolSlugNamed(tool) {
		return ""
	}
	return cardwords.Name(tool, title)
}

// kindSaid is what tool does by the Cards' own lines, in the app it's of, or "" where they can't say.
func kindSaid(tool, app string, card []cardlines.Line, w *words.Words) string {
	var apps []string
	if app != "" {
		apps = []string{app}
	}
	for _, l := range card {
		if slices.Contains(l.Actions, strings.ToLower(tool)) {
			return cardwords.Kind(l.Category, l.Act, []string{tool}, apps, w)
		}
	}
	return ""
}

// withKind is a tool's title with what KIFF says it does beside it, each kind once, where the Cards' own lines have it do
// more than look: "Tidy up (Delete something)". One that only looks is its title alone. That a few of a tool's calls would let
// data leave isn't what the tool does, and has a line of its own: it stands here only of a tool with no other calls.
func withKind(title, tool string, card []cardlines.Line, w *words.Words) string {
	var kinds []string
	of := func(l cardlines.Line) bool { return slices.Contains(l.Actions, strings.ToLower(tool)) }
	more := slices.ContainsFunc(card, func(l cardlines.Line) bool { return of(l) && l.Category != cardlines.DataOut })
	for _, l := range card {
		if l.Category == "read" || l.Category == "search" || !of(l) || more && l.Category == cardlines.DataOut {
			continue
		}
		if kind := cardwords.Kind(l.Category, l.Act, []string{tool}, nil, w); kind != "" && !slices.Contains(kinds, kind) {
			kinds = append(kinds, kind)
		}
	}
	if len(kinds) == 0 {
		return title
	}
	return title + " (" + strings.Join(kinds, w.ListSep) + ")"
}

// appOf is the app KIFF holds for tools, by its name for people, or "" where it holds none for one of them, or two.
func appOf(tools []string, classes map[string]tooloutcome.ToolClass) string {
	app := ""
	for i, tool := range tools {
		tc, _ := toolClassOf(classes, tool)
		if i > 0 && tc.AppName != app {
			return ""
		}
		app = tc.AppName
	}
	return app
}

// connectsKey carries a submit's connections to newDraft.
type connectsKey struct{}

func withConnects(r *http.Request, cs []agentdrafts.Connect) *http.Request {
	if len(cs) == 0 {
		return r
	}
	return r.WithContext(context.WithValue(r.Context(), connectsKey{}, cs))
}

// withSites is classes with the sites that cs name, for the page tools they connect: a connection that the same yes makes has no
// signed profile yet, and its sites are what that yes says.
func withSites(classes map[string]tooloutcome.ToolClass, cs []agentdrafts.Connect) map[string]tooloutcome.ToolClass {
	out := classes
	for _, c := range cs {
		for _, tool := range c.Tools {
			tc, known := out[tool]
			if !known || !contract.PageTool(tool) || len(tc.Sites) > 0 {
				continue
			}
			if tc.Sites = contract.SitesNamed(c.App); len(tc.Sites) > 0 {
				out = maps.Clone(out)
				out[tool] = tc
			}
		}
	}
	return out
}

func connectsFrom(r *http.Request) []agentdrafts.Connect {
	cs, _ := r.Context().Value(connectsKey{}).([]agentdrafts.Connect)
	return cs
}

// actionsOf are the actions the Cards grant.
func actionsOf(cards []mandate.Mandate) []string {
	var out []string
	for _, m := range cards {
		for _, g := range m.Grants {
			out = append(out, g.Action)
		}
	}
	return out
}

// signConnects keeps the confirm as signed when the draft names connections, or says why it can't be confirmed so. A
// draft that names none is confirmed as it always was. Only the approval key's signature over this one request counts,
// since that's what planque can check: never a tap in a window, a passkey's assertion or a session with no device.
func (h *MandatesHandler) signConnects(r *http.Request, id auth.Identity, draftID, version, as string, body []byte, picks *kindPicks) (int, map[string]string) {
	if !mayConfirm(id) {
		return 0, nil // refused by the confirm itself
	}
	d, err := h.drafts.Get(r.Context(), id.Tenant, draftID)
	if err != nil {
		return draftStatus(err), draftError(draftMessage(err))
	}
	if len(d.Connects) == 0 {
		return 0, nil
	}
	if as != "" {
		return http.StatusBadRequest, draftError("a draft that connects an app is confirmed, never tried: a trial connects nothing")
	}
	look := withAccountRead(withoutAccountRead(r)) // drawn from one reading of the account; the confirm begins its own
	if v, _ := h.draftViewPicked(look, id.Tenant, d, nil, h.toolTitles(look, id.Tenant), picks); h.connectsUnread(d, v) {
		return http.StatusConflict, draftError(errConnectsUnworded)
	}
	with, _ := auth.SignedWithFrom(r.Context())
	at, sig, alone := auth.SignatureAlone(r.Header.Get(auth.DeviceSignatureHeader))
	if !with.Critical() || with.Passkey != nil || !alone || id.DeviceID == "" {
		return http.StatusForbidden, map[string]string{"error": "critical_key_required",
			"message": "this connects " + appsOf(d.Connects) + " as well: approve it on your phone, with its fingerprint or face"}
	}
	yes := agentdrafts.Approval{DeviceID: id.DeviceID, Method: r.Method, URI: r.URL.RequestURI(), Body: string(body), SignedAt: at, Signature: sig}
	// Kept only if it's the message planque may have checked (DeviceVerifyHandler.verify): a query on the address would issue the Cards
	// and connect nothing.
	if !draftConfirmMessage(string(auth.RequestMessage(id.Tenant, yes.Method, yes.URI, body, yes.SignedAt)), id.Tenant) {
		return http.StatusBadRequest, draftError("a draft that connects an app is confirmed at its own address, with nothing after it")
	}
	err = h.drafts.Sign(r.Context(), id.Tenant, draftID, version, yes, h.now())
	if err != nil {
		return draftStatus(err), draftError(draftMessage(err))
	}
	return 0, nil
}

// appsOf are the connections' apps, as a sentence names them.
func appsOf(cs []agentdrafts.Connect) string {
	out := ""
	for i, c := range cs {
		switch {
		case i == 0:
		case i == len(cs)-1:
			out += " and "
		default:
			out += ", "
		}
		out += c.App
	}
	return out
}

// draftApproval serves GET /v1/me/agent-drafts/{id}/approval to planque's connector key alone: the approval of a
// confirmed draft that names connections, as its person signed it. 404 for any other draft, whatever it is.
func (h *MandatesHandler) draftApproval(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	if !id.IsConnector() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "connector_key_required",
			"detail": "a service's connector key reads the approval it acts on"})
		return
	}
	d, err := h.drafts.Get(r.Context(), tenantID, r.PathValue("id"))
	if err == nil && !d.Connecting() {
		err = agentdrafts.ErrNotFound
	}
	if err != nil {
		writeDraftError(w, err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"draft": d.ID, "agent_id": d.AgentID, "version": d.Version, "inner_version": d.Inner, "confirmed_at": d.ConfirmedAt,
		"connections": d.Connects, "approval": d.Approval})
}

// draftConfirmMessage reports whether message is tenantID's own confirm of a draft, signed on its own.
func draftConfirmMessage(message, tenantID string) bool {
	lines := strings.Split(message, "\n")
	if len(lines) != 6 || lines[0] != "kiff.request.v1" || lines[1] != tenantID || lines[2] != http.MethodPost {
		return false
	}
	draft, ok := strings.CutPrefix(lines[3], "/v1/me/agent-drafts/")
	draft, confirm := strings.CutSuffix(draft, "/confirm")
	return ok && confirm && draft != "" && !strings.ContainsAny(draft, "/?#%")
}

// draftApproves reads the draft whose confirm message is, and says why it isn't the approval of that profile for the
// connection grant, or "". KIFF took that confirm itself and kept it: it's compared with that, whole, and the device
// that signed and its person are checked as they are now, as for any other approval of a profile.
func (h *ProfilesHandler) draftApproves(ctx context.Context, tenantID, device, message, body, sig, grant, profileSHA256 string) (agentdrafts.D, string, error) {
	lines := strings.Split(message, "\n")
	if h.drafts == nil {
		return agentdrafts.D{}, "not_an_approval", nil
	}
	draftID := strings.TrimSuffix(strings.TrimPrefix(lines[3], "/v1/me/agent-drafts/"), "/confirm")
	d, err := h.drafts.Get(ctx, tenantID, draftID)
	if errors.Is(err, agentdrafts.ErrNotFound) {
		return agentdrafts.D{}, "not_an_approval", nil
	}
	if err != nil {
		return agentdrafts.D{}, "", err
	}
	given := agentdrafts.Approval{DeviceID: device, Method: lines[2], URI: lines[3], Body: body, SignedAt: lines[5], Signature: sig}
	if !d.Approved(given, h.clock()) || message != string(auth.RequestMessage(tenantID, given.Method, given.URI, []byte(body), given.SignedAt)) {
		return agentdrafts.D{}, "not_an_approval", nil
	}
	if !slices.ContainsFunc(d.Connects, func(c agentdrafts.Connect) bool {
		return c.Grant == grant && c.Profile != "" && c.Profile == profileSHA256
	}) {
		return agentdrafts.D{}, "profile_not_approved", nil
	}
	_, _, why, err := h.approvals.checkApprovalKey(ctx, tenantID, device, []byte(message), sig, membership.CapToolsConnect, h.clock())
	return d, why, err
}
