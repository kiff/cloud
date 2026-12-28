package handlers

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
)

// Setup's reads go through KIFF (kiff/tafs#138, gate A). Setup reads a
// vendor's read-only tool to set a taf up (the account list, an operation's
// fields), and each read is a call like any other: KIFF decides it on a Card,
// issues a permit, keeps a receipt and a line in the Record, and planque
// sends nothing without that permit.
//
// Setup's Card for those reads is issued here, by planque's connector key,
// only on the owner's approval of the connection: planque passes the request
// the owner's device signed (planque.request.v1, or v2 inside an approval window; POST …/grants/{grant}/approve),
// and KIFF checks the signature itself, as /v1/devices/verify does. The
// connector key gains exactly this: a Card that only reads, only the tools it
// connected and marked read-only, for the agent that asked, a few reads a day,
// for SetupReadsLife.
//
//	POST /v1/me/setup-reads  {agent, grant, tools: [names], approval: {device_id, message, signature}}

// SetupReadsPerDay is how many reads a day Setup's Card for one connection
// allows, across its tools; past that a read is refused.
const SetupReadsPerDay = 50

// SetupReadsLife is how long Setup's read Card stays in force after it's
// issued. Setup reads an app to set a taf up, in that setup's first
// minutes; the Card isn't the taf's, and a setup's reads must not outlive
// it. Approving the same connection again issues the same Card again, so
// it moves the end; past it, a read is refused as no Card covers it.
const SetupReadsLife = 7 * 24 * time.Hour

// setupReadsApprovalAge is how long after the owner signed the connection's
// approval its Card may be issued: the vendor's sign-in comes in between.
const setupReadsApprovalAge = 24 * time.Hour

// SetupReadTools is what KIFF knows of the account's gateway tools: which
// only read, and which key connected each.
type SetupReadTools interface {
	GatewayToolOwners
	ReadOnlyTools(ctx context.Context, tenantID string) (map[string]bool, error)
}

// setupReads holds what the route needs; nil leaves it unregistered.
type setupReads struct {
	approvals planqueApproval
	tools     SetupReadTools
	keys      auth.APIKeyStore
	// checks are KIFF's records of a connection's approval it verified
	// inside an open window at the approve (auth.ApprovalCheck).
	checks auth.ApprovalCheckStore
}

// WithMandatesSetupReads serves POST /v1/me/setup-reads (kiff/tafs#138):
// Setup's Card for its reads, issued on the owner's approval, which devices
// and members check, of tools that tools says only read, for an agent whose
// live key in keys carries setup_reader.
func WithMandatesSetupReads(devices auth.DeviceStore, members auth.Memberships, tools SetupReadTools, keys auth.APIKeyStore) MandatesOption {
	return func(h *MandatesHandler) {
		if devices != nil && members != nil && tools != nil && keys != nil {
			h.setupReads = &setupReads{approvals: planqueApproval{devices: devices, members: members}, tools: tools, keys: keys}
		}
	}
}

// WithMandatesApprovalWindows lets the owner's approval behind Setup's read
// Card count when it was signed inside an approval window (kiff/tafs#494):
// sessions find the key that opened it, windows whether it's open. Given
// after WithMandatesSetupReads; without it, only a v1 approval counts.
func WithMandatesApprovalWindows(sessions auth.DeveloperSessionStore, windows auth.WindowStore) MandatesOption {
	return func(h *MandatesHandler) {
		if h.setupReads != nil {
			h.setupReads.approvals.sessions, h.setupReads.approvals.windows = sessions, windows
		}
	}
}

// WithMandatesApprovalPasskeys lets a window opened by a computer's own
// passkey count for Setup's read Card, for a passkey session, while that
// passkey is still registered to the device. Given after
// WithMandatesSetupReads.
func WithMandatesApprovalPasskeys(passkeys auth.PasskeyStore) MandatesOption {
	return func(h *MandatesHandler) {
		if h.setupReads != nil {
			h.setupReads.approvals.passkeys = passkeys
		}
	}
}

// WithMandatesApprovalChecks lets a connection's approval that KIFF verified
// inside an open window at the approve (/v1/devices/verify) count for
// Setup's read Card once, within auth.ApprovalCheckLife of that check, after
// the window has closed: the vendor's sign-in comes between the two, and the
// phone closes its window when it leaves the app (kiff/tafs window_required).
// Given after WithMandatesSetupReads.
func WithMandatesApprovalChecks(checks auth.ApprovalCheckStore) MandatesOption {
	return func(h *MandatesHandler) {
		if h.setupReads != nil {
			h.setupReads.checks = checks
		}
	}
}

// checkedAtApprove says whether KIFF recorded, at the approve, that it
// verified this exact approval (message and signature) of grant on tenant
// by deviceID inside an open window, within auth.ApprovalCheckLife of now and
// not used yet; and that the device and its person still may connect a
// tool now. It answers the device and member as approved does, and the
// record's id to mark used last; a reason when it doesn't count.
func (s *setupReads) checkedAtApprove(ctx context.Context, tenant, deviceID, grant, message, sig string, now time.Time) (
	auth.ApprovalDevice, membership.Member, string, string, error) {
	_, window, ok := planqueLines(message)
	if !ok || window == "" || s.checks == nil {
		return auth.ApprovalDevice{}, membership.Member{}, "", "window_required", nil
	}
	id := auth.ApprovalCheckID([]byte(message), sig)
	c, err := s.checks.Get(ctx, id)
	if errors.Is(err, auth.ErrApprovalCheckNotFound) {
		return auth.ApprovalDevice{}, membership.Member{}, "", "window_required", nil
	}
	if err != nil {
		return auth.ApprovalDevice{}, membership.Member{}, "", "", errors.New("approval_check_unavailable")
	}
	if c.Tenant != tenant || c.DeviceID != deviceID || c.Grant != grant || c.Window != window {
		return auth.ApprovalDevice{}, membership.Member{}, "", "window_required", nil
	}
	if c.UsedAt != nil {
		return auth.ApprovalDevice{}, membership.Member{}, "", "approval_used", nil
	}
	// The window's own key, still its session's: a re-link or a new
	// enrolment since ends the window, and its record with it.
	if s.approvals.windows == nil || s.approvals.sessions == nil {
		return auth.ApprovalDevice{}, membership.Member{}, "", "window_required", nil
	}
	win, err := s.approvals.windows.Get(ctx, c.Window)
	if errors.Is(err, auth.ErrWindowNotFound) {
		return auth.ApprovalDevice{}, membership.Member{}, "", "window_required", nil
	}
	if err != nil {
		return auth.ApprovalDevice{}, membership.Member{}, "", "", errors.New("window_check_unavailable")
	}
	if win.Tenant != tenant || win.DeviceID != deviceID || !windowOpenedByCurrentKey(ctx, s.approvals.sessions, s.approvals.passkeys, win, now) {
		return auth.ApprovalDevice{}, membership.Member{}, "", "window_required", nil
	}
	if now.Before(c.CheckedAt) || now.Sub(c.CheckedAt) > auth.ApprovalCheckLife {
		return auth.ApprovalDevice{}, membership.Member{}, "", "window_required", nil
	}
	// The device and its person, now: a device revoked, or a member who may
	// no longer connect a tool, since the approve doesn't count.
	d, m, reason, err := checkDevice(ctx, s.approvals.devices, s.approvals.members, tenant, deviceID, []byte(message), sig, membership.CapToolsConnect)
	if err != nil || reason != "" {
		return d, m, "", reason, err
	}
	return d, m, id, "", nil
}

// setupReadsPrefix starts every id of Setup's read Card: KIFF's own, which
// only POST /v1/me/setup-reads writes (setupReadsReserved).
const setupReadsPrefix = "setup-reads-"

// SetupReadsCardID is the id of Setup's Card for grant's reads.
func SetupReadsCardID(grant string) string { return setupReadsPrefix + grant }

// errSetupReadsReserved refuses a write of Setup's read Card by any route
// but POST /v1/me/setup-reads: its revisions are where a re-ask's approve,
// signed by the owner's approval key, is read back, so no other route may
// write one.
const errSetupReadsReserved = "setup_reads_reserved: Setup's read Card is issued only when the owner approves Setup's reads (POST /v1/me/setup-reads); no other route issues it, moves it, or changes what it grants or who holds it"

// setupReadsReserved reports whether id is one of Setup's read Cards, which
// only issueSetupReads writes: POST /v1/me/mandates, an agent draft (made,
// redrafted, restored, tried or confirmed), extra room, a move, a change
// of holders and a held call's change-card all refuse it. A held call on it
// is still approved once or refused. Revoking or archiving it, which takes
// authority away, stays the owner's.
func setupReadsReserved(id string) bool { return strings.HasPrefix(id, setupReadsPrefix) }

func (h *MandatesHandler) issueSetupReads(w http.ResponseWriter, r *http.Request) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return
	}
	if !id.IsConnector() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "connector_key_required",
			"detail": "planque's connector key asks for Setup's read Card, with the owner's signed approval"})
		return
	}
	var body struct {
		Agent string   `json:"agent"`
		Grant string   `json:"grant"`
		Tools []string `json:"tools"`
		// Reask is planque's id of a re-ask of Setup's reads on a connection
		// already signed in: the approve's signed digest binds it (with the
		// account, the connection and the tools), only a re-ask's approve
		// takes the person's kinds (setup_reads_kinds.go), and a re-ask's
		// approve, kinds or none, counts only from the approval key.
		Reask    string `json:"reask"`
		Approval struct {
			DeviceID  string `json:"device_id"`
			Message   string `json:"message"`   // the exact text the device signed
			Body      string `json:"body"`      // the approve request's body, whose SHA-256 the message names
			Signature string `json:"signature"` // base64 DER ECDSA over its SHA-256
			// Request is the approve request's own message when message is a
			// kiff.requests.v1 one, signed over it and the taf's Card.
			Request string `json:"request"`
		} `json:"approval"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10))
	dec.DisallowUnknownFields()
	if dec.Decode(&body) != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "the body is {agent, grant, tools, reask?, approval: {device_id, message, body, signature}}; the person's kinds go only in approval.body"})
		return
	}
	refuse := func(status int, msg string) {
		writeJSON(w, status, map[string]string{"error": msg})
	}
	if !validGrantID(body.Grant) {
		refuse(http.StatusBadRequest, "grant must be planque's grant id")
		return
	}
	if len(body.Tools) == 0 || len(body.Tools) > 10 {
		refuse(http.StatusBadRequest, "tools names from 1 to 10 of the grant's tools")
		return
	}
	tools := slices.Clone(body.Tools)
	slices.Sort(tools)
	if len(slices.Compact(tools)) != len(body.Tools) {
		refuse(http.StatusBadRequest, "tools names each tool once")
		return
	}

	// Only for an agent that holds no tools: one whose live key carries
	// setup_reader, never a taf's (gateway_agent).
	keys, err := h.setupReads.keys.ListActive(r.Context(), tenantID)
	if err != nil {
		refuse(http.StatusServiceUnavailable, "the agent's keys could not be read; no Card was issued")
		return
	}
	if !slices.ContainsFunc(keys, func(k auth.APIKeyRecord) bool {
		return k.AgentID == body.Agent && k.AgentID == auth.SetupAgentID && slices.Contains(k.Roles, auth.RoleSetupReader)
	}) {
		refuse(http.StatusForbidden, body.Agent+" isn't an agent that holds no tools (no live key carries "+auth.RoleSetupReader+")")
		return
	}

	// The owner's approval of this connection, checked here: the request it
	// stands for (the message, or the request a paired message names) is this
	// grant's approve or key, with this body, and the signature is the owner's.
	request, _, why := approvedRequest(body.Approval.Message, body.Approval.Request, tenantID)
	if why != "" {
		refuse(http.StatusForbidden, "the owner's approval doesn't check ("+why+"); no Card was issued")
		return
	}
	if why := approvesGrant(request, body.Approval.Body, tenantID, body.Grant, h.now()); why != "" {
		refuse(http.StatusForbidden, why)
		return
	}
	// The person's kinds, from the signed body alone, and the re-ask it binds.
	signed, picks, why := setupReadsPicks(body.Approval.Body, body.Tools)
	if why != "" {
		refuse(http.StatusBadRequest, why)
		return
	}
	if body.Reask != "" {
		if !validGrantID(body.Reask) {
			refuse(http.StatusBadRequest, "reask must be planque's id of the re-ask")
			return
		}
		if signed.Digest != setupReadsAskDigest(tenantID, body.Grant, body.Tools, body.Reask) {
			refuse(http.StatusForbidden, "the owner's approval isn't of this re-ask (its account, connection, tools or id); no Card was issued")
			return
		}
		// A re-ask is approved and sent at once, with no sign-in between:
		// its approve counts for setupReadsReaskAge, well inside the day
		// KIFF keeps its use, so it can't be used again once that's gone.
		if why := reaskFresh(request, h.now()); why != "" {
			refuse(http.StatusForbidden, why+"; no Card was issued")
			return
		}
	} else if picks != nil {
		refuse(http.StatusForbidden, "kinds go only on a re-ask's approve: a first request is approved before KIFF has its tools' classes; no Card was issued")
		return
	}
	var d auth.ApprovalDevice
	var m membership.Member
	var reason string
	if (picks != nil || body.Reask != "") && body.Approval.Request == "" {
		// A read the person says lowers the tool's class, and a re-ask's
		// approve, picks or none: only the phone's approval key, behind its
		// fingerprint or face, signs it, in a planque.request.v1. The
		// device's signing key never does, nor a tap inside an approval
		// window, open or not. (A paired message is the approval key's
		// already.)
		refusal := errKindCriticalKey
		if picks == nil {
			refusal = errReaskCriticalKey
		}
		if _, window, _ := planqueLines(request); window != "" {
			refuse(http.StatusForbidden, refusal+"; no Card was issued")
			return
		}
		d, m, reason, err = h.setupReads.approvals.checkApprovalKey(r.Context(), tenantID, body.Approval.DeviceID,
			[]byte(body.Approval.Message), body.Approval.Signature, membership.CapToolsConnect, h.now())
		if err == nil && reason == "approval_key_required" {
			refuse(http.StatusForbidden, refusal+"; no Card was issued")
			return
		}
	} else {
		_, d, m, reason, err = h.setupReads.approvals.approved(r.Context(), tenantID,
			body.Approval.DeviceID, body.Approval.Message, body.Approval.Request, body.Approval.Signature, membership.CapToolsConnect, h.now())
	}
	// A connection's approval signed inside a window that has closed since:
	// KIFF's own record of verifying it inside that window at the approve,
	// once, within auth.ApprovalCheckLife (checkedAtApprove). Only the
	// connection's own approval, never a paired one, and never a re-ask's.
	checked := ""
	if err == nil && reason == "window_required" && body.Approval.Request == "" && body.Reask == "" {
		d, m, checked, reason, err = h.setupReads.checkedAtApprove(r.Context(), tenantID, body.Approval.DeviceID, body.Grant,
			body.Approval.Message, body.Approval.Signature, h.now())
	}
	if err != nil {
		refuse(http.StatusServiceUnavailable, "the owner's approval could not be checked; no Card was issued")
		return
	}
	if reason != "" {
		refuse(http.StatusForbidden, "the owner's approval doesn't check ("+reason+"); no Card was issued")
		return
	}

	// Only tools this connector connected, each marked read-only.
	owners, err := h.setupReads.tools.ToolOwners(r.Context(), tenantID)
	if err != nil {
		refuse(http.StatusServiceUnavailable, "who connected the tools could not be read; no Card was issued")
		return
	}
	readOnly, err := h.setupReads.tools.ReadOnlyTools(r.Context(), tenantID)
	if err != nil {
		refuse(http.StatusServiceUnavailable, "which tools only read could not be read; no Card was issued")
		return
	}
	for _, t := range tools {
		owner, connected := owners[t]
		if !connected || owner != id.APIKeyID() {
			refuse(http.StatusForbidden, t+" isn't a tool this connector connected")
			return
		}
		if !readOnly[t] {
			refuse(http.StatusForbidden, t+" isn't marked read-only, so Setup can't read it")
			return
		}
	}

	card := setupReadsCard(body.Grant, body.Agent, tools)
	until := h.now().Add(SetupReadsLife).UTC()
	card.ValidUntil = &until
	mc, status, msg := h.prepareCard(r, tenantID, card)
	if status != 0 {
		refuse(status, msg)
		return
	}
	// The picks, written as each grant's kind from the person, and held to
	// what the tool is (a stored tool KIFF doesn't know, its app's read-only
	// mark), its floor, and the lines the person read, worked out now from
	// the stored classes.
	if picks != nil {
		cards := []mandate.Mandate{mc}
		if why := picks.applyTo(cards, nil); why != "" {
			refuse(http.StatusBadRequest, why)
			return
		}
		mc = cards[0]
		classes, read := h.toolClassesRead(r, tenantID)
		if !read {
			refuse(http.StatusServiceUnavailable, "KIFF couldn't read what these tools do, so the kinds can't be checked; no Card was issued")
			return
		}
		if why := setupReadsPickRefusal(mc, classes); why != "" {
			refuse(http.StatusBadRequest, why)
			return
		}
		if status, msg := h.kindFloorRefusal(r, tenantID, mc); status != 0 {
			refuse(status, msg)
			return
		}
		if status, msg := h.kindsSaidRefusal(r, tenantID, mc, picks.said[mc.ID]); status != 0 {
			refuse(status, msg)
			return
		}
		setupReadsOpenPicked(&mc)
	}
	// A re-ask's approval counts once: recorded now, used last. The same
	// signed approve can't issue a fresh Card again.
	if body.Reask != "" {
		if h.setupReads.checks == nil {
			refuse(http.StatusServiceUnavailable, "KIFF can't record that this approval was used, so it isn't taken; no Card was issued")
			return
		}
		checked = auth.ApprovalCheckID([]byte(body.Approval.Message), body.Approval.Signature)
		if err := h.setupReads.checks.Record(r.Context(), auth.ApprovalCheck{ID: checked, Tenant: tenantID, DeviceID: body.Approval.DeviceID,
			Grant: body.Grant, CheckedAt: h.now()}); err != nil {
			refuse(http.StatusServiceUnavailable, "the owner's approval could not be checked; no Card was issued")
			return
		}
	}
	// The record counts once, marked last, after every other check: of two
	// parallel uses, one issues the Card and the other is refused.
	if checked != "" {
		used, err := h.setupReads.checks.Use(r.Context(), checked, h.now())
		if err != nil {
			refuse(http.StatusServiceUnavailable, "the owner's approval could not be checked; no Card was issued")
			return
		}
		if !used {
			refuse(http.StatusForbidden, "the owner's approval doesn't check (approval_used); no Card was issued")
			return
		}
	}
	who := d.Name
	if who == "" {
		who = d.ID
	}
	by := "planque, on the approval of " + m.Subject + " on " + who
	// A re-ask's revision says which re-ask it answered, by the digest the
	// approval key signed: the statement shows it, so a reader can tell it
	// from any other revision of this Card.
	if body.Reask != "" {
		mc.Reask = signed.Digest
	}
	if err := h.store.Issue(r.Context(), mc, by); err != nil {
		h.logger.ErrorContext(r.Context(), "setup reads: issue failed", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		refuse(http.StatusInternalServerError, "Setup's read Card could not be issued")
		return
	}
	h.ensureHolders(r, tenantID, mc.HolderList(), by)
	writeJSON(w, http.StatusCreated, mandateView(mc, h.now()))
}

// approvesGrant says why message isn't the owner's approval of grant on
// tenant, with body the request's body, signed within setupReadsApprovalAge
// of now, or "". It is planque's signed request (kiff/planque
// internal/device.Message): its kind, planque's base URL, the account, the
// method, the path, the body's SHA-256 and when, and in v2 the approval
// window's id (planqueApproval checks the window). The body names the digest
// of the grant's tools, so the signature covers which tools Setup reads.
func approvesGrant(message, body, tenant, grant string, now time.Time) string {
	lines, _, ok := planqueLines(message)
	if !ok {
		return "the approval isn't a request planque had the owner sign"
	}
	// The connection's approve, or a key app's key given with its approval.
	path := "/v1/accounts/" + tenant + "/grants/" + grant
	if lines[2] != tenant || lines[3] != http.MethodPost || (lines[4] != path+"/approve" && lines[4] != path+"/key") {
		return "the approval is for another account, connection or step"
	}
	sum := sha256.Sum256([]byte(body))
	if lines[5] != hex.EncodeToString(sum[:]) {
		return "the approval's body isn't the one the owner signed"
	}
	at, err := time.Parse(time.RFC3339, lines[6])
	if err != nil || now.Sub(at) > setupReadsApprovalAge || at.Sub(now) > 5*time.Minute {
		return "the approval was signed more than a day ago, or in the future"
	}
	return ""
}

// validGrantID is planque's grant id: letters, digits, _ and -, at most 64.
func validGrantID(g string) bool {
	if g == "" || len(g) > 64 {
		return false
	}
	for _, r := range g {
		if !(r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '_' || r == '-') {
			return false
		}
	}
	return true
}
