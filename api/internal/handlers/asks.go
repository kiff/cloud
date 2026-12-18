package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
)

// AsksHandler serves a computer's asks to its phone (design/add-this-mac.md):
//
//	POST /v1/me/asks                          the computer, signed by its device key: {method, url, body}
//	GET  /v1/me/asks?for=me                   the phone: the asks waiting on it, each with the computer's name
//	GET  /v1/me/asks/{id}                     the computer that asked, or its phone
//	POST /v1/me/asks/{id}/cancel              the computer that asked, signed by its device key
//	POST /v1/me/asks/{id}/decline             the phone, signed with its approval key
//	POST /v1/me/devices/{id}/lift-ask-pause   the phone, signed with its approval key
//
// The phone approves an ask by sending the request itself, signed, with
// Kiff-Ask; KIFF closes it where that signature is checked
// (DeviceSignatureHandler, and the route policy on KIFF's own routes).
type AsksHandler struct {
	store     asks.Store
	hosts     asks.Hosts
	devices   auth.DeviceStore
	sessions  auth.DeveloperSessionStore
	alerts    alert.Notifier
	holds     HoldReader
	phoneOnly PhoneOnlyHolds
	pairings  PairingReader
	now       func() time.Time
	logger    *slog.Logger
}

// NewAsksHandler serves asks kept in store, for the acts on hosts. devices
// reads a computer whose pause is lifted; alerts tells the phone an ask
// waits (nil tells no one: the phone reads its asks when it opens).
func NewAsksHandler(store asks.Store, hosts asks.Hosts, devices auth.DeviceStore, alerts alert.Notifier) *AsksHandler {
	return &AsksHandler{store: store, hosts: hosts, devices: devices, alerts: alerts, now: time.Now, logger: slog.Default()}
}

// WithSessions reads a computer's sessions, to find the phone it approves
// through: only that phone lifts its pause. Without it no pause is lifted.
func (h *AsksHandler) WithSessions(sessions auth.DeveloperSessionStore) *AsksHandler {
	h.sessions = sessions
	return h
}

// HoldReader reads one held call of an account, as KIFF keeps it.
type HoldReader interface {
	Exception(ctx context.Context, tenantID, id string) (mandate.Exception, error)
}

// WithHolds lets an ask name a held call (approve-once): it's taken only
// when the hold is the account's, still held, and can be approved once.
func (h *AsksHandler) WithHolds(holds HoldReader) *AsksHandler {
	h.holds = holds
	return h
}

// PhoneOnlyHolds says whether a held call is one only the phone itself
// answers: a purchase or a sealed fill, which the phone signs over what it
// drew.
type PhoneOnlyHolds interface {
	PhoneOnly(ctx context.Context, tenantID string, e mandate.Exception) (bool, error)
}

// WithPhoneOnly tells an approve-once ask which held calls only the phone
// answers. Without it, no approve-once ask is taken.
func (h *AsksHandler) WithPhoneOnly(p PhoneOnlyHolds) *AsksHandler {
	h.phoneOnly = p
	return h
}

// ChecksPhoneOnly reports whether an approve-once ask can be taken at all:
// KIFF can tell a hold only the phone answers (WithPhoneOnly).
func (h *AsksHandler) ChecksPhoneOnly() bool { return h.phoneOnly != nil }

// PairingReader finds which device's approval paired a computer.
type PairingReader interface {
	ApproverOf(ctx context.Context, tenant string, publicKey []byte) (string, error)
}

// WithPairings lets a computer ask the phone whose approval paired it.
func (h *AsksHandler) WithPairings(p PairingReader) *AsksHandler {
	h.pairings = p
	return h
}

// WithClock reads the time from now, for tests.
func (h *AsksHandler) WithClock(now func() time.Time) *AsksHandler {
	h.now = now
	return h
}

// Register attaches the routes.
func (h *AsksHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("POST /v1/me/asks", h.create)
	mux.HandleFunc("GET /v1/me/asks", h.list)
	mux.HandleFunc("GET /v1/me/asks/{id}", h.get)
	mux.HandleFunc("POST /v1/me/asks/{id}/decline", h.decline)
	mux.HandleFunc("POST /v1/me/asks/{id}/cancel", h.cancel)
	mux.HandleFunc("POST /v1/me/devices/{id}/lift-ask-pause", h.liftPause)
}

// askView is an ask as its phone reads it: the request it would send, and the
// computer's name as the Devices list shows it. The computer reads only its
// status (statusView).
type askView struct {
	ID           string    `json:"id"`
	Status       string    `json:"status"`
	Computer     string    `json:"computer"`
	ComputerName string    `json:"computer_name"`
	Method       string    `json:"method"`
	URL          string    `json:"url"`
	Body         string    `json:"body"`
	BodySHA256   string    `json:"body_sha256"`
	CreatedAt    time.Time `json:"created_at"`
	ExpiresAt    time.Time `json:"expires_at"`
}

type statusView struct {
	ID        string     `json:"id"`
	PhoneName string     `json:"phone_name,omitempty"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
}

// shownStatus is an ask's status as a device reads it: one its phone's
// answer took is still open until that answer ends it.
func shownStatus(a asks.Ask) string {
	if a.Status == asks.StatusAnswering {
		return asks.StatusOpen
	}
	return a.Status
}

func viewOf(a asks.Ask) askView {
	return askView{ID: a.ID, Status: shownStatus(a), Computer: a.Computer, ComputerName: a.ComputerName, Method: a.Method,
		URL: "https://" + a.Host + a.Path, Body: string(a.Body), BodySHA256: a.BodySHA256, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt}
}

func statusOf(a asks.Ask) statusView {
	return statusView{ID: a.ID, Status: shownStatus(a), CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt, EndedAt: a.EndedAt}
}

// device is the caller as a device's session, or false (with the refusal
// written) for anything else.
func deviceCaller(w http.ResponseWriter, r *http.Request) (auth.Identity, bool) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || len(id.DeviceKey) == 0 || id.DeviceID == "" || id.APIKey || id.AgentID != "" {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return auth.Identity{}, false
	}
	return id, true
}

// create takes a computer's ask. Only a computer in phone mode whose phone
// stands asks (auth.Middleware reads it as view once the phone is removed);
// any other caller, a browser sign-in included, is view only.
func (h *AsksHandler) create(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || len(id.DeviceKey) == 0 || id.DeviceID == "" || id.ApprovalMode == auth.ApprovalModeView ||
		id.IsVoice() || !auth.DeviceSigned(r.Context()) {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	computer, err := h.devices.Get(r.Context(), id.DeviceID)
	if err != nil || computer.Tenant != id.Tenant || computer.IsRevoked() || !askingPlatforms[computer.Platform] {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	phone, ok := h.phoneToAsk(r.Context(), id, computer)
	if !ok {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "no_phone_to_ask",
			"detail": "this computer was paired by another computer, or the phone that paired it was removed: pair it again from your phone"})
		return
	}
	var req struct {
		Method string `json:"method"`
		URL    string `json:"url"`
		Body   string `json:"body"`
		// Until, when given, ends the ask sooner: what it asks for (a hold,
		// a draft) expires then. It never makes an ask last longer.
		Until *time.Time `json:"until"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, asks.MaxBody+4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || len(req.Body) > asks.MaxBody {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request",
			"detail": "method, url (https) and body (the request's, as text, at most 64 KB) are required"})
		return
	}
	now := h.now().UTC()
	got, err := h.hosts.Check(strings.ToUpper(req.Method), req.URL)
	if err != nil || req.Method != strings.ToUpper(req.Method) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
			"detail": "a computer asks its phone only for the acts it would send itself: confirming a draft, a Card, a version's switch, going back or live, a trial's install, Coach's tools"})
		return
	}
	// Coach's tools batch: only the account's control server's tools, so the
	// phone is never shown a batch that connects another server.
	if asks.Matches(asks.Batch, got.Service, got.Method, got.Path) && !asks.BatchAskable([]byte(req.Body)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
			"detail": "a batch ask names only the account's control server's tools, each with control: true"})
		return
	}
	if asks.Matches(asks.ApproveOnce, got.Service, got.Method, got.Path) && !h.holdAskable(r.Context(), id.Tenant, got.Path, req.Body, now) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
			"detail": "an approve-once ask names a held call of this account that can still be approved once, and carries no body"})
		return
	}
	// A Coach connection's approval: one of this account's grants, its body the
	// grant's digest and its profile's, hashes only.
	if asks.Matches(asks.GrantApprove, got.Service, got.Method, got.Path) && !asks.GrantApproveAskable(got.Path, id.Tenant, []byte(req.Body)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
			"detail": "a connection's ask names one of this account's grants, and its body is the grant's digest and its profile's: {digest, kiff_profile?: {profile_sha256}}, hashes only, in JCS bytes"})
		return
	}
	expires := now.Add(asks.Lifetime)
	if req.Until != nil {
		if !req.Until.After(now) {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "until is in the past"})
			return
		}
		if req.Until.Before(expires) {
			expires = req.Until.UTC()
		}
	}
	a := asks.Ask{ID: asks.NewID(), Tenant: id.Tenant, Subject: id.Subject, Computer: id.DeviceID, ComputerName: id.DeviceName,
		Phone: phone.ID, Service: got.Service, Method: got.Method, Host: got.Host, Path: got.Path,
		Body: []byte(req.Body), BodySHA256: asks.BodySHA256([]byte(req.Body)), CreatedAt: now, ExpiresAt: expires}
	switch err := h.store.Open(r.Context(), a, now); {
	case errors.Is(err, asks.ErrOpen):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "ask_open",
			"detail": "this computer has an ask waiting on its phone: wait for it, or for it to expire"})
		return
	case errors.Is(err, asks.ErrStaleCapped):
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "asks_stale",
			"detail": "this computer's asks went stale too often within an hour: what it asked about kept changing. It can ask again an hour after the first of them"})
		return
	case errors.Is(err, asks.ErrPaused):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "asks_paused", "phone_name": phone.Name,
			"detail": "three asks were declined, expired or cancelled within an hour: lift the pause on your phone, in Devices"})
		return
	case err != nil:
		h.logger.ErrorContext(r.Context(), "asks: open failed", slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
		return
	}
	// One push per ask, never repeated, and never the request.
	if h.alerts != nil {
		notify := []string{a.Subject}
		h.alerts.Notify(alert.Event{TenantID: a.Tenant, EntityID: a.ID, EntityType: "ask", Outcome: alert.AskWaiting, DecidedAt: now,
			EventID: "ask-waiting:" + a.ID, Notify: &notify, Ask: &alert.Ask{ID: a.ID, Phone: a.Phone, Subject: a.Subject, ExpiresAt: a.ExpiresAt.UTC().Format(time.RFC3339)}})
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": a.ID, "status": asks.StatusOpen, "expires_at": a.ExpiresAt, "phone_name": phone.Name})
}

// list answers the phone the asks waiting on it.
func (h *AsksHandler) list(w http.ResponseWriter, r *http.Request) {
	id, ok := deviceCaller(w, r)
	if !ok {
		return
	}
	if r.URL.Query().Get("for") != "me" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "for=me: a phone reads the asks waiting on it"})
		return
	}
	// A device that approves nothing has no asks waiting on it.
	out := []askView{}
	if !id.ViewOnly() {
		open, err := h.store.OpenFor(r.Context(), id.Tenant, id.DeviceID, h.now())
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
			return
		}
		for _, a := range open {
			out = append(out, viewOf(a))
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"asks": out})
}

// get answers the computer that asked its ask's status, and the phone the
// ask itself. Anyone else, another phone of the person included, finds none.
func (h *AsksHandler) get(w http.ResponseWriter, r *http.Request) {
	id, ok := deviceCaller(w, r)
	if !ok {
		return
	}
	a, err := h.store.Get(r.Context(), r.PathValue("id"), h.now())
	if err != nil && !errors.Is(err, asks.ErrNotFound) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
		return
	}
	switch {
	case err == nil && a.Tenant == id.Tenant && a.Phone == id.DeviceID && !id.ViewOnly():
		writeJSON(w, http.StatusOK, viewOf(a))
	case err == nil && a.Tenant == id.Tenant && a.Computer == id.DeviceID:
		v := statusOf(a)
		if d, derr := h.devices.Get(r.Context(), a.Phone); derr == nil && d.Tenant == a.Tenant {
			v.PhoneName = d.Name
		}
		writeJSON(w, http.StatusOK, v)
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_such_ask"})
	}
}

// approved reports whether the request is the phone's own approval: signed by
// its approval key, or its passkey's assertion. The route policy requires it
// (PhoneApprovalRules); the handler checks again.
func approved(w http.ResponseWriter, r *http.Request, id auth.Identity) bool {
	with, signed := auth.SignedWithFrom(r.Context())
	if id.ViewOnly() || !signed || !with.Critical() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "approval_key_required",
			"detail": "the phone answers an ask with its approval key, behind the fingerprint"})
		return false
	}
	return true
}

// decline ends an ask on the phone. It counts toward the computer's pause.
func (h *AsksHandler) decline(w http.ResponseWriter, r *http.Request) {
	id, ok := deviceCaller(w, r)
	if !ok || !approved(w, r, id) {
		return
	}
	// The phone may say why: "stale" ends a Coach connection's ask whose grant
	// changed after the computer showed it (asks.StatusStale, no miss). No
	// body, or none named, is a decline.
	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) || req.Reason != "" && req.Reason != asks.StatusStale {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "a decline's reason, when given, is \"stale\""})
			return
		}
	}
	end := h.store.Decline
	if req.Reason == asks.StatusStale {
		end = h.store.Stale
	}
	a, err := end(r.Context(), r.PathValue("id"), id.Tenant, id.DeviceID, h.now())
	switch {
	case errors.Is(err, asks.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_such_ask"})
	case errors.Is(err, asks.ErrNotOpen):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "ask_not_open", "status": a.Status})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
	default:
		writeJSON(w, http.StatusOK, statusOf(a))
	}
}

// cancel is the computer withdrawing its own ask, signed with its device key.
// Only the computer that asked cancels it: its phone declines, and another
// device finds no ask. A cancel is final (the phone's answer after it is
// refused) and counts as a miss once: an ask that isn't open can't be
// cancelled again.
func (h *AsksHandler) cancel(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || len(id.DeviceKey) == 0 || id.DeviceID == "" || id.IsVoice() || !auth.DeviceSigned(r.Context()) {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	now := h.now()
	a, err := h.store.Cancel(r.Context(), r.PathValue("id"), id.Tenant, id.DeviceID, now)
	switch {
	case errors.Is(err, asks.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_such_ask"})
	case errors.Is(err, asks.ErrNotOpen):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "ask_not_open", "status": a.Status})
	case err != nil:
		h.logger.ErrorContext(r.Context(), "asks: cancel failed", slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
	default:
		// The phone's alert for it goes: the phone didn't end it, so it can't know.
		if h.alerts != nil {
			notify := []string{a.Subject}
			h.alerts.Notify(alert.Event{TenantID: a.Tenant, EntityID: a.ID, EntityType: "ask", Outcome: alert.AskEnded, DecidedAt: now,
				EventID: "ask-ended:" + a.ID, Notify: &notify, Ask: &alert.Ask{ID: a.ID, Phone: a.Phone, Subject: a.Subject, ExpiresAt: a.ExpiresAt.UTC().Format(time.RFC3339)}})
		}
		writeJSON(w, http.StatusOK, statusOf(a))
	}
}

// liftPause lifts a computer's ask pause, on the person's phone behind the
// fingerprint. The computer must be the person's, and still there, and the
// caller the phone it approves through: another of the person's approving
// devices, a second phone included, is refused.
func (h *AsksHandler) liftPause(w http.ResponseWriter, r *http.Request) {
	id, ok := deviceCaller(w, r)
	if !ok || !approved(w, r, id) {
		return
	}
	if h.devices == nil || h.sessions == nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
		return
	}
	d, err := h.devices.Get(r.Context(), r.PathValue("id"))
	if errors.Is(err, auth.ErrDeviceNotFound) || err == nil && (d.Tenant != id.Tenant || d.Subject != id.Subject || d.IsRevoked()) {
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no such device"})
		return
	}
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
		return
	}
	its, err := h.approvesThrough(r.Context(), id, d.ID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
		return
	}
	if !its {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not_its_phone",
			"detail": "only the phone this computer asks lifts its pause"})
		return
	}
	if err := h.store.LiftPause(r.Context(), id.Tenant, d.ID, h.now()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// approvesThrough reports whether one of computer's live sessions is in phone
// mode and approves through the caller's device.
func (h *AsksHandler) approvesThrough(ctx context.Context, caller auth.Identity, computer string) (bool, error) {
	sessions, err := h.sessions.ListActiveForSubject(ctx, caller.Subject, h.now())
	if err != nil {
		return false, err
	}
	for _, s := range sessions {
		if s.Tenant == caller.Tenant && s.DeviceID == computer && s.ApprovalMode == auth.ApprovalModePhone &&
			s.ApprovesThrough != "" && s.ApprovesThrough == caller.DeviceID && !s.IsRevoked() {
			return true, nil
		}
	}
	return false, nil
}

// holdAskable says whether an approve-once ask may be taken: it carries no
// body at all (the phone reads the hold itself and signs its own answer, so
// a computer's words are never signed), and the hold its path names is this
// account's, still held, and can be approved once. A hold that can't be read
// isn't askable.
func (h *AsksHandler) holdAskable(ctx context.Context, tenant, path, body string, now time.Time) bool {
	if body != "" || h.holds == nil {
		return false
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 5 || parts[3] == "" {
		return false
	}
	e, err := h.holds.Exception(ctx, tenant, parts[3])
	if err != nil {
		if !errors.Is(err, mandate.ErrExceptionNotFound) {
			h.logger.WarnContext(ctx, "asks: reading a held call failed", slog.String("err", err.Error()))
		}
		return false
	}
	// The card exceptions serve the same answer as askable (heldAskable).
	ok, _, err := heldAskable(ctx, tenant, e, now, h.phoneOnly)
	if err != nil {
		h.logger.WarnContext(ctx, "asks: checking a held call failed", slog.String("err", err.Error()))
	}
	return ok
}

// askingPlatforms are the computers that ask a phone: a phone or tablet
// approves on its own screen. tafs on the web (auth.WebPlatform) asks the
// phone that paired it, as a Mac does; the Chrome extension asks none.
var askingPlatforms = map[string]bool{"macos": true, "windows": true, "linux": true, auth.WebPlatform: true}

// askedPlatforms are the phones a computer asks.
var askedPlatforms = map[string]bool{"ios": true, "android": true}

// phoneToAsk is the phone a computer asks: the device whose approval paired
// it (the pairing's approved_by, KIFF's only record of which phone let it
// in), when that device is a phone of the same person, still on the account
// and able to approve. A computer paired by another computer, or whose phone
// was removed, has none.
func (h *AsksHandler) phoneToAsk(ctx context.Context, id auth.Identity, computer auth.ApprovalDevice) (auth.ApprovalDevice, bool) {
	if h.pairings == nil {
		return auth.ApprovalDevice{}, false
	}
	by, err := h.pairings.ApproverOf(ctx, id.Tenant, computer.PublicKey)
	if err != nil {
		if !errors.Is(err, auth.ErrPairingNotFound) {
			h.logger.WarnContext(ctx, "asks: reading a computer's pairing failed", slog.String("err", err.Error()))
		}
		return auth.ApprovalDevice{}, false
	}
	p, err := h.devices.Get(ctx, by)
	if err != nil || p.Tenant != id.Tenant || p.Subject != id.Subject || p.IsRevoked() || !p.HasApprovalKey || !askedPlatforms[p.Platform] {
		return auth.ApprovalDevice{}, false
	}
	return p, true
}
