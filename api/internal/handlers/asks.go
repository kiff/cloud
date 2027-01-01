package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/alert"
	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/signedroutes"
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
	drafts    agentdrafts.Store
	tafs      agents.Store
	signOut   func(ctx context.Context, deviceID string, now time.Time) error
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

// PairingReader finds the pairing that let a computer in.
type PairingReader interface {
	LatestClaimed(ctx context.Context, tenant string, publicKey []byte) (auth.Pairing, error)
}

// WithPairings lets a computer ask the phone whose approval paired it.
func (h *AsksHandler) WithPairings(p PairingReader) *AsksHandler {
	h.pairings = p
	return h
}

// WithDrafts lets an ask name a draft's confirm: it's taken only for a draft
// that waits, at the version it's at, and that this person may confirm
// (draftAskable). Without drafts, no confirm is asked.
func (h *AsksHandler) WithDrafts(drafts agentdrafts.Store, tafs agents.Store) *AsksHandler {
	h.drafts, h.tafs = drafts, tafs
	return h
}

// WithSignOut removes a computer and ends its sessions (DeviceAuthHandler.SignOutDevice): "This wasn't me". Without it
// that answer is a decline alone, and says so.
func (h *AsksHandler) WithSignOut(signOut func(ctx context.Context, deviceID string, now time.Time) error) *AsksHandler {
	h.signOut = signOut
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
	mux.HandleFunc("POST /v1/asks/{id}/came-to", h.cameTo)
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
	// Unpaired is there for a computer no phone paired: the phone says so,
	// and since when it's signed in.
	Unpaired *unpairedView `json:"unpaired,omitempty"`
}

type unpairedView struct {
	Since time.Time `json:"since"`
}

type statusView struct {
	ID        string     `json:"id"`
	PhoneName string     `json:"phone_name,omitempty"`
	Status    string     `json:"status"`
	CreatedAt time.Time  `json:"created_at"`
	ExpiresAt time.Time  `json:"expires_at"`
	EndedAt   *time.Time `json:"ended_at,omitempty"`
	// CameTo is what the act came to, said to the computer that asked alone
	// (asks.CameToAt): none where nobody was to say it.
	CameTo string `json:"came_to,omitempty"`
	// SignedOut: "This wasn't me", and that computer is signed out.
	SignedOut bool `json:"signed_out,omitempty"`
	// OtherPhones are the phones that an ask which ran out may go on to, by
	// its person's own pick: said to the computer that asked alone.
	OtherPhones []otherPhoneView `json:"other_phones,omitempty"`
	// Told is whether any phone was told of the ask: false is "no phone was
	// told", and none is nothing known. To the computer that asked alone.
	Told *bool `json:"told,omitempty"`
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
	v := askView{ID: a.ID, Status: shownStatus(a), Computer: a.Computer, ComputerName: a.ComputerName, Method: a.Method,
		URL: "https://" + a.Host + a.Path, Body: string(a.Body), BodySHA256: a.BodySHA256, CreatedAt: a.CreatedAt, ExpiresAt: a.ExpiresAt}
	if a.UnpairedSince != nil {
		v.Unpaired = &unpairedView{Since: a.UnpairedSince.UTC()}
	}
	return v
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

// create takes a computer's ask: one in phone mode, whose phone stands
// (auth.Middleware reads it as view once the phone is removed), or one signed
// in through the browser, which no phone paired and which asks its person's
// own phone (phoneToAsk). The computer approves nothing either way.
func (h *AsksHandler) create(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || len(id.DeviceKey) == 0 || id.DeviceID == "" ||
		id.IsVoice() || !auth.DeviceSigned(r.Context()) {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	computer, err := h.devices.Get(r.Context(), id.DeviceID)
	if err != nil || computer.Tenant != id.Tenant || computer.IsRevoked() || !askingPlatforms[computer.Platform] {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	phone, since, as, err := h.phoneToAsk(r.Context(), id, computer)
	if errors.Is(err, errPhoneRanOut) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "no_phone_to_ask", "phone_name": h.phoneName(r, phone),
			"detail": "your phone's sign-in has run out: sign in to tafs again on " + phone.Name})
		return
	}
	if errors.Is(err, errPhoneSignedOut) {
		// Adding a phone stands beside it: an app that doesn't read the name goes on so, and that phone can be the one added.
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "no_phone_to_ask", "phone_name": h.phoneName(r, phone), "go_on": auth.GoOnAddPhone,
			"detail": "your phone is signed out: sign in to tafs again on " + phone.Name})
		return
	}
	ok := err == nil
	if !ok && since == nil && id.ApprovalMode == auth.ApprovalModeView {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	if !ok {
		refused := map[string]string{"error": "no_phone_to_ask",
			"detail": "no phone of yours can approve for this computer: add tafs on your phone, or pair this computer with it"}
		if errors.Is(err, errNoPhone) {
			refused["go_on"] = auth.GoOnAddPhone
		}
		writeJSON(w, http.StatusForbidden, refused)
		return
	}
	var req struct {
		Method string `json:"method"`
		URL    string `json:"url"`
		Body   string `json:"body"`
		// Until, when given, ends the ask sooner: what it asks for (a hold,
		// a draft) expires then. It never makes an ask last longer.
		Until *time.Time `json:"until"`
		// Other, when given, sends an ask that ran out to another of its
		// person's phones, the one they picked (asks_other_phone.go).
		Other *struct {
			Ask   string `json:"ask"`
			Phone string `json:"phone"`
		} `json:"other_phone"`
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
		refused := map[string]string{"error": "not_askable",
			"detail": "a computer asks its phone only for the acts it would send itself: confirming a draft, a Card, a version's switch, going back or live, a trial's install, Coach's tools"}
		if word := h.notAsked(r.Context(), id, got); word != "" {
			refused["go_on"] = word
		}
		writeJSON(w, http.StatusBadRequest, refused)
		return
	}
	sum := asks.BodySHA256([]byte(req.Body))
	if req.Other != nil {
		picked, ok, err := h.passedOn(r.Context(), id, req.Other.Ask, req.Other.Phone, asks.Ask{Tenant: id.Tenant, Service: got.Service, Method: got.Method, Host: got.Host, Path: got.Path, BodySHA256: sum})
		signedIn := time.Time{}
		if err == nil && ok {
			signedIn, err = h.signedInSince(r.Context(), id)
		}
		if err != nil {
			h.logger.WarnContext(r.Context(), "asks: finding the phone picked failed", slog.String("err", err.Error()))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
			return
		}
		if !ok {
			cantGoOn(w)
			return
		}
		// Whoever has it in hand never let this computer in: it says who asks.
		phone, since = picked, &signedIn
	}
	// An act the phone's app doesn't say it draws isn't sent to it: its person would be asked for something they can't see.
	act, _ := signedroutes.Of(got.Service, got.Method, got.Path)
	if drawn := act.Ask.DrawnFor(asks.AsTrial([]byte(req.Body))); drawn != "" && !slices.Contains(phone.Draws, drawn) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable", "go_on": auth.GoOnNotYet,
			"detail": "the tafs app on the phone doesn't show this one yet: update it, or do it on the phone"})
		return
	}
	if asks.Matches(asks.Resume, got.Service, got.Method, got.Path) && !asks.ResumeAskable([]byte(req.Body)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable", "detail": "a resume's ask carries no body"})
		return
	}
	if asks.Matches(asks.AnswerHappened, got.Service, got.Method, got.Path) && !asks.AnswerHappenedAskable([]byte(req.Body)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
			"detail": "the answer asked of the phone is No alone: {\"answer\":\"no\"}"})
		return
	}
	if asks.Matches(asks.RemoveTaf, got.Service, got.Method, got.Path) && !asks.RemoveTafAskable([]byte(req.Body)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable", "detail": "a removal's ask carries no body"})
		return
	}
	if asks.Matches(asks.CaseSend, got.Service, got.Method, got.Path) && !asks.CaseSendAskable([]byte(req.Body)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
			"detail": "of a case, the phone is asked to send the reply that stands, by its hash, and nothing else: {\"action\":\"send\",\"reply_sha256\":\"<hex>\"}"})
		return
	}
	// Coach's tools batch: only the account's control server's tools, so the
	// phone is never shown a batch that connects another server.
	if asks.Matches(asks.Batch, got.Service, got.Method, got.Path) && !asks.BatchAskable([]byte(req.Body)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
			"detail": "a batch ask names only the account's control server's tools, each with control: true"})
		return
	}
	if asks.Matches(asks.ApproveOnce, got.Service, got.Method, got.Path) && !h.holdAskable(r.Context(), id.Tenant, got.Path, req.Body, now, phone.DrawsVersions) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
			"detail": "an approve-once ask names a held call of this account that can still be approved once, and carries no body"})
		return
	}
	if asks.Matches(confirmDraft, got.Service, got.Method, got.Path) {
		askable, complete := h.draftAskable(r.Context(), id, got.Path, req.Body, now)
		if !askable {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
				"detail": "a confirm asked names a draft of this account that still waits, at its version, and that you may approve"})
			return
		}
		if !complete {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable", "code": "draft_incomplete",
				"detail": errUnmarked, "words": wordsIn(replyLanguage(r)).CardNotReady()})
			return
		}
	}
	// A Coach connection's approval: one of this account's grants, its body the
	// grant's digest and its profile's, hashes only.
	if asks.Matches(asks.GrantApprove, got.Service, got.Method, got.Path) && !asks.GrantApproveAskable(got.Path, id.Tenant, []byte(req.Body)) {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "not_askable",
			"detail": "a connection's ask names one of this account's grants, and its body is the grant's digest and its profile's, and for a fresh sign-in its list's, or for the account a new one landed on that account's: {digest, kiff_profile?: {profile_sha256}, with_sha256 or landed_sha256?}, hashes only, in JCS bytes"})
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
		Phone: phone.ID, UnpairedSince: since, Moved: as == moved || req.Other != nil && as != unpaired, Service: got.Service, Method: got.Method, Host: got.Host, Path: got.Path,
		Body: []byte(req.Body), BodySHA256: sum, CreatedAt: now, ExpiresAt: expires, Rests: act.Ask.Rests}
	if req.Other != nil {
		a.From, a.Once = req.Other.Ask, isNewPhone(phone, now)
	}
	var wait *asks.WaitError
	switch err := h.store.Open(r.Context(), a, now); {
	case errors.Is(err, asks.ErrOpen):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "ask_open",
			"detail": "this computer has an ask waiting on its phone: wait for it, or for it to expire"})
		return
	case errors.Is(err, asks.ErrWentOn): // since it was read
		cantGoOn(w)
		return
	case errors.Is(err, asks.ErrOpenElsewhere):
		writeJSON(w, http.StatusConflict, map[string]string{"error": "ask_open",
			"detail": "another computer has asked a phone for this already: wait for it, or for it to expire"})
		return
	case errors.Is(err, asks.ErrStaleCapped):
		writeJSON(w, http.StatusTooManyRequests, map[string]string{"error": "asks_stale",
			"detail": "this computer's asks went stale too often within an hour: what it asked about kept changing. It can ask again an hour after the first of them"})
		return
	case errors.As(err, &wait) && wait.Same:
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "asks_wait", "retry_at": wait.Until,
			"detail": "your phone declined or didn't answer this: ask for the same again later, or do it there"})
		return
	case errors.As(err, &wait):
		writeJSON(w, http.StatusTooManyRequests, map[string]any{"error": "asks_wait", "retry_at": wait.Until,
			"detail": "your phone declined or didn't answer the last ask from a computer that isn't paired: ask again later"})
		return
	case errors.Is(err, asks.ErrPaused):
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "asks_paused", "phone_name": h.phoneName(r, phone),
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
	if a.From != "" {
		h.passedNotice(a, computer, phone, now)
	}
	writeJSON(w, http.StatusCreated, map[string]any{"id": a.ID, "status": asks.StatusOpen, "expires_at": a.ExpiresAt, "phone_name": h.phoneName(r, phone)})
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
		says := r.URL.Query()["says"]
		draws := slices.DeleteFunc(signedroutes.DrawnActs(), func(act string) bool { return !slices.Contains(says, act) })
		h.keepSays(r, id.DeviceID, slices.Contains(says, saysWhoAsks), slices.Contains(says, saysHeldVersion), draws)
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

// saysWhoAsks is what a phone names on its reads (says=who_asks) when its app
// tells its person that a computer it never paired is asking.
const saysWhoAsks = "who_asks"

// saysHeldVersion is what it names (says=held_version, beside the other) when
// its app draws a held version a computer asks for, with its Card.
const saysHeldVersion = "held_version"

// keepSays keeps on the phone what its app says it can do with an ask, as this
// read says. Best effort: one not kept leaves the phone as it was.
func (h *AsksHandler) keepSays(r *http.Request, deviceID string, whoAsks, drawsVersions bool, draws []string) {
	d, err := h.devices.Get(r.Context(), deviceID)
	if err != nil || d.SaysWhoAsks == whoAsks && d.DrawsVersions == drawsVersions && slices.Equal(d.Draws, draws) {
		return
	}
	if err := h.devices.SetSays(r.Context(), deviceID, whoAsks, drawsVersions, draws); err != nil {
		h.logger.WarnContext(r.Context(), "asks: what the phone says it can do not kept", slog.String("err", err.Error()))
	}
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
		// One read, since a computer asks this every few seconds: its person's phones hold the one that was asked, unless it's gone.
		phones := h.phonesOf(r.Context(), a.Tenant, a.Subject)
		if i := slices.IndexFunc(phones, func(d auth.ApprovalDevice) bool { return d.ID == a.Phone }); i >= 0 {
			v.PhoneName = askedPhoneName(r, phones[i], phones)
		} else if d, derr := h.devices.Get(r.Context(), a.Phone); derr == nil && d.Tenant == a.Tenant {
			v.PhoneName = d.Name
		}
		v.CameTo, v.Told = a.CameToAt(h.now()), a.Told
		if on, oerr := h.goesOn(r.Context(), a); on || oerr != nil {
			if oerr == nil {
				v.OtherPhones, oerr = h.otherPhoneViews(r, a, phones)
			}
			if oerr != nil {
				h.logger.WarnContext(r.Context(), "asks: a person's other phones couldn't be read", slog.String("err", oerr.Error()))
			}
		}
		writeJSON(w, http.StatusOK, v)
	case err == nil && toldOf(a, id):
		writeJSON(w, http.StatusOK, h.passedViewOf(r.Context(), a))
	default:
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_such_ask"})
	}
}

// cameTo keeps what an ask's act came to, said by the service that acted with the slip KIFF gave it for that one ask
// (asks.Closer.SlipAsk). Whatever kept it from being written is one answer, so nobody learns which.
func (h *AsksHandler) cameTo(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	phone := ""
	if err == nil && !id.IsConnector() {
		if len(id.DeviceKey) == 0 || id.DeviceID == "" || id.ViewOnly() || id.APIKey || id.AgentID != "" {
			err = auth.ErrDeviceNotFound
		}
		phone = id.DeviceID
	}
	if err != nil {
		writeJSON(w, http.StatusForbidden, auth.ViewOnlyRefusal())
		return
	}
	var req struct {
		Slip   string `json:"slip"`
		Status int    `json:"status"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Slip == "" || req.Status < 100 || req.Status > 599 {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request",
			"detail": "slip, and status: the HTTP status the act was answered with"})
		return
	}
	kept, err := asks.Closer{Store: h.store}.SlipAsk(r.Context(), r.PathValue("id"), id.Tenant, phone, req.Slip, req.Status, h.now())
	switch {
	case err != nil:
		h.logger.WarnContext(r.Context(), "asks: keeping what an act came to failed", slog.String("err", err.Error()))
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
	case !kept:
		writeJSON(w, http.StatusConflict, map[string]string{"error": "slip_not_taken"})
	default:
		w.WriteHeader(http.StatusNoContent)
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
	// changed after the computer showed it (asks.StatusStale, no miss);
	// "not_me" declines an unpaired computer's ask and signs that computer
	// out. No body, or none named, is a decline.
	var req struct {
		Reason string `json:"reason"`
	}
	if r.ContentLength != 0 {
		dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
		dec.DisallowUnknownFields()
		if err := dec.Decode(&req); err != nil && !errors.Is(err, io.EOF) || req.Reason != "" && req.Reason != asks.StatusStale && req.Reason != reasonNotMe {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "a decline's reason, when given, is \"stale\" or \"not_me\""})
			return
		}
	}
	phone := id.DeviceID
	if req.Reason == reasonNotMe {
		// Only of a computer no phone paired: one this phone let in is removed
		// in Devices. An ask that can't be read is answered later, never as if
		// it weren't paired.
		asked, err := h.store.Get(r.Context(), r.PathValue("id"), h.now())
		if err != nil && !errors.Is(err, asks.ErrNotFound) {
			h.logger.WarnContext(r.Context(), "asks: reading an ask failed", slog.String("err", err.Error()))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
			return
		}
		if err == nil && asked.Tenant == id.Tenant && asked.Phone == id.DeviceID && asked.UnpairedSince == nil {
			writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "\"not_me\" is for a computer that isn't paired: remove a paired one in Devices"})
			return
		}
		// One that went on to another phone is ended from any phone of its person's: each was told.
		if err == nil && toldOf(asked, id) {
			phone = asked.Phone
		}
	}
	end := h.store.Decline
	if req.Reason == asks.StatusStale {
		end = h.store.Stale
	}
	a, err := end(r.Context(), r.PathValue("id"), id.Tenant, phone, h.now())
	switch {
	case errors.Is(err, asks.ErrNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no_such_ask"})
	case errors.Is(err, asks.ErrNotOpen):
		writeJSON(w, http.StatusConflict, map[string]any{"error": "ask_not_open", "status": a.Status})
	case err != nil:
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
	default:
		v := statusOf(a)
		if req.Reason == reasonNotMe && a.UnpairedSince != nil {
			// Declined first, so nothing of it can be approved while its
			// computer is signed out; and said only once it is. By the ask as
			// the decline ended it: never a computer that asks its own phone.
			if h.signOut == nil {
				h.logger.ErrorContext(r.Context(), "asks: no way to sign a computer out")
			} else if err := h.signOut(r.Context(), a.Computer, h.now()); err != nil {
				h.logger.ErrorContext(r.Context(), "asks: the computer wasn't signed out", slog.String("err", err.Error()))
			} else {
				v.SignedOut = true
			}
		}
		writeJSON(w, http.StatusOK, v)
	}
}

// reasonNotMe is the phone's "This wasn't me".
const reasonNotMe = "not_me"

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
		// One that went on to another phone is said by its store (asks.Telling), however it ends.
		if h.alerts != nil && a.From == "" {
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
	its, pause, err := h.AsksOfThis(r.Context(), id, d)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
		return
	}
	if !its {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "not_its_phone",
			"detail": "only the phone this computer asks lifts its pause"})
		return
	}
	if err := h.store.LiftPause(r.Context(), id.Tenant, pause, h.now()); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "ask_unavailable"})
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// AsksOfThis reports whether computer, one of the caller's own, asks the caller's phone, and the pause that holds its asks:
// its own, whichever phone it asks, or for one nobody paired its person's. That phone lifts them, and Devices offers it
// the lift.
func (h *AsksHandler) AsksOfThis(ctx context.Context, caller auth.Identity, computer auth.ApprovalDevice) (its bool, pause string, err error) {
	if computer.ID == caller.DeviceID || !askingPlatforms[computer.Platform] || computer.Tenant != caller.Tenant || computer.Subject != caller.Subject || computer.IsRevoked() {
		return false, "", nil
	}
	p, as, err := h.phoneOf(ctx, computer)
	if errors.Is(err, errNoPhone) || errors.Is(err, errPhoneRanOut) {
		return false, "", nil
	}
	if err != nil || p.ID != caller.DeviceID {
		return false, "", err
	}
	if as == unpaired {
		return true, asks.UnpairedPause(caller.Subject), nil
	}
	return true, computer.ID, nil
}

// confirmDraft is the askable route that confirms a draft.
var confirmDraft = []asks.Route{{Service: asks.ServiceKIFF, Method: http.MethodPost, Path: "/v1/me/agent-drafts/{id}/confirm"}}

// draftAskable says whether a draft's confirm may be asked: the draft its
// path names is this account's, still waits, is at the version the body
// names, and is this person's to confirm by the rules the confirm itself is
// held to (cards.manage; an editor, only a taf they made). One that can't be
// read isn't askable. complete is that it lacks nothing its person's own session says first (Unmarked): the phone would draw
// it short, and its yes be refused. When its taf works is never among that: a draft may say nothing of it. The phone's confirm is held to all of it again.
func (h *AsksHandler) draftAskable(ctx context.Context, id auth.Identity, path, body string, now time.Time) (askable, complete bool) {
	parts := strings.Split(strings.Trim(path, "/"), "/")
	var named struct {
		Version string `json:"version"`
	}
	if h.drafts == nil || len(parts) != 5 || json.Unmarshal([]byte(body), &named) != nil || named.Version == "" || !can(id, membership.CapCardsManage) {
		return false, false
	}
	d, err := h.drafts.Get(ctx, id.Tenant, parts[3])
	if err != nil {
		if !errors.Is(err, agentdrafts.ErrNotFound) {
			h.logger.WarnContext(ctx, "asks: reading a draft failed", slog.String("err", err.Error()))
		}
		return false, false
	}
	if d.TenantID != id.Tenant || d.Version != named.Version || !now.Before(d.ExpiresAt) || d.Status != agentdrafts.Draft && d.Status != agentdrafts.Trying {
		return false, false
	}
	ok, err := mayChangeTafs(ctx, h.tafs, id, id.Tenant, d.AgentID)
	if err != nil {
		h.logger.WarnContext(ctx, "asks: reading who made a taf failed", slog.String("err", err.Error()))
	}
	return ok && err == nil, !d.Unmarked()
}

// holdAskable says whether an approve-once ask may be taken: it carries no
// body at all (the phone reads the hold itself and signs its own answer, so
// a computer's words are never signed), and the hold its path names is this
// account's, still held, and can be approved once. A hold that can't be read
// isn't askable.
func (h *AsksHandler) holdAskable(ctx context.Context, tenant, path, body string, now time.Time, drawsVersions bool) bool {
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
	ok, _, err := heldAskable(ctx, tenant, e, now, h.phoneOnly, func() bool { return drawsVersions })
	if err != nil {
		h.logger.WarnContext(ctx, "asks: checking a held call failed", slog.String("err", err.Error()))
	}
	return ok
}

// askingPlatforms are the computers that ask a phone: a phone or tablet
// approves on its own screen. tafs on the web (auth.WebPlatform) asks the
// phone that paired it, as a Mac does; the Chrome extension asks none.
var askingPlatforms = map[string]bool{"macos": true, "windows": true, "linux": true, auth.WebPlatform: true}

// errNoPhone: no phone of theirs approves for this computer, as read; any other error of phoneToAsk is that it wasn't read.
var errNoPhone = errors.New("no phone to ask")

// errPhoneSignedOut is errNoPhone where the computer's own phone is only signed out (auth.PhoneSignedOut): that phone is named.
var errPhoneSignedOut = fmt.Errorf("its phone is signed out: %w", errNoPhone)

// errPhoneRanOut: the computer's own phone has to sign in again (auth.PhoneRanOut).
var errPhoneRanOut = errors.New("its phone's sign-in ran out")

// GoOn says how a device goes on with an act that KIFF refused for want of a signature (auth.GoOn).
func (h *AsksHandler) GoOn(ctx context.Context, id auth.Identity, method, path string, signed bool) string {
	act, ok := signedroutes.Of(signedroutes.ServiceKIFF, method, path)
	if !ok {
		return ""
	}
	return h.goOn(ctx, id, act, method, path, signed)
}

// GoOnChecked says the same of a request that tafs cloud or the gateway had KIFF check (auth.GoOnChecked): from the one table,
// so neither keeps a copy of it.
func (h *AsksHandler) GoOnChecked(ctx context.Context, id auth.Identity, method, path string) string {
	return h.goOn(ctx, id, signedroutes.Checked(method, path), method, path, false)
}

// notAsked says how a device goes on with an act that no computer asks its phone for: with its own key, on the phone, or by
// adding one. A service that has KIFF check its signatures is read as that check reads it (signedroutes.Checked): an act of
// its that nobody has named here is done on the phone. Nothing for a request that names no act of KIFF's, or another host.
func (h *AsksHandler) notAsked(ctx context.Context, id auth.Identity, got asks.Request) string {
	if got.Service == "" {
		return ""
	}
	act, ok := signedroutes.Of(got.Service, got.Method, got.Path)
	if !ok && (got.Service == asks.ServiceTafs || got.Service == asks.ServiceGateway) {
		act, ok = signedroutes.Checked(got.Method, got.Path), true
	}
	if !ok {
		return ""
	}
	word := h.goOn(ctx, id, act, got.Method, got.Path, false)
	if word == auth.GoOnAsk || word == auth.GoOnNotYet {
		return "" // it was just refused: asking is no way on
	}
	return word
}

func (h *AsksHandler) goOn(ctx context.Context, id auth.Identity, act signedroutes.Route, method, path string, signed bool) string {
	if id.IsVoice() {
		return ""
	}
	// Its device key signs these, unless it just did and was refused for something else: a computer whose phone is gone.
	byDevice := act.By == signedroutes.ByDevice || !id.ViewOnly() && (act.By == signedroutes.ByApprover || act.By == signedroutes.ByEither)
	if byDevice && !signed || !id.ViewOnly() && (len(id.ApprovalKey) > 0 || id.ApprovalMode == auth.ApprovalModePasskey) {
		return auth.GoOnSign
	}
	computer, err := h.devices.Get(ctx, id.DeviceID)
	if err != nil || computer.Tenant != id.Tenant || computer.IsRevoked() || !askingPlatforms[computer.Platform] {
		return ""
	}
	phone, _, _, err := h.phoneToAsk(ctx, id, computer)
	switch {
	case errors.Is(err, errNoPhone):
		return auth.GoOnAddPhone
	case err != nil:
		return ""
	case act.Ask.Is(signedroutes.AskOwn):
		return ""
	case !act.Ask.Is(signedroutes.AskYes):
		return auth.GoOnOnPhone
	case act.Service == asks.ServiceKIFF && asks.Matches(asks.ApproveOnce, asks.ServiceKIFF, method, path) && !h.holdAskable(ctx, id.Tenant, path, "", h.now().UTC(), phone.DrawsVersions):
		return auth.GoOnOnPhone
	case act.Ask.Drawn != "" && !slices.Contains(phone.Draws, act.Ask.Drawn):
		return auth.GoOnNotYet
	}
	return auth.GoOnAsk
}

// asksAs is how a computer stands to the phone it asks.
type asksAs int

const (
	// unpaired: nobody paired the computer (a browser sign-in).
	unpaired asksAs = iota
	// moved: the phone that paired it can't answer, and another of its person's does.
	moved
	// itsOwn: the phone paired it, or has said yes to it since.
	itsOwn
)

// phoneOf is the phone computer asks, and how it stands to it. The one that paired it (the pairing's approved_by, KIFF's only
// record of which phone let it in) or that has said yes to it since, as long as that phone can answer; where it was removed or
// signed out, and for a computer nobody paired, its person's own (auth.AskedPhones.Own). A computer that another computer paired
// has none, and neither has one whose person has no phone that can answer: errNoPhone, or errPhoneSignedOut with the one to sign in on.
func (h *AsksHandler) phoneOf(ctx context.Context, computer auth.ApprovalDevice) (p auth.ApprovalDevice, as asksAs, err error) {
	if h.pairings == nil || h.sessions == nil {
		return p, unpaired, errors.New("asks: no pairing or session store")
	}
	var signedOut *auth.ApprovalDevice
	phones, now := auth.AskedPhones{Devices: h.devices, Sessions: h.sessions}, h.now()
	pairing, err := h.pairings.LatestClaimed(ctx, computer.Tenant, computer.PublicKey)
	if err != nil && !errors.Is(err, auth.ErrPairingNotFound) {
		return p, unpaired, fmt.Errorf("a computer's pairing: %w", err)
	}
	if err == nil {
		as = moved
		p, err = h.devices.Get(ctx, pairing.ApprovedBy)
		if err != nil && !errors.Is(err, auth.ErrDeviceNotFound) {
			return auth.ApprovalDevice{}, moved, fmt.Errorf("a computer's phone: %w", err)
		}
		if err != nil || !auth.AskedPlatforms[p.Platform] || p.Tenant != computer.Tenant || p.Subject != computer.Subject {
			return auth.ApprovalDevice{}, moved, errNoPhone
		}
		// A phone that said yes since is the computer's now: the one before it, come back, is asked no more.
		since, at, err := h.store.AnsweredBy(ctx, computer.Tenant, computer.ID)
		if err != nil && !errors.Is(err, asks.ErrNotFound) {
			return auth.ApprovalDevice{}, moved, err
		}
		if err == nil && pairing.ClaimedAt != nil && at.After(*pairing.ClaimedAt) {
			q, err := h.devices.Get(ctx, since)
			if err != nil && !errors.Is(err, auth.ErrDeviceNotFound) {
				return auth.ApprovalDevice{}, moved, fmt.Errorf("a computer's phone: %w", err)
			}
			if err == nil {
				p = q
			}
		}
		stands, err := phones.Stands(ctx, p, computer.Tenant, computer.Subject, now)
		if err != nil || stands == auth.PhoneAnswers {
			return p, itsOwn, err
		}
		if stands == auth.PhoneRanOut {
			return p, itsOwn, errPhoneRanOut
		}
		if stands == auth.PhoneSignedOut {
			its := p
			signedOut = &its
		}
	}
	if as == unpaired {
		// The phone its person picked for it, once that phone said yes.
		p, picked, err := h.pickedBefore(ctx, phones, computer, now)
		if err != nil || picked {
			return p, as, err
		}
	}
	p, err = phones.Own(ctx, computer.Tenant, computer.Subject, now)
	if errors.Is(err, auth.ErrNoPhoneAnswers) {
		if signedOut != nil {
			return *signedOut, as, errPhoneSignedOut
		}
		err = errNoPhone
	}
	return p, as, err
}

// pickedBefore is the phone that computer, which nobody paired, asks since its person picked it and it said yes, while it can answer.
func (h *AsksHandler) pickedBefore(ctx context.Context, phones auth.AskedPhones, computer auth.ApprovalDevice, now time.Time) (auth.ApprovalDevice, bool, error) {
	id, _, err := h.store.AnsweredBy(ctx, computer.Tenant, computer.ID)
	if errors.Is(err, asks.ErrNotFound) {
		return auth.ApprovalDevice{}, false, nil
	}
	if err != nil {
		return auth.ApprovalDevice{}, false, err
	}
	d, err := h.devices.Get(ctx, id)
	if errors.Is(err, auth.ErrDeviceNotFound) {
		return auth.ApprovalDevice{}, false, nil
	}
	if err != nil {
		return auth.ApprovalDevice{}, false, fmt.Errorf("a computer's phone: %w", err)
	}
	stands, err := phones.Stands(ctx, d, computer.Tenant, computer.Subject, now)
	if err != nil || stands != auth.PhoneAnswers || !d.SaysWhoAsks {
		return auth.ApprovalDevice{}, false, err
	}
	return d, true, nil
}

// phoneToAsk is phoneOf for the calling computer. One that asks a phone that never paired it says since when it's signed in: that
// phone says who asks, and takes "This wasn't me". A paired computer that only views asks nobody.
func (h *AsksHandler) phoneToAsk(ctx context.Context, id auth.Identity, computer auth.ApprovalDevice) (auth.ApprovalDevice, *time.Time, asksAs, error) {
	p, as, err := h.phoneOf(ctx, computer)
	if err != nil && !errors.Is(err, errNoPhone) && !errors.Is(err, errPhoneRanOut) {
		h.logger.WarnContext(ctx, "asks: finding a computer's phone failed", slog.String("err", err.Error()))
		return auth.ApprovalDevice{}, nil, as, err
	}
	if as != unpaired && id.ApprovalMode == auth.ApprovalModeView && !id.PhoneAway {
		return auth.ApprovalDevice{}, nil, as, errNoPhone
	}
	if as == itsOwn || err != nil && as == moved {
		return p, nil, as, err
	}
	since, serr := h.signedInSince(ctx, id)
	if serr != nil {
		h.logger.WarnContext(ctx, "asks: reading a computer's session failed", slog.String("err", serr.Error()))
		return auth.ApprovalDevice{}, nil, as, serr
	}
	return p, &since, as, err
}

// AsksForVersions says whether the phone the calling computer asks draws a held
// version of a taf (ApprovalDevice.DrawsVersions): what the card exceptions
// serve as askable to that computer. A caller that asks no phone has none.
func (h *AsksHandler) AsksForVersions(ctx context.Context, id auth.Identity) bool {
	if len(id.DeviceKey) == 0 || id.DeviceID == "" || id.IsVoice() {
		return false
	}
	computer, err := h.devices.Get(ctx, id.DeviceID)
	if err != nil || computer.Tenant != id.Tenant || computer.IsRevoked() || !askingPlatforms[computer.Platform] {
		return false
	}
	phone, _, _, err := h.phoneToAsk(ctx, id, computer)
	return err == nil && phone.DrawsVersions
}

// signedInSince is when the calling computer's session began.
func (h *AsksHandler) signedInSince(ctx context.Context, id auth.Identity) (time.Time, error) {
	if h.sessions == nil {
		return time.Time{}, errors.New("no session store")
	}
	sessions, err := h.sessions.ListActiveForSubject(ctx, id.Subject, h.now())
	if err != nil {
		return time.Time{}, err
	}
	for _, s := range sessions {
		if s.ID == id.DeviceSessionID && s.Tenant == id.Tenant && s.DeviceID == id.DeviceID {
			return s.CreatedAt, nil
		}
	}
	return time.Time{}, errors.New("no live session of this computer")
}
