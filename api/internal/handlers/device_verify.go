package handlers

import (
	"context"
	"crypto/ecdsa"
	"crypto/sha256"
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	pathpkg "path"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// DeviceVerifyHandler serves POST /v1/devices/verify: a service that
// takes a person's approval on their device, planque first (kiff/planque#10),
// asks KIFF whether that device signed it and whether its person may give
// it. KIFF keeps the devices, so planque keeps none.
//
// It answers which key signed (kiff/tafs#494): `key` is device (the
// device's own key) or critical (the approval key of one of the device's
// sessions, behind the person's fingerprint). A service whose route is
// routine passes `window`, the window id the phone put in the signed bytes:
// KIFF checks the id is a line of the message and answers `window: {id,
// open, expires}`, restarting the window when it is open. A critical route
// takes only `key: critical`.
type DeviceVerifyHandler struct {
	devices  auth.DeviceStore
	members  auth.Memberships
	sessions auth.DeveloperSessionStore
	windows  auth.WindowStore
	// passkeys finds the computer's own passkey that opened a window, for a
	// passkey session (auth.WindowOpenedByApprover).
	passkeys auth.PasskeyStore
	// checks keeps KIFF's record of a connection's approval verified inside
	// an open window, for Setup's read Card later (auth.ApprovalCheck).
	checks auth.ApprovalCheckStore
	// asks are the computers' asks to their phones: a planque request that
	// names one closes it here (WithAsks).
	asks asks.Store
	// made records each planque request that closed an ask, so one signature
	// closes one ask: the signed message doesn't name the ask, and a second
	// ask for the same request would otherwise close on the same signature
	// (WithSignedRequests; in memory until it's given).
	made auth.SignedRequests
	now  func() time.Time
}

// WithAsks lets planque close a computer's ask for a Coach connection's
// approval: the request's fields in place of a message, KIFF rebuilding
// planque's message itself, with planque's host as the ask keeps it.
func (h *DeviceVerifyHandler) WithAsks(store asks.Store) *DeviceVerifyHandler {
	h.asks = store
	return h
}

// NewDeviceVerifyHandler checks signatures against devices, and the
// person's role against members.
func NewDeviceVerifyHandler(devices auth.DeviceStore, members auth.Memberships) *DeviceVerifyHandler {
	return &DeviceVerifyHandler{devices: devices, members: members, made: auth.NewMemorySignedRequests(), now: time.Now}
}

// WithSignedRequests keeps the record of the planque requests that closed an
// ask in made, shared with KIFF's other signed requests: across restarts and
// API processes.
func (h *DeviceVerifyHandler) WithSignedRequests(made auth.SignedRequests) *DeviceVerifyHandler {
	if made != nil {
		h.made = made
	}
	return h
}

// WithSessions lets the check find the approval keys of the device's
// sessions, so a signature by one answers `key: critical`.
func (h *DeviceVerifyHandler) WithSessions(sessions auth.DeveloperSessionStore) *DeviceVerifyHandler {
	h.sessions = sessions
	return h
}

// WithPasskeys lets a window opened by a computer's own passkey count, for
// a passkey session, while that passkey is still registered to the device.
func (h *DeviceVerifyHandler) WithPasskeys(passkeys auth.PasskeyStore) *DeviceVerifyHandler {
	h.passkeys = passkeys
	return h
}

// WithWindows reads approval windows from windows (kiff/tafs#494).
func (h *DeviceVerifyHandler) WithWindows(windows auth.WindowStore) *DeviceVerifyHandler {
	h.windows = windows
	return h
}

// WithApprovalChecks records each connection's approval it verifies inside
// an open window, so Setup's read Card may be issued on it once, within
// auth.ApprovalCheckLife (kiff/tafs window_required).
func (h *DeviceVerifyHandler) WithApprovalChecks(checks auth.ApprovalCheckStore) *DeviceVerifyHandler {
	h.checks = checks
	return h
}

// Register attaches the route to the authenticated mux.
func (h *DeviceVerifyHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/devices/verify", h.verify)
	mux.HandleFunc("POST /v1/devices/by-key", h.byKey)
}

// byKey serves POST /v1/devices/by-key {pub}: which of the account's
// devices is the Chrome extension planque paired, found by the key that
// extension offered in its pairing (kiff.pair.v1's pub, as it was sent).
// planque relayed the offer and keeps its pub; the phone paired that
// device in the same step. So tafs knows one Chrome by both its ids:
// planque's, where a run's steps go, and KIFF's, which its side panel
// signs in with.
//
// It answers {device_id} and nothing else, only for a device of the
// connector's own account that isn't removed and is the extension's
// view-only one: platform chrome, a software key, no approval key. Any
// other device, a device of another account, a removed one, or none at
// all answers the same 404, so a key never tells what else it is.
func (h *DeviceVerifyHandler) byKey(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || !id.IsConnector() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "connector_key_required",
			"detail": "a service's connector key finds the Chrome it paired"})
		return
	}
	var req struct {
		Pub string `json:"pub"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	key, err := auth.ParsePairingKey(req.Pub)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "pub is the key the extension offered, as its pairing offer has it"})
		return
	}
	d, err := h.devices.FindByKeyInTenant(r.Context(), id.Tenant, key)
	switch {
	case errors.Is(err, auth.ErrDeviceNotFound):
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "could not read the devices"})
		return
	case d.Tenant == id.Tenant && !d.IsRevoked() && d.Platform == "chrome" && d.KeyStore == auth.KeyStoreSoftware && !d.HasApprovalKey:
		writeJSON(w, http.StatusOK, map[string]string{"device_id": d.ID})
		return
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "not_found"})
}

// The capabilities a service may ask about: what a person approves with a
// device outside KIFF. planque connects a vendor (tools.connect), exports
// the account's grants (account.export), erases what it keeps when the
// account is deleted (account.delete, kiff/tafs#185), and changes an
// account-wide setting it keeps, such as turning off pictures of pages
// (account.settings), each only for those whose role may do it in KIFF too.
var verifiable = map[membership.Capability]bool{
	membership.CapToolsConnect: true, membership.CapHoldsAnswer: true,
	membership.CapExport: true, membership.CapDelete: true,
	membership.CapAccountSettings: true,
}

func (h *DeviceVerifyHandler) verify(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || !id.IsConnector() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "connector_key_required",
			"detail": "a service's connector key verifies a device's signature"})
		return
	}
	var req struct {
		Device     string `json:"device_id"`
		Message    string `json:"message"`   // base64 of the exact bytes signed
		Signature  string `json:"signature"` // base64 DER ECDSA over the message's SHA-256
		Capability string `json:"capability"`
		// Window is the approval window the phone signed in, as its own line
		// of the signed message (kiff/tafs#494); "" outside one.
		Window string `json:"window"`
		// Ask is the computer's ask the phone answers (its Kiff-Ask). With it
		// planque sends the request's fields, never a message: KIFF builds
		// planque's message from them, with planque's host as the ask keeps
		// it, and closes the ask when the phone's approval key signed exactly
		// what was asked.
		Ask string `json:"ask"`
		// Says: planque says afterwards what the act came to (POST
		// /v1/asks/came-to), so it's given the ask's slip.
		Says       bool   `json:"says"`
		Method     string `json:"method"`
		URI        string `json:"uri"`
		BodySHA256 string `json:"body_sha256"`
		// Body is the approve body signed, base64, sent in place of
		// body_sha256: the phone signs the profile's words in its own
		// language, so the body isn't the ask's bytes, and KIFF matches it
		// to the ask by its digests (asks.GrantApproveAnswers).
		Body     string `json:"body"`
		SignedAt string `json:"signed_at"`
	}
	if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 16<<10)).Decode(&req); err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	var asked *asks.Ask
	var message []byte
	if req.Ask != "" {
		a, msg, status, detail := h.askedMessage(r, id.Tenant, req.Ask, req.Message, req.Window, req.Method, req.URI, req.BodySHA256, req.Body, req.SignedAt)
		if status != 0 {
			writeJSON(w, status, map[string]string{"error": "invalid_request", "detail": detail})
			return
		}
		if msg == nil {
			writeJSON(w, http.StatusOK, map[string]any{"valid": false, "reason": detail})
			return
		}
		asked, message = &a, msg
	} else {
		var err error
		message, err = base64.StdEncoding.DecodeString(req.Message)
		if err != nil || len(message) == 0 {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "message is the base64 of the bytes signed"})
			return
		}
	}
	// KIFF's own messages are KIFF's to verify, where they're used: a service
	// signs its own (planque.request.v1), so one can't pass for the other.
	// One signature over two requests (kiff.requests.v1) names both requests'
	// hashes, so the other service checks it for its own request: the one
	// kiff.* message a service may bring.
	// And a draft's confirm, which planque reads from KIFF (draftApproval) and
	// checks before it connects what that draft names.
	if strings.HasPrefix(string(message), "kiff.") && !strings.HasPrefix(string(message), "kiff.requests.v1\n") && !draftConfirmMessage(string(message), id.Tenant) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "a kiff.* message is verified only by KIFF, where it's used"})
		return
	}
	capability := membership.Capability(req.Capability)
	if !verifiable[capability] {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "capability is tools.connect, holds.answer, account.export, account.delete or account.settings"})
		return
	}
	no := func(why string) {
		writeJSON(w, http.StatusOK, map[string]any{"valid": false, "reason": why})
	}
	now := h.now()
	d, m, key, reason, err := h.checkDevice(r.Context(), id.Tenant, req.Device, message, req.Signature, capability, now)
	if err != nil {
		writeServerError(w, r, http.StatusServiceUnavailable, err)
		return
	}
	if reason != "" {
		no(reason)
		return
	}
	// The device's name, so a service shows the owner "tafs on iPad", not an id.
	out := map[string]any{"valid": true, "key": key, "device_id": d.ID, "name": d.Name, "subject": d.Subject,
		"platform": d.Platform, "role": string(m.Role), "attested": d.Attestation != ""}
	if asked != nil {
		// Only the phone's approval closes an ask (never the device key alone),
		// and a cancelled one grants nothing: the computer's Cancel is final.
		status := asks.ClosedChanged
		if key == auth.KeyCritical {
			// One signature closes one ask: the request this device signed is
			// recorded as made, for as long as its signing time can verify.
			replay := sha256.Sum256(append([]byte("planque-ask\n"+d.ID+"\n"), message...))
			fresh, uerr := h.made.Use(r.Context(), replay[:], now, now.Add(2*auth.MaxAnswerSkew))
			if uerr != nil {
				writeServerError(w, r, http.StatusServiceUnavailable, uerr)
				return
			}
			if !fresh {
				no("signature_replayed")
				return
			}
			var cerr error
			// The request was matched to the ask already (askedMessage): by the
			// body's hash, or a signed body by its digests. The close is on the
			// ask's own body.
			status, cerr = asks.Closer{Store: h.asks}.CloseAsk(r.Context(), asked.ID, id.Tenant, d.ID, asks.ServicePlanque, req.Method, req.URI, asked.BodySHA256, now)
			if cerr != nil {
				writeServerError(w, r, http.StatusServiceUnavailable, cerr)
				return
			}
		} else if cancelled, cerr := (asks.Closer{Store: h.asks}).Cancelled(r.Context(), asked.ID, id.Tenant, d.ID, now); cerr == nil && cancelled {
			status = asks.ClosedCancelled
		}
		// A named ask that isn't closed by this request fails the verify, so
		// nothing runs under a wrong ask: another grant or body, the device key
		// alone, a closed ask, another account's, or a device that isn't the
		// ask's phone.
		switch status {
		case asks.ClosedDone:
		case asks.ClosedCancelled:
			no("ask_cancelled")
			return
		default:
			no("ask_not_this_request")
			return
		}
		out["ask"] = status
		if req.Says {
			// It never holds up the act: with no slip, nobody says what it came to.
			slip, err := asks.Closer{Store: h.asks}.ActingAsk(r.Context(), asked.ID, asks.ServicePlanque, true)
			if err != nil {
				slog.WarnContext(r.Context(), "devices/verify: marking an act failed", slog.String("err", err.Error()))
			} else if slip != "" {
				out["slip"] = slip
			}
		}
	}
	if req.Window != "" {
		// The window counts only as the signed bytes name it, as a line of
		// their own: a window passed beside the signature is nobody's word.
		if !strings.Contains("\n"+string(message)+"\n", "\n"+req.Window+"\n") {
			no("window_not_signed")
			return
		}
		window := map[string]any{"id": req.Window, "open": false}
		if h.windows != nil && key == auth.KeyDevice {
			open, werr := h.windows.OpenFor(r.Context(), d.ID, now)
			if werr != nil && !errors.Is(werr, auth.ErrWindowNotFound) {
				writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "window_check_unavailable"})
				return
			}
			if werr == nil && open.ID == req.Window && open.Tenant == d.Tenant && open.Subject == d.Subject && h.openedByCurrentKey(r.Context(), open, now) {
				window["open"], window["expires"] = true, open.ExpiresAt.UTC().Format(time.RFC3339)
				h.recordApproval(r.Context(), id.Tenant, d.ID, open.ID, message, req.Signature, capability, now)
			}
		}
		out["window"] = window
	}
	writeJSON(w, http.StatusOK, out)
}

// recordApproval keeps KIFF's record that it verified a connection's
// approval inside window, open now: only after the device's signature
// checked and KIFF found the window open itself, only for tools.connect and
// a planque.request.v2 approve of a grant on tenant. A record that fails to
// be written leaves the answer as it is: Setup's read Card is then refused
// later, as before.
func (h *DeviceVerifyHandler) recordApproval(ctx context.Context, tenant, device, window string, message []byte, sig string,
	capability membership.Capability, now time.Time) {
	if h.checks == nil || capability != membership.CapToolsConnect {
		return
	}
	// The window is the message's own window line, never only somewhere in it.
	if _, named, ok := planqueLines(string(message)); !ok || named != window {
		return
	}
	grant := windowedApproveGrant(string(message), tenant)
	if grant == "" {
		return
	}
	if err := h.checks.Record(ctx, auth.ApprovalCheck{ID: auth.ApprovalCheckID(message, sig), Tenant: tenant, DeviceID: device,
		Grant: grant, Window: window, CheckedAt: now}); err != nil {
		slog.WarnContext(ctx, "approval check not recorded", slog.String("tenant", tenant), slog.String("grant", grant), slog.String("err", err.Error()))
	}
}

// openedByCurrentKey is windowOpenedByCurrentKey with the handler's sessions.
func (h *DeviceVerifyHandler) openedByCurrentKey(ctx context.Context, open auth.ApprovalWindow, now time.Time) bool {
	return windowOpenedByCurrentKey(ctx, h.sessions, h.passkeys, open, now)
}

// checkDevice is the package's checkDevice, then, when the device's own key
// didn't sign, the approval keys of the device's active sessions: the key
// that did is KeyCritical.
func (h *DeviceVerifyHandler) checkDevice(ctx context.Context, tenant, deviceID string, message []byte, sig string,
	capability membership.Capability, now time.Time) (auth.ApprovalDevice, membership.Member, string, string, error) {
	d, m, reason, err := checkDevice(ctx, h.devices, h.members, tenant, deviceID, message, sig, capability)
	if err != nil || reason != "signature_invalid" || h.sessions == nil {
		return d, m, auth.KeyDevice, reason, err
	}
	// The device is known and the person is theirs to find: which of its
	// sessions' approval keys signed?
	dev, derr := h.devices.Get(ctx, deviceID)
	if derr != nil {
		return d, m, auth.KeyDevice, reason, nil
	}
	sessions, serr := h.sessions.ListActiveForSubject(ctx, dev.Subject, now)
	if serr != nil {
		return auth.ApprovalDevice{}, membership.Member{}, "", "", errors.New("device_check_unavailable")
	}
	for _, s := range sessions {
		if s.DeviceID != dev.ID || len(s.ApprovalPublicKey) == 0 || !verifySignature(s.ApprovalPublicKey, message, sig) {
			continue
		}
		// The device's key is known to have signed nothing here; check the
		// person as checkDevice would.
		d, m, reason, err = checkDeviceWithKey(ctx, h.devices, h.members, tenant, deviceID, s.ApprovalPublicKey, message, sig, capability)
		return d, m, auth.KeyCritical, reason, err
	}
	return d, m, auth.KeyDevice, reason, nil
}

// checkDevice says whether the device deviceID of tenant signed message
// (sig, base64 DER ECDSA over its SHA-256), and whether its person is an
// active member who may give capability. A refusal is a reason (unknown_device,
// signature_invalid, not_a_member, not_allowed); err is a store that couldn't
// be read, named as the error to answer with.
func checkDevice(ctx context.Context, devices auth.DeviceStore, members auth.Memberships, tenant, deviceID string,
	message []byte, sig string, capability membership.Capability) (auth.ApprovalDevice, membership.Member, string, error) {
	return checkDeviceWithKey(ctx, devices, members, tenant, deviceID, nil, message, sig, capability)
}

// checkDeviceWithKey is checkDevice with the signature checked against key
// (SPKI DER) instead of the device's own, when key is given: a session's
// approval key (kiff/tafs#494).
func checkDeviceWithKey(ctx context.Context, devices auth.DeviceStore, members auth.Memberships, tenant, deviceID string, key,
	message []byte, sig string, capability membership.Capability) (auth.ApprovalDevice, membership.Member, string, error) {
	d, err := devices.Get(ctx, deviceID)
	if errors.Is(err, auth.ErrDeviceNotFound) || (err == nil && (d.Tenant != tenant || d.IsRevoked())) {
		// Another account's device reads as unknown.
		return auth.ApprovalDevice{}, membership.Member{}, "unknown_device", nil
	}
	if err != nil {
		return auth.ApprovalDevice{}, membership.Member{}, "", errors.New("device_check_unavailable")
	}
	if key == nil {
		key = d.PublicKey
	}
	if !verifySignature(key, message, sig) {
		return auth.ApprovalDevice{}, membership.Member{}, "signature_invalid", nil
	}
	if members == nil {
		return auth.ApprovalDevice{}, membership.Member{}, "", errors.New("membership_check_unavailable")
	}
	m, err := members.Latest(ctx, d.Tenant, d.Subject)
	if errors.Is(err, membership.ErrNotMember) || (err == nil && !m.Active()) {
		return auth.ApprovalDevice{}, membership.Member{}, "not_a_member", nil
	}
	if err != nil {
		return auth.ApprovalDevice{}, membership.Member{}, "", errors.New("membership_check_unavailable")
	}
	if !membership.Can(m.Role, capability) {
		return auth.ApprovalDevice{}, membership.Member{}, "not_allowed", nil
	}
	return d, m, "", nil
}

// verifySignature checks a base64 DER ECDSA P-256 signature over message's
// SHA-256 with key (SPKI DER), as KIFF verifies a phone's own messages.
func verifySignature(keyDER, message []byte, sigB64 string) bool {
	pub, err := x509.ParsePKIXPublicKey(keyDER)
	if err != nil {
		return false
	}
	k, ok := pub.(*ecdsa.PublicKey)
	if !ok {
		return false
	}
	sig, err := base64.StdEncoding.DecodeString(strings.TrimSpace(sigB64))
	if err != nil || len(sig) == 0 {
		return false
	}
	digest := sha256.Sum256(message)
	return ecdsa.VerifyASN1(k, digest[:], sig)
}

// askedMessage is planque's signed message for a request answering ask,
// built by KIFF from the request's fields: planque.request.v1, planque's
// host as the ask keeps it, the tenant, the method, the uri, the body's
// sha256 and signed_at. A status is a refusal of the request's shape (with
// detail); a nil message with no status is a valid:false answer (detail is
// its reason).
func (h *DeviceVerifyHandler) askedMessage(r *http.Request, tenant, askID, message, window, method, uri, bodySHA, body64, signedAt string) (asks.Ask, []byte, int, string) {
	var body []byte
	if body64 != "" {
		var err error
		// A grant approve is digests and a language tag: a few hundred bytes.
		if body, err = base64.StdEncoding.DecodeString(body64); err != nil || len(body) == 0 || len(body) > maxAskBody || bodySHA != "" {
			return asks.Ask{}, nil, http.StatusBadRequest, "body is the base64 of the body signed, sent in place of body_sha256"
		}
		bodySHA = asks.BodySHA256(body)
	}
	switch {
	case h.asks == nil:
		return asks.Ask{}, nil, http.StatusBadRequest, "asks aren't verified here"
	case message != "" || window != "":
		return asks.Ask{}, nil, http.StatusBadRequest, "a request answering an ask carries its fields, never a message or a window"
	case method != http.MethodPost || !plainPath(uri) || !asks.Matches(asks.GrantApprove, asks.ServicePlanque, method, uri):
		return asks.Ask{}, nil, http.StatusBadRequest, "an ask is answered here only by planque's grant approve, a fresh sign-in or the yes over the account a new one landed on, a plain path"
	case !lowerHex64(bodySHA):
		return asks.Ask{}, nil, http.StatusBadRequest, "body_sha256 is the lowercase hex sha256 of the body signed"
	}
	// The same freshness as KIFF's other device-signed checks.
	at, err := time.Parse(time.RFC3339, signedAt)
	if err != nil || strings.ContainsAny(signedAt, "\n\r") {
		return asks.Ask{}, nil, http.StatusBadRequest, "signed_at is the signature's RFC 3339 time"
	}
	if d := h.now().Sub(at); d > auth.MaxAnswerSkew || d < -auth.MaxAnswerSkew {
		return asks.Ask{}, nil, 0, "signed_at_out_of_range"
	}
	a, err := h.asks.Get(r.Context(), askID, h.now())
	if err != nil || a.Tenant != tenant {
		return asks.Ask{}, nil, 0, asks.ClosedNone
	}
	if a.Service != asks.ServicePlanque {
		return asks.Ask{}, nil, 0, "not_a_planque_ask"
	}
	// The request is this ask's: its body's bytes (body_sha256), or a signed
	// body whose digests are the ask's (body), on the ask's own path. Anything
	// else fails here, so the signature is never checked for a request the ask
	// didn't name.
	if body != nil && !asks.GrantApproveAnswers(a.Path, a.Body, body) || body == nil && bodySHA != a.BodySHA256 || uri != a.Path {
		return asks.Ask{}, nil, 0, "ask_not_this_request"
	}
	msg := strings.Join([]string{"planque.request.v1", "https://" + a.Host, tenant, method, uri, bodySHA, signedAt}, "\n")
	return a, []byte(msg), 0, ""
}

// maxAskBody bounds the approve body planque sends in place of its hash.
const maxAskBody = 4 << 10

// plainPath is a path with no query, fragment, escape, line break or
// anything a server would clean into another path.
func plainPath(p string) bool {
	return strings.HasPrefix(p, "/v1/") && !strings.ContainsAny(p, "?#%\n\r") && pathpkg.Clean(p) == p
}

func lowerHex64(s string) bool {
	if len(s) != 64 {
		return false
	}
	for _, c := range s {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
