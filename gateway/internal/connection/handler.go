package connection

import (
	"bytes"
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/kiff/cloud/contract"

	"github.com/kiff/cloud/gateway/internal/egress"
	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
	"github.com/kiff/cloud/gateway/internal/secret"
)

// API is the part of apps/api the connection routes use, always with the
// caller's own key.
type API interface {
	Me(ctx context.Context, key string) (kiffapi.Me, error)
	ApplyDomain(ctx context.Context, key, domain, yaml string) error
	SetPermitTargets(ctx context.Context, key string, ts []kiffapi.PermitTarget) error
	// DeviceSigned confirms that the caller's phone signed this request
	// (kiff/tafs#206): a phone's session connects the control server only so.
	DeviceSigned(ctx context.Context, key, method, uri, bodySHA256 string, approval kiffapi.DeviceApproval) (string, error)
	// CheckProfileApproval says whether the owner's signed approval covers
	// a profile and KIFF's words for it (connection profiles: the owner's approval).
	CheckProfileApproval(ctx context.Context, key string, profile, approval json.RawMessage) (kiffapi.ProfileApproval, error)
	// PreviewDraft words an agent draft against a contract a batch would
	// apply, storing nothing (batch preview).
	PreviewDraft(ctx context.Context, key string, draft json.RawMessage, contract string, titles map[string]string, classes map[string]kiffapi.ToolClass) (int, []byte, error)
	// CoachGrant asks apps/api to grant exactly this contract and these
	// permit targets for the caller's session, which it does only when they
	// add or replace Coach's listed tools and change nothing else.
	CoachGrant(ctx context.Context, key, contract string, targets []kiffapi.PermitTarget) (string, kiffapi.CoachGrantBefore, error)
	// CoachGiven are the tools a job's signed yes gave Coach, not connected yet.
	CoachGiven(ctx context.Context, key string) ([]string, error)
	// CoachCards issues their Cards, and answers their ids.
	CoachCards(ctx context.Context, key string) ([]string, error)
}

// Lister lists a remote server's tools.
type Lister interface {
	ListTools(ctx context.Context, url, bearer string) ([]mcp.RemoteTool, error)
}

// Handler serves /v1/connections for account owners.
type Handler struct {
	Store  *Store
	API    API
	Remote Lister
	Policy egress.Policy
	Logger *slog.Logger
	// RelayURLs are the vendor relays this KIFF runs beside (planque,
	// KIFF_PLANQUE_URLS): a tool on their host is a vendor's, never the
	// account's control server, whichever is connected first.
	RelayURLs []string
	// CoachURL is where Coach's own tools are (KIFF_COACH_URL), for an account that has none yet: a job's signed yes connects
	// them there and nowhere else. "" connects none that way.
	CoachURL string
	// ControlTransport is the secret the gateway's client sends the
	// account's control server (gateway.ControlTransportHeader). A listing
	// that echoes it, in its error or its tools, is redacted like the
	// connection's own credential (listTools).
	ControlTransport string
	// ClassLog logs, for each tool connected, where KIFF's own class differs
	// from the read_only its connector sent (K4 step 1, KIFF_CLASS_LOG=on):
	// the tool, its app and both values, never anything from a call.
	ClassLog bool
	// RecordClasses writes an account's tool class records after a relay's
	// change (nil: gateway.PostgresCatalog's RecordTenantClasses on the
	// store's pool). Set apart so a test can make it fail.
	RecordClasses func(ctx context.Context, tenantID string) error
}

// Register mounts the routes.
func (h *Handler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/connections", h.authRead(h.list))
	mux.HandleFunc("POST /v1/connections", h.authAs(h.create, mayCreate))
	mux.HandleFunc("POST /v1/connections/batch", h.authAs(h.createBatch, mayCreate))
	mux.HandleFunc("POST /v1/connections/batch/preview", h.authAs(h.previewBatch, mayCreate))
	mux.HandleFunc("POST /v1/connections/coach", h.authAs(h.connectCoach, mayCreate))
	mux.HandleFunc("POST /v1/connections/discover", h.auth(h.discover))
	mux.HandleFunc("POST /v1/connections/{name}/test", h.auth(h.test))
	mux.HandleFunc("PUT /v1/connections/{name}/credential", h.auth(notConnector(h.setCredential)))
	mux.HandleFunc("PUT /v1/connections/{name}/mode", h.auth(notConnector(h.setMode)))
	mux.HandleFunc("PUT /v1/connections/{name}/settings", h.auth(notConnector(h.setSettings)))
	mux.HandleFunc("DELETE /v1/connections/{name}", h.auth(h.remove))
	mux.HandleFunc("PATCH /v1/connections/{name}", h.auth(h.patchRelay))
	mux.HandleFunc("POST /v1/profiles", h.auth(h.applyProfile))
	mux.HandleFunc("POST /v1/connections/{name}/resume", h.auth(notConnector(h.resume)))
}

type caller struct {
	key string
	me  kiffapi.Me
}

// notConnector refuses a connector key. It connects tools
// and removes the ones it connected; it never re-points, re-keys or
// re-configures a tool, so a leaked one can't take over the owner's.
func notConnector(next func(http.ResponseWriter, *http.Request, caller)) func(http.ResponseWriter, *http.Request, caller) {
	return func(w http.ResponseWriter, r *http.Request, c caller) {
		if c.me.IsConnector() {
			writeErr(w, http.StatusForbidden, connectorOwnOnly)
			return
		}
		next(w, r, c)
	}
}

const connectorOwnOnly = "a connector key connects tools and tests or removes only the ones it connected; change a tool in KIFF"

// mayTouch reports whether c may test or remove conn: anyone who manages the
// account's tools, and a connector key only for a tool it connected.
func mayTouch(c caller, conn Connection) bool {
	return !c.me.IsConnector() || (c.me.CredentialID != "" && conn.CreatedBy == c.me.CredentialID)
}

func (h *Handler) auth(next func(http.ResponseWriter, *http.Request, caller)) http.HandlerFunc {
	return h.authAs(next, kiffapi.Me.CanManage)
}

// mayCreate admits whoever manages the account's tools and, for one request
// only, a phone's session of a person who may connect tools: create then
// takes from it nothing but the account's control server, with the phone's
// signature over that exact request (kiff/tafs#206).
func mayCreate(me kiffapi.Me) bool {
	return me.CanManage() || (me.DeviceSession && me.AgentID == "" && slices.Contains(me.Capabilities, "tools.connect"))
}

// authRead admits a phone's session too, to list the tools: it
// may read the account's connections, never change them.
func (h *Handler) authRead(next func(http.ResponseWriter, *http.Request, caller)) http.HandlerFunc {
	return h.authAs(next, kiffapi.Me.CanRead)
}

func (h *Handler) authAs(next func(http.ResponseWriter, *http.Request, caller), allowed func(kiffapi.Me) bool) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		key, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
		if !ok || strings.TrimSpace(key) == "" {
			writeErr(w, http.StatusUnauthorized, "a KIFF key or session is required")
			return
		}
		// A person on several accounts names one; the header is
		// forwarded on every call this request makes to apps/api.
		r = r.WithContext(kiffapi.WithTenant(r.Context(), strings.TrimSpace(r.Header.Get(kiffapi.TenantHeader))))
		me, err := h.API.Me(r.Context(), strings.TrimSpace(key))
		if err != nil {
			writeErr(w, http.StatusUnauthorized, "the key was not accepted")
			return
		}
		if !allowed(me) {
			msg := "connecting tools requires an admin or editor on the account; an agent's key cannot change its own tools"
			if me.DeviceSession {
				msg = "a phone's session can list the tools but not change them; connect tools in KIFF"
			}
			writeErr(w, http.StatusForbidden, msg)
			return
		}
		next(w, r, caller{key: strings.TrimSpace(key), me: me})
	}
}

func (h *Handler) list(w http.ResponseWriter, r *http.Request, c caller) {
	conns, err := h.Store.List(r.Context(), c.me.TenantID)
	if err != nil {
		h.fail(w, r, "list", err)
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"connections": conns})
}

// createRequest is the body of POST /v1/connections, as a connector sends it
// (contract.Registration: the one type both sides use).
type createRequest = contract.Registration

// The contract's names this package uses where a local name would hide the package.
const (
	maxCredential   = contract.MaxCredential
	pathsSealedOnly = contract.PathsSealedOnly
	lookupNotVerify = contract.LookupNotVerify
)

var checkResourceArg = contract.CheckResourceArg

// createdBy is the key a connection is filed under: a connector key's own,
// "" for a person, a phone's session included.
func createdBy(me kiffapi.Me) string {
	if me.DeviceSession {
		return ""
	}
	return me.CredentialID
}

// sameHost reports whether two URLs name the same host and port.
func sameHost(a, b string) bool {
	ua, errA := url.Parse(a)
	ub, errB := url.Parse(b)
	return errA == nil && errB == nil && ua.Host != "" && strings.EqualFold(ua.Host, ub.Host)
}

// probeLimit bounds the probes of a phone's control-server connection, which
// must save within its device grant's minute.
const probeLimit = 15 * time.Second

// relaySaysAlone refuses, from anybody but a connector key, what lowers a tool's class on its relay's word: where its calls go,
// what is set in them, whose arguments they are, and that they make a draft. Whoever points a tool at the relay's address isn't the relay.
const relaySaysAlone = "calls, vendor_pins, vendor_args, no_sign_in and draft_fixed are the relay's to say, with its own connector key: leave them out"

// controlRefused is why a connection can't be the account's control server.
const controlRefused = "control is only for the account's own server: verify mode, connected by a person, not a connector key"

func decode(w http.ResponseWriter, r *http.Request, v any) bool {
	dec := json.NewDecoder(io.LimitReader(r.Body, 64<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(v); err != nil {
		writeErr(w, http.StatusBadRequest, "the request body must be a JSON object with the documented fields")
		return false
	}
	return true
}

func (h *Handler) create(w http.ResponseWriter, r *http.Request, c caller) {
	// A phone's session: the body is read whole, to check the phone signed it.
	var signedBody []byte
	if c.me.DeviceSession {
		b, err := io.ReadAll(io.LimitReader(r.Body, 64<<10+1))
		if err != nil || len(b) > 64<<10 {
			writeErr(w, http.StatusBadRequest, "the request body must be a JSON object with the documented fields")
			return
		}
		signedBody = b
		r.Body = io.NopCloser(bytes.NewReader(b))
	}
	var req createRequest
	if !decode(w, r, &req) {
		return
	}
	if c.me.DeviceSession {
		// Only the account's control server, and only signed on the phone:
		// the owner's act behind Face ID, never the session alone.
		if !req.Control {
			writeErr(w, http.StatusForbidden, "a phone's session can list the tools but not change them; connect tools in KIFF")
			return
		}
		sum := sha256.Sum256(signedBody)
		grant, err := h.API.DeviceSigned(r.Context(), c.key, r.Method, r.URL.RequestURI(), hex.EncodeToString(sum[:]), kiffapi.DeviceApprovalFrom(r.Header))
		switch {
		case errors.Is(err, kiffapi.ErrUnavailable):
			writeErr(w, http.StatusServiceUnavailable, "KIFF couldn't check the device's approval; approve it again and retry")
			return
		case errors.Is(err, kiffapi.ErrAskCancelled):
			writeErr(w, http.StatusConflict, "the computer cancelled this ask: nothing was connected")
			return
		case errors.Is(err, kiffapi.ErrReplayed):
			writeErr(w, http.StatusConflict, "this approval was already used; approve the request again")
			return
		case err != nil:
			writeErr(w, http.StatusForbidden, "from a phone or computer, connecting the account's control server needs the device's approval over this request ("+kiffapi.DeviceSignatureHeader+" or "+kiffapi.PasskeyAssertionHeader+")")
			return
		}
		// The contract and permit targets are then saved with the phone's
		// session and this grant, each once (apps/api admits nothing else).
		r = r.WithContext(kiffapi.WithDeviceGrant(r.Context(), grant))
	}
	// A phone's grant lasts a minute from its signature: the server's probes
	// get at most probeLimit of it, so the save comes before it ends.
	probeCtx := r.Context()
	if c.me.DeviceSession {
		var cancel context.CancelFunc
		probeCtx, cancel = context.WithTimeout(r.Context(), probeLimit)
		defer cancel()
	}
	conn, status, msg := h.prepare(r.Context(), probeCtx, c, &req)
	if status != 0 {
		if status == http.StatusInternalServerError {
			h.fail(w, r, "create", errors.New(msg))
			return
		}
		writeErr(w, status, msg)
		return
	}
	u, _ := url.Parse(conn.URL)
	err := h.Store.Change(r.Context(), c.me.TenantID,
		func(tx *Tx) error { return tx.Insert(r.Context(), conn, req.Credential) },
		h.applier(r.Context(), c))
	if errors.Is(err, ErrExists) {
		writeErr(w, http.StatusConflict, "a tool named "+req.Name+" is already connected; remove it first, or choose another name")
		return
	}
	var ce contractError
	if errors.As(err, &ce) {
		h.contractFailed(w, r, http.StatusUnprocessableEntity, "KIFF could not update the account's tool contract, so the tool was not connected", ce)
		return
	}
	if err != nil {
		h.fail(w, r, "create", err)
		return
	}
	h.log(r, "tool connected", c, req.Name, slog.String("host", u.Host))
	h.logClass(r, c, conn)
	saved, _ := h.Store.Get(r.Context(), c.me.TenantID, req.Name)
	writeJSON(w, http.StatusCreated, saved)
}

// prepare checks one connection as create would make it, probing its
// server within probeCtx, and returns it ready to insert; else a status and
// why. create and createBatch share it, so a batch checks each connection
// exactly as one alone (batch connections).
func (h *Handler) prepare(ctx, probeCtx context.Context, c caller, req *createRequest) (Connection, int, string) {
	if msg := contract.CheckBasics(req); msg != "" {
		return Connection{}, http.StatusBadRequest, msg
	}
	u, err := h.Policy.ValidateURL(ctx, strings.TrimSpace(req.URL))
	if err != nil {
		return Connection{}, http.StatusBadRequest, err.Error()
	}
	remote, msg := h.probe(probeCtx, u.String(), req.Credential, req.Tool)
	if remote == nil {
		return Connection{}, http.StatusBadGateway, msg
	}
	if msg := contract.CheckGoverned(remote.InputSchema, req); msg != "" {
		return Connection{}, http.StatusBadRequest, msg
	}
	if msg := contract.CheckOutcomeLookup(req); msg != "" {
		return Connection{}, http.StatusBadRequest, msg
	}
	if req.OutcomeLookupTool != "" {
		lookup, msg := h.probe(probeCtx, u.String(), req.Credential, req.OutcomeLookupTool)
		if lookup == nil {
			return Connection{}, http.StatusBadGateway, msg
		}
		if msg := contract.CheckOutcomeLookupTool(req, lookup.InputSchema, lookup.Annotations != nil && lookup.Annotations.ReadOnlyHint); msg != "" {
			return Connection{}, http.StatusBadRequest, msg
		}
	}
	mode, audience, msg := contract.CheckMode(req.Mode, req.Audience, req.IdempotencyArg)
	if msg != "" {
		return Connection{}, http.StatusBadRequest, msg
	}
	if req.Control && (mode != gateway.ModeVerify || c.me.IsConnector()) {
		return Connection{}, http.StatusForbidden, controlRefused
	}
	if req.Control {
		// Not a vendor's server fronted in verify mode: a host where a
		// connector key (planque) connected a tool is a vendor relay, never
		// the account's own control server.
		existing, err := h.Store.List(ctx, c.me.TenantID)
		if err != nil {
			return Connection{}, http.StatusInternalServerError, err.Error()
		}
		for _, e := range existing {
			if e.CreatedBy != "" && sameHost(e.URL, u.String()) {
				return Connection{}, http.StatusForbidden, controlRefused + "; a connector key connects tools on this server"
			}
		}
		for _, relay := range h.RelayURLs {
			if sameHost(relay, u.String()) {
				return Connection{}, http.StatusForbidden, controlRefused + "; this server relays a vendor's tools"
			}
		}
	}
	if c.me.IsConnector() && (mode == gateway.ModeSealed || c.me.CredentialID == "") {
		// The connector's holder keeps the tool's credential (relay), or
		// the tool checks KIFF's permit itself (verify).
		return Connection{}, http.StatusForbidden, "a connector key connects tools in relay or verify mode; KIFF holds no credential for them"
	}
	scale, msg := contract.CheckSettled(req, mode)
	if msg != "" {
		return Connection{}, http.StatusBadRequest, msg
	}
	h = h.besideTest(ctx, c, mode, u.String(), audience)
	// Never read_only as well: a read-only tool is the setup reader's too.
	if req.HandOver && (req.ReadOnly || req.AmountArg != "" || !h.onRelay(u.String())) {
		return Connection{}, http.StatusBadRequest, "hand_over is for the form of a relay's read whose answer comes with its links: leave read_only and amount_argument out"
	}
	if l := req.RecipientLookup; l != nil {
		if msg := contract.CheckRecipientArgs(remote.InputSchema, *l); msg != "" {
			return Connection{}, http.StatusBadRequest, msg
		}
	}
	desc := strings.TrimSpace(req.Description)
	if desc == "" {
		desc = remote.Description
	}
	title, msg := toolTitle(req.Title, req.Tool, remote)
	if msg != "" {
		return Connection{}, http.StatusBadRequest, msg
	}
	schema := remote.InputSchema
	if len(schema) == 0 {
		schema = json.RawMessage(`{"type":"object"}`)
	}
	// A relay's pins. They aren't checked against the schema stored here:
	// that's the relay's narrowed one, which holds only what the agent may
	// set, and a pin is by definition a value kept out of it. The relay
	// checks each pin's path against the vendor's own listed schema before
	// it registers the tool.
	var pins []gateway.VendorPin
	if h.onRelay(u.String()) && len(req.VendorPins) > 0 {
		pins = req.VendorPins
	}
	// A relay's draft evidence, kept as it says it, as its pins are: KIFF
	// reads it on its own terms (gateway Tool.draftFixed), never past them.
	var draft *gateway.DraftFixed
	if h.onRelay(u.String()) && req.DraftFixed != nil {
		d := *req.DraftFixed
		draft = &d
	}
	if !c.me.IsConnector() && (req.Calls != nil || req.DraftFixed != nil || req.VendorArgs || req.NoSignIn || len(req.VendorPins) > 0 || len(req.ReachesOnly) > 0) {
		return Connection{}, http.StatusForbidden, relaySaysAlone
	}
	var calls *gateway.VendorCall
	if h.onRelay(u.String()) && req.Calls != nil {
		if msg := req.Calls.Fault(); msg != "" {
			return Connection{}, http.StatusBadRequest, msg
		}
		at := *req.Calls
		calls = &at
	}
	var only []string
	if h.onRelay(u.String()) {
		if msg := contract.ReachesFault(req.ReachesOnly); msg != "" {
			return Connection{}, http.StatusBadRequest, msg
		}
		only = req.ReachesOnly
	}
	return Connection{NoSignIn: req.NoSignIn && h.onRelay(u.String()), Calls: calls, ReachesOnly: only, Name: req.Name, Title: title, Description: desc, URL: u.String(), UpstreamTool: req.Tool,
		AmountArg: req.AmountArg, AmountUnit: strings.TrimSpace(req.AmountUnit), AmountScale: scale, AmountFormat: req.AmountFormat,
		IdempotencyArg: req.IdempotencyArg, ResourceArg: req.ResourceArg, AmountPath: req.AmountPath, ResourcePath: req.ResourcePath, FixedArgs: req.FixedArgs, InputSchema: schema, OutputSchema: keptOutput(remote.OutputSchema), ReadOnly: req.ReadOnly, Mode: mode, Audience: audience, OutcomeContract: req.OutcomeContract, OutcomeLookupTool: req.OutcomeLookupTool,
		UnitLookup: req.UnitLookup, AmountLookup: req.AmountLookup, RecipientLookup: req.RecipientLookup, HandOver: req.HandOver, CreatedBy: createdBy(c.me), Control: req.Control, VendorTool: h.relayVendorTool(u.String(), req.VendorTool), App: cmp.Or(phoneApp(req.Control, u.String(), req.Tool), h.relayApp(u.String(), req.App)), AppName: h.relayAppName(u.String(), req.AppName), DestructiveHint: req.DestructiveHint && h.onRelay(u.String()), VendorPins: pins, DraftFixed: draft, VendorArgs: req.VendorArgs && h.onRelay(u.String())}, 0, ""
}

// discoveredTool is a remote tool as the connect form offers it: the
// arguments a Card can sum and the ones KIFF can fill with an
// idempotency key.
type discoveredTool struct {
	Name string `json:"name"`
	// Title is the vendor's name for people, when it gives one.
	Title       string   `json:"title,omitempty"`
	Description string   `json:"description"`
	IntegerArgs []string `json:"integer_arguments"`
	StringArgs  []string `json:"string_arguments"`
}

// maxDiscovered bounds how many tools discover returns.
const maxDiscovered = 200

// discover lists a server's tools with a credential, so an owner can
// choose one before connecting it. Nothing is stored, and the credential
// is never returned.
func (h *Handler) discover(w http.ResponseWriter, r *http.Request, c caller) {
	var req struct {
		URL        string `json:"url"`
		Credential string `json:"credential"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Credential) > maxCredential {
		writeErr(w, http.StatusBadRequest, "the credential is too long")
		return
	}
	u, err := h.Policy.ValidateURL(r.Context(), strings.TrimSpace(req.URL))
	if err != nil {
		writeErr(w, http.StatusBadRequest, err.Error())
		return
	}
	tools, err := h.listTools(r.Context(), u.String(), req.Credential)
	if err != nil {
		writeErr(w, http.StatusBadGateway, secret.Redact("KIFF could not list the tools at that URL: "+err.Error(), req.Credential))
		return
	}
	if len(tools) > maxDiscovered {
		tools = tools[:maxDiscovered]
	}
	out := make([]discoveredTool, 0, len(tools))
	for _, t := range tools {
		out = append(out, discoveredTool{Name: t.Name, Title: secret.Redact(vendorTitle(t), req.Credential), Description: secret.Redact(t.Description, req.Credential),
			IntegerArgs: argsOfType(t.InputSchema, "integer"), StringArgs: argsOfType(t.InputSchema, "string")})
	}
	h.log(r, "tools discovered", c, "", slog.String("host", u.Host), slog.Int("tools", len(out)))
	writeJSON(w, http.StatusOK, map[string]any{"url": u.String(), "tools": out})
}

func (h *Handler) test(w http.ResponseWriter, r *http.Request, c caller) {
	conn, cred, ok := h.load(w, r, c)
	if !ok {
		return
	}
	if !mayTouch(c, conn) {
		writeErr(w, http.StatusForbidden, connectorOwnOnly)
		return
	}
	if _, err := h.Policy.ValidateURL(r.Context(), conn.URL); err != nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": err.Error()})
		return
	}
	if remote, msg := h.probe(r.Context(), conn.URL, cred, conn.UpstreamTool); remote == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": false, "error": msg})
		return
	}
	how := "with the stored credential"
	if conn.Mode == gateway.ModeVerify {
		how = "without a credential (the tool checks KIFF's execution permit on each call)"
	}
	writeJSON(w, http.StatusOK, map[string]any{"ok": true, "message": "KIFF reached the tool server " + how + " and found " + conn.UpstreamTool + "."})
}

func (h *Handler) setCredential(w http.ResponseWriter, r *http.Request, c caller) {
	var req struct {
		Credential string `json:"credential"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Credential) > maxCredential {
		writeErr(w, http.StatusBadRequest, "the credential is too long")
		return
	}
	conn, _, ok := h.load(w, r, c)
	if !ok {
		return
	}
	if conn.Mode == gateway.ModeVerify {
		writeErr(w, http.StatusBadRequest, "in verify mode KIFF holds no credential for this tool; change the connection's mode to give KIFF one")
		return
	}
	// The new credential must work before it replaces the old one.
	if remote, msg := h.probe(r.Context(), conn.URL, req.Credential, conn.UpstreamTool); remote == nil {
		writeErr(w, http.StatusBadGateway, "the new credential was not saved: "+msg)
		return
	}
	err := h.Store.Change(r.Context(), c.me.TenantID,
		func(tx *Tx) error { return tx.SetCredential(r.Context(), conn.Name, req.Credential) },
		func([]gateway.Tool) error { return nil })
	if err != nil {
		h.fail(w, r, "credential", err)
		return
	}
	h.log(r, "tool credential replaced", c, conn.Name)
	saved, _ := h.Store.Get(r.Context(), c.me.TenantID, conn.Name)
	writeJSON(w, http.StatusOK, saved)
}

// setMode moves a connection between custody modes. The
// tool must answer with the credential the new mode uses before anything
// changes; the old credential is then replaced in the same change, so a
// connection moved to verify keeps no credential at KIFF.
func (h *Handler) setMode(w http.ResponseWriter, r *http.Request, c caller) {
	var req struct {
		Mode       string `json:"mode"`
		Audience   string `json:"audience"`
		URL        string `json:"url"`
		Credential string `json:"credential"`
	}
	if !decode(w, r, &req) {
		return
	}
	if len(req.Credential) > maxCredential {
		writeErr(w, http.StatusBadRequest, "the credential is too long")
		return
	}
	conn, _, ok := h.load(w, r, c)
	if !ok {
		return
	}
	mode, audience, msg := contract.CheckMode(req.Mode, req.Audience, conn.IdempotencyArg)
	if msg != "" {
		writeErr(w, http.StatusBadRequest, msg)
		return
	}
	switch {
	case strings.TrimSpace(req.Mode) == "":
		writeErr(w, http.StatusBadRequest, "mode is required: sealed, verify or relay")
		return
	case mode == gateway.ModeVerify && req.Credential != "":
		writeErr(w, http.StatusBadRequest, "in verify mode KIFF holds no credential for the tool; leave credential empty")
		return
	case conn.Control && mode != gateway.ModeVerify:
		// Its tools are granted to setup_reader: they stay where the
		// server checks every permit and KIFF holds no credential.
		writeErr(w, http.StatusForbidden, "the account's control server stays in verify mode; remove it and connect it again to change that")
		return
	case mode == gateway.ModeSealed && req.Credential == "":
		writeErr(w, http.StatusBadRequest, "moving back to sealed needs the tool's credential again: KIFF deleted it when the connection left sealed")
		return
	case mode == gateway.ModeVerify && (conn.AmountPath != "" || conn.ResourcePath != ""):
		writeErr(w, http.StatusBadRequest, pathsSealedOnly)
		return
	case mode == gateway.ModeVerify && conn.AmountLookup != nil:
		writeErr(w, http.StatusBadRequest, lookupNotVerify)
		return
	}
	target := conn.URL
	if strings.TrimSpace(req.URL) != "" {
		u, err := h.Policy.ValidateURL(r.Context(), strings.TrimSpace(req.URL))
		if err != nil {
			writeErr(w, http.StatusBadRequest, err.Error())
			return
		}
		target = u.String()
	}
	if remote, msg := h.probe(r.Context(), target, req.Credential, conn.UpstreamTool); remote == nil {
		writeErr(w, http.StatusBadGateway, "the connection was not changed: "+msg)
		return
	}
	err := h.Store.Change(r.Context(), c.me.TenantID, func(tx *Tx) error {
		if err := tx.SetMode(r.Context(), conn.Name, mode, audience, target); err != nil {
			return err
		}
		return tx.SetCredential(r.Context(), conn.Name, req.Credential)
	}, h.targets(r.Context(), c))
	var ce contractError
	if errors.As(err, &ce) {
		h.contractFailed(w, r, http.StatusUnprocessableEntity, "KIFF could not record where this tool's permits go, so the connection was not changed", ce)
		return
	}
	if err != nil {
		h.fail(w, r, "mode", err)
		return
	}
	h.log(r, "tool custody mode changed", c, conn.Name, slog.String("mode", mode))
	saved, _ := h.Store.Get(r.Context(), c.me.TenantID, conn.Name)
	writeJSON(w, http.StatusOK, saved)
}

// setSettings changes what KIFF checks on a connected tool without
// reconnecting it: the argument naming what each call is on, and
// whether a trusted no-effect result gives a Card its room back. A field
// left out keeps its value. The contract and permit targets are applied in
// the same change, as when connecting, so a Card's resource scope and the
// permit's governed argument cannot drift from the connection.
func (h *Handler) setSettings(w http.ResponseWriter, r *http.Request, c caller) {
	var req struct {
		ResourceArg     *string `json:"resource_argument"`
		OutcomeContract *string `json:"outcome_contract"`
	}
	if !decode(w, r, &req) {
		return
	}
	if req.ResourceArg == nil && req.OutcomeContract == nil {
		writeErr(w, http.StatusBadRequest, "nothing to change: send resource_argument, outcome_contract, or both")
		return
	}
	name := r.PathValue("name")
	var resource, contract string
	// Read, merged and checked inside the change, under the account's
	// lock: two partial changes cannot write back each other's old value,
	// and the checks see the connection as it is now.
	err := h.Store.Change(r.Context(), c.me.TenantID, func(tx *Tx) error {
		conn, err := tx.Get(r.Context(), name)
		if err != nil {
			return err
		}
		lookup := conn.OutcomeLookupTool
		resource, contract = conn.ResourceArg, conn.OutcomeContract
		if req.ResourceArg != nil {
			if conn.ResourcePath != "" {
				// The settings sheet names top-level arguments only.
				return badSettings("this tool reads its resource at " + conn.ResourcePath + "; reconnect it to change that")
			}
			resource = strings.TrimSpace(*req.ResourceArg)
			if msg := checkResourceArg(conn.InputSchema, resource, conn.AmountArg, conn.IdempotencyArg); msg != "" {
				return badSettings(msg)
			}
		}
		if req.OutcomeContract != nil {
			contract = strings.TrimSpace(*req.OutcomeContract)
			if contract != "" && (contract != gateway.TerminalNoEffectV1 || conn.IdempotencyArg == "") {
				return badSettings("outcome_contract must be terminal_no_effect_v1 with an idempotency argument; enable it only for a trusted executor that guarantees terminal non-actions")
			}
			if contract == "" {
				// A status lookup exists only under the contract.
				lookup = ""
			}
		}
		return tx.SetSettings(r.Context(), name, resource, contract, lookup)
	}, h.applier(r.Context(), c))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "no tool named "+name+" is connected")
		return
	}
	var bad badSettings
	if errors.As(err, &bad) {
		writeErr(w, http.StatusBadRequest, string(bad))
		return
	}
	var ce contractError
	if errors.As(err, &ce) {
		h.contractFailed(w, r, http.StatusUnprocessableEntity, "KIFF could not update the account's tool contract, so the settings were not changed", ce)
		return
	}
	if err != nil {
		h.fail(w, r, "settings", err)
		return
	}
	h.log(r, "tool settings changed", c, name, slog.String("resource_argument", resource), slog.String("outcome_contract", contract))
	saved, _ := h.Store.Get(r.Context(), c.me.TenantID, name)
	writeJSON(w, http.StatusOK, saved)
}

func (h *Handler) remove(w http.ResponseWriter, r *http.Request, c caller) {
	name := r.PathValue("name")
	err := h.Store.Change(r.Context(), c.me.TenantID,
		func(tx *Tx) error {
			// Checked under the account's lock, so the tool removed is the
			// one checked.
			if c.me.IsConnector() {
				conn, err := tx.Get(r.Context(), name)
				if err != nil {
					return err
				}
				if !mayTouch(c, conn) {
					return errNotYours
				}
			}
			return tx.Delete(r.Context(), name)
		},
		h.applier(r.Context(), c))
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "no tool named "+name+" is connected")
		return
	}
	if errors.Is(err, errNotYours) {
		writeErr(w, http.StatusForbidden, connectorOwnOnly)
		return
	}
	var ce contractError
	if errors.As(err, &ce) {
		h.contractFailed(w, r, http.StatusUnprocessableEntity, "KIFF could not update the account's tool contract, so the tool was not removed", ce)
		return
	}
	if err != nil {
		h.fail(w, r, "delete", err)
		return
	}
	h.log(r, "tool removed", c, name)
	w.WriteHeader(http.StatusNoContent)
}

func (h *Handler) load(w http.ResponseWriter, r *http.Request, c caller) (Connection, string, bool) {
	name := r.PathValue("name")
	conn, err := h.Store.Get(r.Context(), c.me.TenantID, name)
	if errors.Is(err, ErrNotFound) {
		writeErr(w, http.StatusNotFound, "no tool named "+name+" is connected")
		return Connection{}, "", false
	}
	if err != nil {
		h.fail(w, r, "load", err)
		return Connection{}, "", false
	}
	cred, err := h.Store.Credential(r.Context(), c.me.TenantID, name)
	if err != nil {
		h.fail(w, r, "credential", err)
		return Connection{}, "", false
	}
	return conn, cred, true
}

type contractError struct{ error }

// contractFailed answers a change whose contract apps/api didn't save, so nothing was changed. What it refused is answered with
// refused and its words. Where it couldn't say, or wasn't reached, it's a 503 to try again: the connection service takes a
// refusal as KIFF's last word on the tool.
func (h *Handler) contractFailed(w http.ResponseWriter, r *http.Request, refused int, what string, ce contractError) {
	if errors.Is(ce.error, kiffapi.ErrUnavailable) {
		if h.Logger != nil {
			h.Logger.ErrorContext(r.Context(), "connections: the contract couldn't be saved now", slog.String("err", ce.Error()))
		}
		writeErr(w, http.StatusServiceUnavailable, what+": KIFF can't save it now; try again")
		return
	}
	writeErr(w, refused, what+": "+ce.Error())
}

// errNotYours: a connector key asked to remove a tool it did not connect.
var errNotYours = errors.New("connection: not connected by this key")

// badSettings is a settings change the connection does not allow, found
// inside the change; it is the owner's message.
type badSettings string

func (b badSettings) Error() string { return string(b) }

// applier applies the account's gateway contract and its permit targets
// with the caller's key. An account whose last tool is removed keeps its
// last contract: the API needs at least one action, and with no connection
// behind it no call can reach a tool. Its permit targets are cleared.
func (h *Handler) applier(ctx context.Context, c caller) func([]gateway.Tool) error {
	return func(tools []gateway.Tool) error {
		if len(tools) > 0 {
			y, err := gateway.Contract(tools)
			if err != nil {
				return contractError{err}
			}
			if err := h.API.ApplyDomain(ctx, c.key, gateway.Domain, y); err != nil {
				return contractError{err}
			}
		}
		return h.targets(ctx, c)(tools)
	}
}

// targets sets where each verify or relay tool's permit goes, in apps/api,
// with the caller's key: the decide path signs these, never a tool or
// audience a decide request names.
func (h *Handler) targets(ctx context.Context, c caller) func([]gateway.Tool) error {
	return func(tools []gateway.Tool) error {
		if err := h.API.SetPermitTargets(ctx, c.key, permitTargets(tools)); err != nil {
			return contractError{err}
		}
		return nil
	}
}

// permitTargets are where each verify or relay tool's permit goes.
func permitTargets(tools []gateway.Tool) []kiffapi.PermitTarget {
	{
		ts := []kiffapi.PermitTarget{}
		for _, t := range tools {
			if t.Mode == gateway.ModeVerify || t.Mode == gateway.ModeRelay {
				// apps/api reads a target's scale only for a decimal amount, and
				// a connector key may not change a target it didn't write: the
				// display scale of a whole-number amount ("EUR", 2) stays off,
				// or every target written before decimals would differ.
				decimal, scale := t.AmountFormat == gateway.FormatDecimal, 0
				if decimal {
					scale = t.AmountScale
				}
				ts = append(ts, kiffapi.PermitTarget{Domain: gateway.Domain, Action: t.Name, Tool: t.UpstreamTool,
					Audience: t.Audience, AmountArg: t.AmountArg, ResourceArg: t.ResourceArg, AmountLookedUp: t.AmountLookup != nil,
					AmountDecimal: decimal, AmountScale: scale,
					AmountPath: t.AmountPath, ResourcePath: t.ResourcePath})
			}
		}
		return ts
	}
}

// probe lists the remote server's tools with credential and returns the
// named one, or a message for the owner with the credential redacted.
func (h *Handler) probe(ctx context.Context, url, credential, tool string) (*mcp.RemoteTool, string) {
	tools, err := h.listTools(ctx, url, credential)
	if err != nil {
		return nil, secret.Redact("KIFF could not list the tools at that URL: "+err.Error(), credential)
	}
	for i := range tools {
		if tools[i].Name == tool {
			return &tools[i], ""
		}
	}
	if len(tools) == 0 {
		return nil, "the server has no tool named " + tool + ": it answered, and lists no tools"
	}
	names := make([]string, 0, len(tools))
	for _, t := range tools {
		names = append(names, t.Name)
	}
	if len(names) > 20 {
		names = append(names[:20], "…")
	}
	return nil, "the server has no tool named " + tool + "; it lists: " + strings.Join(names, ", ")
}

// argsOfType lists, sorted, the arguments of the schema that accept typ
// and have a name KIFF can refer to.
func argsOfType(schema json.RawMessage, typ string) []string {
	out := []string{}
	for name, types := range contract.SchemaProps(schema) {
		if slices.Contains(types, typ) && gateway.ValidToolName(name) {
			out = append(out, name)
		}
	}
	slices.Sort(out)
	return out
}

func (h *Handler) log(r *http.Request, msg string, c caller, name string, attrs ...any) {
	if h.Logger != nil {
		h.Logger.InfoContext(r.Context(), "connections: "+msg,
			append([]any{slog.String("tenant", c.me.TenantID), slog.String("tool", name)}, attrs...)...)
	}
}

func (h *Handler) fail(w http.ResponseWriter, r *http.Request, op string, err error) {
	if h.Logger != nil {
		h.Logger.ErrorContext(r.Context(), "connections: "+op+" failed", slog.String("err", err.Error()))
	}
	writeErr(w, http.StatusInternalServerError, "the request could not be completed; nothing was changed")
}

func writeErr(w http.ResponseWriter, status int, msg string) {
	writeJSON(w, status, map[string]string{"error": msg})
}

func writeJSON(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(v)
}

// maxTitle bounds a tool's title: a name, not a description.
const maxTitle = 100

// maxOutputSchema bounds the output schema kept for a tool.
const maxOutputSchema = 64 << 10

// unreadOutput stands for an output schema the server sent that couldn't be
// kept (too big, or not JSON): it isn't an object, so the gateway holds the
// tool as handing out access (shapeHandsOutAccess). What wasn't read can't be
// said to let no one in.
var unreadOutput = json.RawMessage(`"unread"`)

// keptOutput is the output schema stored for a tool: none for none (or
// null), the schema itself when it's JSON and within maxOutputSchema, and
// unreadOutput otherwise.
func keptOutput(s json.RawMessage) json.RawMessage {
	t := bytes.TrimSpace(s)
	if len(t) == 0 || bytes.Equal(t, []byte("null")) {
		return nil
	}
	if len(t) > maxOutputSchema || !json.Valid(t) {
		return unreadOutput
	}
	return json.RawMessage(t)
}

// toolTitle is the name people see for a connected tool:
// the one asked for, else the vendor's own (its MCP title, then its
// annotations' title), else the vendor tool's name in words. Never empty.
func toolTitle(asked, upstream string, remote *mcp.RemoteTool) (string, string) {
	if t := strings.TrimSpace(asked); t != "" {
		if len([]rune(t)) > maxTitle || strings.ContainsFunc(t, unicode.IsControl) {
			return "", "the title is at most 100 characters, without control characters"
		}
		return t, ""
	}
	if t := vendorTitle(*remote); t != "" && len([]rune(t)) <= maxTitle && !strings.ContainsFunc(t, unicode.IsControl) {
		return t, ""
	}
	return gateway.ToolTitle(upstream), ""
}

// vendorTitle is the name a vendor's tool gives people, if any.
func vendorTitle(t mcp.RemoteTool) string {
	if s := strings.TrimSpace(t.Title); s != "" {
		return s
	}
	if t.Annotations != nil {
		return strings.TrimSpace(t.Annotations.Title)
	}
	return ""
}

// oneLine is s as one line of at most max runes: control characters and
// line breaks become spaces, and the ends are trimmed.
func oneLine(s string, max int) string {
	r := []rune(strings.Map(func(c rune) rune {
		if unicode.IsControl(c) {
			return ' '
		}
		return c
	}, strings.TrimSpace(s)))
	if len(r) > max {
		r = r[:max]
	}
	return strings.TrimSpace(string(r))
}

// relayApp is the app a tool is kept under: only a tool on a vendor relay's
// host (RelayURLs) has one. An app's reviewed class table can lower a class
// (a draft invoice is a write), so a tool registered straight to KIFF that
// names an app gets none, and the rules class it.
func (h *Handler) relayApp(url, app string) string {
	if h.onRelay(url) {
		return appSlug(app)
	}
	return ""
}

// relayAppName is the app's name for people, as one line, kept only for a tool
// on a vendor relay's host, as its app is.
func (h *Handler) relayAppName(url, name string) string {
	if h.onRelay(url) {
		return oneLine(name, maxAppName)
	}
	return ""
}

// maxAppName is the most runes of an app's name KIFF keeps.
const maxAppName = 60

// relayVendorTool is the tool's own name at its vendor, as one line, kept
// only for a tool on a vendor relay's host: elsewhere the name KIFF calls and
// a vendor name would be two free-text values, and a tool could call
// fetch_url while named list_orders, so none is kept.
func (h *Handler) relayVendorTool(url, name string) string {
	if h.onRelay(url) {
		return oneLine(name, 100)
	}
	return ""
}

// besideTest is h for one tool a planque's key connected at a test grant's address (gateway.SetTestGrants), read there as on a
// relay this KIFF runs beside; else h as it is.
func (h *Handler) besideTest(ctx context.Context, c caller, mode, address, audience string) *Handler {
	grant := gateway.OnTestGrant(c.me.TenantID, mode, address, audience)
	if grant == "" || !c.me.IsConnector() || c.me.CredentialID == "" {
		return h
	}
	if h.Logger != nil {
		h.Logger.InfoContext(ctx, "connections: a test planque's word", slog.String("tenant", c.me.TenantID), slog.String("grant", grant))
	}
	beside := *h
	beside.RelayURLs = append(slices.Clone(h.RelayURLs), address)
	return &beside
}

// onRelay says whether a tool's URL is on a vendor relay's host: only a
// relay's tool is kept with what the relay says of it (its app, the
// vendor's destructive_hint, the vendor's tool name).
func (h *Handler) onRelay(url string) bool {
	for _, relay := range h.RelayURLs {
		if sameHost(relay, url) {
			return true
		}
	}
	return false
}

// appSlug is a connector's app name as KIFF keeps it: a lowercase slug of
// letters, digits and dashes, at most 40, or "" for anything else, so a name
// that isn't one never selects a table.
func appSlug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" || len(s) > 40 {
		return ""
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9' || r == '-') {
			return ""
		}
	}
	return s
}

// logClass logs conn's class where it differs from its connector's
// read_only (ClassLog): a tool KIFF calls a write, irreversible, delete or
// money that its connector sent as read-only, or a read it sent as a write.
// The rollout reads these lines before KIFF decides on its own class.
func (h *Handler) logClass(r *http.Request, c caller, conn Connection) {
	if !h.ClassLog || h.Logger == nil {
		return
	}
	// The class stored at connect, as a call reads it (classedToolOf), so the
	// line names the class the gate uses.
	t := classedToolOf(conn)
	class := t.Class()
	if conn.DestructiveHint && t.Conditioned() {
		// The reviewed table's condition still lowers this tool on its value,
		// though the vendor now marks it destructive: a cue to read the
		// table again.
		h.Logger.InfoContext(r.Context(), "connections: a destructive tool has a condition that lowers its class",
			slog.String("tenant", c.me.TenantID), slog.String("tool", conn.Name), slog.String("app", conn.App))
	}
	if (class == gateway.ClassRead) == conn.ReadOnly {
		return
	}
	h.Logger.InfoContext(r.Context(), "connections: class differs from read_only",
		slog.String("tenant", c.me.TenantID), slog.String("tool", conn.Name), slog.String("app", conn.App),
		slog.String("class", string(class)), slog.Bool("read_only", conn.ReadOnly))
}
