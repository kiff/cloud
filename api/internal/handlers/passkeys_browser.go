package handlers

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/notify"
	"github.com/kiff/cloud/api/internal/personlang"
	"github.com/kiff/cloud/api/internal/words"
)

// A passkey added in a browser on kiff.dev (the Account page's "Add a
// passkey"), for an owner or admin who doesn't use the tafs app. Registering
// a passkey gives approval authority, so an add needs, besides a sign-in
// within auth.StepUpWindow:
//
//   - one of the person's own account passkeys signing the add request, when
//     they have one (the passkey path);
//   - else, only when nobody on the account can sign (no owner or admin with
//     an approval key or an account passkey), a code sent to the account's
//     own email (the email path). A passkey added so is held: it approves
//     nothing for auth.PasskeyEmailHold, any owner or admin can remove it
//     meanwhile, and the email that tells of it carries a link that cancels
//     it, once.
//
// A person whose only key is a phone's approval key adds a passkey from the
// tafs app (POST /v1/me/passkeys), as does anyone when another owner or admin
// can sign: neither is sent a code. Every add is audited and emailed to the
// person and every other owner and admin before it can approve anything. At
// most one add a day per person and three per account.
//
//	POST   /v1/me/passkeys/browser/start      the flow: the challenge, and the path (a code sent on the email path)
//	POST   /v1/me/passkeys/browser            the add: the creation's response, the flow, and the code or the approval
//	GET    /v1/account/passkeys/held          the account's held passkeys (owners and admins)
//	DELETE /v1/account/passkeys/held/{id}     remove one in its hold (owners and admins)
//	POST   /v1/passkeys/cancel                the cancel link: removes the one held passkey it names, once (no sign-in)

// BrowserPasskeysHandler serves a browser's passkey adds.
type BrowserPasskeysHandler struct {
	passkeys   auth.PasskeyStore
	flows      auth.BrowserFlows
	devices    auth.DeviceStore
	members    browserPasskeyMembers
	stepUp     *auth.StepUp
	emails     deviceEmails
	notices    notify.MembershipNotifier
	tenants    deviceTenants
	signed     auth.SignedRequests
	rp         auth.RelyingParty
	appBaseURL string
	clock      func() time.Time
	logger     *slog.Logger
}

// browserPasskeyMembers is what the adds read of the account's people, and
// how they audit.
type browserPasskeyMembers interface {
	List(ctx context.Context, tenantID string) ([]membership.Member, error)
	RecordPasskeyAdded(ctx context.Context, tenantID string, actor membership.Actor, keyID, by string, holdUntil *time.Time) error
	RecordPasskeyCancelled(ctx context.Context, tenantID string, actor membership.Actor, owner, keyID, how string) error
}

// BrowserPasskeysDeps are the handler's stores and senders. Each is
// required: a handler missing one isn't mounted (Register).
type BrowserPasskeysDeps struct {
	Passkeys   auth.PasskeyStore
	Flows      auth.BrowserFlows
	Devices    auth.DeviceStore
	Members    browserPasskeyMembers
	StepUp     *auth.StepUp
	Emails     deviceEmails
	Notices    notify.MembershipNotifier
	Tenants    deviceTenants
	Signed     auth.SignedRequests
	AppBaseURL string
	Logger     *slog.Logger
	// RP is the relying party and origin the browser's ceremonies must
	// name; auth.OpsRelyingParty (kiff.dev, https://app.kiff.dev) when empty.
	RP auth.RelyingParty
	// Clock is time.Now when nil.
	Clock func() time.Time
}

// NewBrowserPasskeysHandler wires the handler.
func NewBrowserPasskeysHandler(d BrowserPasskeysDeps) *BrowserPasskeysHandler {
	h := &BrowserPasskeysHandler{passkeys: d.Passkeys, flows: d.Flows, devices: d.Devices, members: d.Members, stepUp: d.StepUp,
		emails: d.Emails, notices: d.Notices, tenants: d.Tenants, signed: d.Signed, rp: d.RP,
		appBaseURL: strings.TrimRight(d.AppBaseURL, "/"), clock: d.Clock, logger: d.Logger}
	if h.rp.ID == "" {
		h.rp = auth.OpsRelyingParty
	}
	if h.clock == nil {
		h.clock = time.Now
	}
	if h.logger == nil {
		h.logger = slog.New(slog.NewTextHandler(io.Discard, nil))
	}
	return h
}

func (h *BrowserPasskeysHandler) ready() bool {
	return h != nil && h.passkeys != nil && h.flows != nil && h.devices != nil && h.members != nil && h.stepUp != nil &&
		h.emails != nil && h.notices != nil && h.signed != nil && h.appBaseURL != ""
}

// RegisterAuthenticated mounts the signed-in routes.
func (h *BrowserPasskeysHandler) RegisterAuthenticated(mux *http.ServeMux) {
	if !h.ready() {
		return
	}
	mux.HandleFunc("POST /v1/me/passkeys/browser/start", h.start)
	mux.HandleFunc("POST /v1/me/passkeys/browser", h.add)
	mux.HandleFunc("GET /v1/account/passkeys/held", h.listHeld)
	mux.HandleFunc("DELETE /v1/account/passkeys/held/{id}", h.removeHeld)
}

// RegisterPublic mounts the cancel link's route, which needs no sign-in: its
// token is the proof, and it can only remove the one held passkey it names.
func (h *BrowserPasskeysHandler) RegisterPublic(mux *http.ServeMux) {
	if !h.ready() {
		return
	}
	mux.HandleFunc("POST /v1/passkeys/cancel", h.cancel)
}

// refuse answers a refusal in the person's words.
func refusePasskey(w http.ResponseWriter, status int, code, message string) {
	writeJSON(w, status, map[string]string{"error": code, "message": message})
}

// person is the caller, when it's a person signed in on kiff.dev: a session,
// not a key, an agent or a device's session.
func browserPerson(r *http.Request) (auth.Identity, bool) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || id.Method != auth.MethodSession || id.APIKey || id.AgentID != "" || id.DeviceID != "" || len(id.DeviceKey) > 0 {
		return auth.Identity{}, false
	}
	return id, id.Tenant != "" && id.Subject != ""
}

func (h *BrowserPasskeysHandler) lang(ctx context.Context, tenantID, subject string) (words.Lang, words.PasskeyBrowser) {
	lang := words.EN
	if h.tenants != nil {
		if t, err := h.tenants.Get(ctx, tenantID); err == nil {
			lang = personlang.Of(t, subject)
		}
	}
	lang = words.PasskeyBrowserLang(lang)
	return lang, words.PasskeyBrowserFor(lang)
}

// pageWords are the words for what start and add answer: in the language of
// the page that asked (Accept-Language, as kiff.dev's dashboard sends its
// own), so a refusal never reads in another language than the page around
// it; with none named, the person's. The emails stay in the person's.
func (h *BrowserPasskeysHandler) pageWords(r *http.Request, id auth.Identity) words.PasskeyBrowser {
	if lang, ok := words.PasskeyBrowserPageLang(r.Header.Get("Accept-Language")); ok {
		return words.PasskeyBrowserFor(lang)
	}
	_, pw := h.lang(r.Context(), id.Tenant, id.Subject)
	return pw
}

// checked is what start and add both check before anything else: a person
// on kiff.dev, an owner or admin, signed in within the step-up window, under
// the day limits. It answers the refusal itself and false when one applies.
func (h *BrowserPasskeysHandler) checked(w http.ResponseWriter, r *http.Request) (auth.Identity, words.PasskeyBrowser, int, bool) {
	id, ok := browserPerson(r)
	if !ok {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "browser_session_required"})
		return id, words.PasskeyBrowser{}, 0, false
	}
	pw := h.pageWords(r, id)
	if !id.ManagesAccount() {
		refusePasskey(w, http.StatusForbidden, "admins_only", pw.AdminsOnly)
		return id, pw, 0, false
	}
	age, err := h.stepUp.Check(r.Context(), id)
	if err != nil {
		refusePasskey(w, http.StatusForbidden, "reauth_required", pw.SignInAgain)
		return id, pw, 0, false
	}
	person, account, err := h.passkeys.BrowserAdds(r.Context(), id.Tenant, id.Subject, h.clock().Add(-24*time.Hour))
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "could not read the passkeys"})
		return id, pw, 0, false
	}
	if person >= 1 {
		refusePasskey(w, http.StatusTooManyRequests, "day_limit", pw.DayLimit)
		return id, pw, 0, false
	}
	if account >= 3 {
		refusePasskey(w, http.StatusTooManyRequests, "account_day_limit", pw.AccountLimit)
		return id, pw, 0, false
	}
	return id, pw, age, true
}

// path is how this person's add is approved, or the refusal: the passkey path
// when they have an account passkey that approves now; a refusal when their
// only key is a phone's, or when another owner or admin can sign; else the
// email path. A store that can't be read refuses.
func (h *BrowserPasskeysHandler) path(ctx context.Context, id auth.Identity) (string, string, error) {
	now := h.clock()
	signs := func(subject string) (passkey, phone bool, err error) {
		keys, err := h.passkeys.ListForPerson(ctx, id.Tenant, subject)
		if err != nil {
			return false, false, err
		}
		for _, k := range keys {
			if k.DeviceID == "" && k.Approves(now) {
				passkey = true
			}
		}
		devices, err := h.devices.ListActive(ctx, id.Tenant, subject)
		if err != nil {
			return false, false, err
		}
		for _, d := range devices {
			if d.HasApprovalKey && !d.IsRevoked() {
				phone = true
			}
		}
		return passkey, phone, nil
	}
	passkey, phone, err := signs(id.Subject)
	if err != nil {
		return "", "", err
	}
	if passkey {
		return auth.BrowserFlowPasskey, "", nil
	}
	if phone {
		return "", "use_phone", nil
	}
	members, err := h.members.List(ctx, id.Tenant)
	if err != nil {
		return "", "", err
	}
	for _, m := range members {
		if m.Subject == id.Subject || !m.Active() || !membership.Can(m.Role, membership.CapKeysManage) {
			continue
		}
		p, ph, err := signs(m.Subject)
		if err != nil {
			return "", "", err
		}
		if p || ph {
			return "", "ask_admin", nil
		}
	}
	return auth.BrowserFlowEmail, "", nil
}

func (h *BrowserPasskeysHandler) refusePath(w http.ResponseWriter, pw words.PasskeyBrowser, why string) {
	switch why {
	case "use_phone":
		refusePasskey(w, http.StatusConflict, "use_phone", pw.UsePhone)
	default:
		refusePasskey(w, http.StatusConflict, "ask_admin", pw.AskAdmin)
	}
}

// start serves POST /v1/me/passkeys/browser/start: the flow id (the browser
// keeps it; KIFF keeps its hash), the challenge's issued_at and digest, and
// the path. On the email path a code goes to the account's own email.
func (h *BrowserPasskeysHandler) start(w http.ResponseWriter, r *http.Request) {
	id, pw, _, ok := h.checked(w, r)
	if !ok {
		return
	}
	path, why, err := h.path(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "could not read who can approve"})
		return
	}
	if why != "" {
		h.refusePath(w, pw, why)
		return
	}
	flowID, err := auth.NewBrowserFlowID()
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not start"})
		return
	}
	now := h.clock().UTC()
	f := auth.BrowserFlow{FlowHash: auth.BrowserFlowHash(flowID), Tenant: id.Tenant, Subject: id.Subject,
		IssuedAt: now.Format(time.RFC3339), Path: path, ExpiresAt: now.Add(auth.BrowserFlowTTL)}
	var code, to string
	if path == auth.BrowserFlowEmail {
		// At most BrowserCodesADay codes a day: each opens five tries, so this
		// bounds the guesses and the mail.
		sent, err := h.flows.CodesSent(r.Context(), id.Tenant, id.Subject, h.clock().Add(-24*time.Hour))
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "could not read the codes sent"})
			return
		}
		if sent >= auth.BrowserCodesADay {
			refusePasskey(w, http.StatusTooManyRequests, "code_limit", pw.CodeLimit)
			return
		}
		// Only the account's own email, as the sign-in provider holds it:
		// never an address from the request.
		to, err = h.emails.EmailForSubject(r.Context(), id.Subject)
		if err != nil || strings.TrimSpace(to) == "" {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "could not read the account's email"})
			return
		}
		if code, err = auth.NewBrowserCode(); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not start"})
			return
		}
		f.CodeHash = auth.BrowserCodeHash(f.FlowHash, code)
	}
	if err := h.flows.Start(r.Context(), f); errors.Is(err, auth.ErrBrowserCodeCap) {
		refusePasskey(w, http.StatusTooManyRequests, "code_limit", pw.CodeLimit)
		return
	} else if err != nil {
		h.logger.ErrorContext(r.Context(), "passkeys browser: start failed", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not start"})
		return
	}
	if code != "" {
		// The email is in the person's language, whatever the page's is.
		lang, mw := h.lang(r.Context(), id.Tenant, id.Subject)
		n := notify.AccountNotice{Subject: mw.CodeSubject, Body: mw.Code(code) + "\n\n" + mw.CodeNotYou, Lang: lang}
		if err := h.notices.AccountNotice(context.WithoutCancel(r.Context()), to, n); err != nil {
			// The code, the flow and the address are never logged.
			h.logger.WarnContext(r.Context(), "passkeys browser: code email failed", slog.String("tenant", id.Tenant))
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "could not send the code"})
			return
		}
	}
	challenge := sha256.Sum256(auth.RegistrationMessage(id.Tenant, id.Subject, f.IssuedAt))
	userID := sha256.Sum256([]byte(id.Tenant + "\n" + id.Subject))
	exclude := []string{}
	if keys, err := h.passkeys.ListForPerson(r.Context(), id.Tenant, id.Subject); err == nil {
		for _, k := range keys {
			exclude = append(exclude, base64.RawURLEncoding.EncodeToString(k.ID))
		}
	}
	out := map[string]any{"flow_id": flowID, "account": id.Tenant, "issued_at": f.IssuedAt, "challenge": base64.RawURLEncoding.EncodeToString(challenge[:]),
		"path": path, "rp_id": h.rp.ID, "user_id": base64.RawURLEncoding.EncodeToString(userID[:]), "exclude": exclude,
		"expires_at": f.ExpiresAt.Format(time.RFC3339)}
	if path == auth.BrowserFlowPasskey {
		out["message"] = pw.ApproveWithOne
	}
	writeJSON(w, http.StatusOK, out)
}

// add serves POST /v1/me/passkeys/browser: the creation's response for the
// flow, with the code (email path) or the person's passkey signing this
// request in auth.PasskeyAssertionHeader (passkey path).
func (h *BrowserPasskeysHandler) add(w http.ResponseWriter, r *http.Request) {
	id, pw, age, ok := h.checked(w, r)
	if !ok {
		return
	}
	raw, err := io.ReadAll(http.MaxBytesReader(w, r.Body, 16<<10))
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	var req struct {
		FlowID            string `json:"flow_id"`
		Code              string `json:"code"`
		Name              string `json:"name"`
		ClientDataJSON    string `json:"client_data_json"`
		AttestationObject string `json:"attestation_object"`
	}
	dec := json.NewDecoder(strings.NewReader(string(raw)))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.FlowID == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	name, nameOK := cleanDeviceName(req.Name)
	if !nameOK || name == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_name", "message": "name is 1 to 64 characters, without control characters"})
		return
	}
	now := h.clock()
	// The passkey path: the person's own account passkey approves exactly
	// this request, once (as /ops's money writes are approved).
	header := r.Header.Get(auth.PasskeyAssertionHeader)
	if header != "" {
		sum := sha256.Sum256(raw)
		used, until, err := auth.VerifyOpsPasskey(r.Context(), h.passkeys, h.rp, id, r.Method, r.URL.RequestURI(), hex.EncodeToString(sum[:]), header, now)
		if err != nil {
			refusePasskey(w, http.StatusForbidden, "approval_required", pw.ApproveWithOne)
			return
		}
		if fresh, err := h.signed.Use(r.Context(), used, now, until); err != nil || !fresh {
			refusePasskey(w, http.StatusForbidden, "approval_required", pw.ApproveWithOne)
			return
		}
	}
	f, err := h.flows.Take(r.Context(), auth.BrowserFlowHash(req.FlowID), id.Tenant, id.Subject, strings.TrimSpace(req.Code), now)
	switch {
	case errors.Is(err, auth.ErrBrowserFlowCode):
		refusePasskey(w, http.StatusForbidden, "code_wrong", pw.CodeWrong)
		return
	case errors.Is(err, auth.ErrBrowserFlowSpent):
		refusePasskey(w, http.StatusForbidden, "code_spent", pw.CodeSpent)
		return
	case err != nil:
		refusePasskey(w, http.StatusConflict, "flow_gone", pw.FlowGone)
		return
	}
	// The flow's path, decided again now: a passkey path needs the
	// approval it names; an email path holds only while nobody can sign.
	path, why, err := h.path(r.Context(), id)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "could not read who can approve"})
		return
	}
	switch {
	case f.Path == auth.BrowserFlowPasskey && header == "":
		refusePasskey(w, http.StatusForbidden, "approval_required", pw.ApproveWithOne)
		return
	case f.Path == auth.BrowserFlowEmail && header != "":
		// A code flow takes no approval in place of its code.
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	case f.Path == auth.BrowserFlowEmail && path == auth.BrowserFlowPasskey:
		// The person has a passkey of their own now: it approves, not a code.
		refusePasskey(w, http.StatusConflict, "approval_required", pw.ApproveWithOne)
		return
	case f.Path == auth.BrowserFlowEmail && path != auth.BrowserFlowEmail:
		h.refusePath(w, pw, why)
		return
	}
	client, err1 := base64.RawURLEncoding.DecodeString(strings.TrimRight(req.ClientDataJSON, "="))
	object, err2 := base64.RawURLEncoding.DecodeString(strings.TrimRight(req.AttestationObject, "="))
	if err1 != nil || err2 != nil {
		refusePasskey(w, http.StatusBadRequest, "registration_invalid", pw.NotAccepted)
		return
	}
	reg, err := auth.VerifyRegistration(h.rp, id.Tenant, id.Subject, f.IssuedAt, client, object, now)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "registration_invalid", "reason": registrationReason(err), "message": pw.NotAccepted})
		return
	}
	// A credential is on one account at most, whatever its state.
	if on, err := h.passkeys.CredentialRegistered(r.Context(), reg.CredentialID); err != nil || on {
		if err != nil {
			writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "could not read the passkeys"})
			return
		}
		refusePasskey(w, http.StatusConflict, "passkey_registered", pw.AlreadyAdded)
		return
	}
	synced := reg.Synced
	p := auth.StoredPasskey{Passkey: auth.Passkey{Tenant: id.Tenant, ID: reg.CredentialID, PublicKey: reg.PublicKey, SignCount: reg.SignCount},
		Subject: id.Subject, KeyID: auth.NewPasskeyID(), Name: name, CreatedAt: now.UTC(), Synced: &synced, AddedBy: f.Path}
	var cancel string
	if f.Path == auth.BrowserFlowEmail {
		hold := now.UTC().Add(auth.PasskeyEmailHold)
		p.HoldUntil = &hold
		token := make([]byte, 32)
		if _, err := rand.Read(token); err != nil {
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not add the passkey"})
			return
		}
		cancel = base64.RawURLEncoding.EncodeToString(token)
		p.CancelHash = auth.CancelTokenHash(cancel)
	}
	// On the email path the person's own email of the add goes first, and the
	// add is made only once it went: a held passkey never exists, let alone
	// starts to approve, with no one told.
	person := func(s string) bool { return s == id.Subject }
	if p.AddedBy == auth.PasskeyAddedByEmail && !h.tellAdded(r.Context(), id, p, cancel, person) {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "not_told", "message": pw.NotTold})
		return
	}
	err = h.passkeys.Insert(r.Context(), p)
	if err != nil && p.AddedBy == auth.PasskeyAddedByEmail && !h.landedHere(r.Context(), id, reg.CredentialID, err) {
		// The person was told of this add before it was made: tell them, once,
		// that nothing was added. Only them: no one else was told of it.
		h.tellUndone(r.Context(), id)
	}
	switch {
	case errors.Is(err, auth.ErrPasskeyDuplicate):
		refusePasskey(w, http.StatusConflict, "passkey_registered", pw.AlreadyAdded)
		return
	case errors.Is(err, auth.ErrTestTenantKey):
		writeTestTenantKey(w, err)
		return
	case err != nil:
		h.logger.ErrorContext(r.Context(), "passkeys browser: add failed", slog.String("tenant", id.Tenant), slog.String("err", err.Error()))
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not add the passkey"})
		return
	}
	ageS := age
	actor := membership.Actor{Subject: id.Subject, AuthMethod: string(id.Method), ReauthAgeS: &ageS}
	// Then everyone else who runs the account (and, on the passkey path, the
	// person too).
	others := func(s string) bool { return p.AddedBy != auth.PasskeyAddedByEmail || s != id.Subject }
	// A new way to approve stands only with its audit row: else the key just
	// inserted is removed, the person told on the email path (they were told
	// of the add), and no one else is told of an add that didn't stand. Taking
	// authority away (removal, cancel) stays log-only: the safe way to fail.
	if err := h.members.RecordPasskeyAdded(r.Context(), id.Tenant, actor, p.KeyID, f.Path, p.HoldUntil); err != nil {
		h.logger.ErrorContext(r.Context(), "passkeys browser: audit failed, removing the key", slog.String("tenant", id.Tenant), slog.String("key", p.KeyID), slog.String("err", err.Error()))
		if rerr := h.passkeys.Revoke(r.Context(), id.Tenant, id.Subject, p.KeyID, h.clock()); rerr != nil {
			// The key stands after all: what people are told matches the
			// account, so everyone gets the add's own email, as on a success,
			// and no one is told it wasn't added.
			h.logger.ErrorContext(r.Context(), "passkeys browser: removing an unrecorded key failed; it stands", slog.String("tenant", id.Tenant), slog.String("key", p.KeyID), slog.String("err", rerr.Error()))
			h.tellAdded(r.Context(), id, p, cancel, others)
			writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not add the passkey", "message": pw.NotRemoved})
			return
		}
		if p.AddedBy == auth.PasskeyAddedByEmail {
			h.tellUndone(r.Context(), id)
		}
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "not_recorded", "message": pw.NotRecorded})
		return
	}
	h.tellAdded(r.Context(), id, p, cancel, others)
	writeJSON(w, http.StatusCreated, map[string]any{"passkey": passkeyView(p)})
}

// tellAdded emails the person and every other owner and admin of the add, in
// each one's language: when, by whom, how it was confirmed, and for a held
// passkey when it starts to approve, with the cancel link. include picks whom
// of them this call tells. It answers whether the person's own email went.
func (h *BrowserPasskeysHandler) tellAdded(ctx context.Context, id auth.Identity, p auth.StoredPasskey, cancel string, include func(subject string) bool) (toldPerson bool) {
	ctx = context.WithoutCancel(ctx)
	subjects := []string{id.Subject}
	if members, err := h.members.List(ctx, id.Tenant); err == nil {
		for _, m := range members {
			if m.Subject != id.Subject && m.Active() && membership.Can(m.Role, membership.CapKeysManage) {
				subjects = append(subjects, m.Subject)
			}
		}
	} else {
		h.logger.WarnContext(ctx, "passkeys browser: could not list the admins to tell", slog.String("tenant", id.Tenant))
	}
	by, _ := h.emails.EmailForSubject(ctx, id.Subject)
	for _, s := range subjects {
		if !include(s) {
			continue
		}
		to, err := h.emails.EmailForSubject(ctx, s)
		if err != nil || strings.TrimSpace(to) == "" {
			h.logger.WarnContext(ctx, "passkeys browser: no address to tell of an add", slog.String("tenant", id.Tenant))
			continue
		}
		lang, pw := h.lang(ctx, id.Tenant, s)
		how := pw.HowPasskey
		if p.AddedBy == auth.PasskeyAddedByEmail {
			how = pw.HowSignIn + ", " + pw.HowCode
		}
		// Times as the person's language writes a day and its time, in UTC.
		w := words.OfNotice(lang)
		when := func(t time.Time) string {
			t = t.UTC()
			return w.DayMonth(t.Day(), t.Month(), t.Format("15:04")+" UTC")
		}
		lines := []string{pw.AddedLine}
		if p.HoldUntil != nil {
			lines = append(lines, pw.Hold(when(*p.HoldUntil)))
		}
		lines = append(lines, "",
			pw.AddedWhen+": "+when(p.CreatedAt),
			pw.AddedBy+": "+strings.TrimSpace(by),
			pw.AddedHow+": "+how,
			"", pw.AddedWasYou, pw.AddedNotYou)
		url := h.appBaseURL + "/dashboard/account"
		if cancel != "" {
			// The token rides in the fragment: it never reaches a server's
			// log on the way to the page.
			url = h.appBaseURL + "/passkeys/cancel#" + cancel
			lines = append(lines, pw.AddedCancel)
		} else {
			lines = append(lines, pw.AddedRemove)
		}
		lines = append(lines, "", pw.AddedWhy)
		n := notify.AccountNotice{Subject: pw.AddedSubject, Body: strings.Join(lines, "\n"), URL: url, Lang: lang}
		if err := h.notices.AccountNotice(ctx, to, n); err != nil {
			h.logger.WarnContext(ctx, "passkeys browser: added email failed", slog.String("tenant", id.Tenant))
			continue
		}
		if s == id.Subject {
			toldPerson = true
		}
	}
	return toldPerson
}

// landedHere reports whether a duplicate at the insert is this same
// credential, just added to this person on this account (a second tab): then
// the email already sent is true, and no "wasn't added" follows it.
func (h *BrowserPasskeysHandler) landedHere(ctx context.Context, id auth.Identity, credential []byte, err error) bool {
	if !errors.Is(err, auth.ErrPasskeyDuplicate) {
		return false
	}
	k, ferr := h.passkeys.Find(ctx, id.Tenant, credential)
	return ferr == nil && !k.IsRevoked() && k.Subject == id.Subject
}

// tellUndone emails the person that the passkey KIFF's last email told them
// of wasn't added after all. One try: a failure is logged, never retried,
// and nothing is added either way.
func (h *BrowserPasskeysHandler) tellUndone(ctx context.Context, id auth.Identity) {
	ctx = context.WithoutCancel(ctx)
	to, err := h.emails.EmailForSubject(ctx, id.Subject)
	if err != nil || strings.TrimSpace(to) == "" {
		h.logger.ErrorContext(ctx, "passkeys browser: no address to say an add was undone", slog.String("tenant", id.Tenant))
		return
	}
	lang, pw := h.lang(ctx, id.Tenant, id.Subject)
	// No link: nothing changed and there is nothing to do, and the notice's
	// only button names the people page.
	n := notify.AccountNotice{Subject: pw.AddedUndoneSubject, Body: pw.AddedUndone, Lang: lang}
	if err := h.notices.AccountNotice(ctx, to, n); err != nil {
		h.logger.ErrorContext(ctx, "passkeys browser: the undone email failed", slog.String("tenant", id.Tenant))
	}
}

// listHeld serves GET /v1/account/passkeys/held: the account's passkeys in
// their hold, whoever's, for an owner or admin to remove.
func (h *BrowserPasskeysHandler) listHeld(w http.ResponseWriter, r *http.Request) {
	id, ok := browserPerson(r)
	if !ok || !id.ManagesAccount() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admins_only"})
		return
	}
	keys, err := h.passkeys.ListActiveInTenant(r.Context(), id.Tenant)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "could not list the passkeys"})
		return
	}
	now := h.clock()
	out := []map[string]any{}
	for _, k := range keys {
		if k.Held(now) {
			v := passkeyView(k)
			v["subject"] = k.Subject
			out = append(out, v)
		}
	}
	writeJSON(w, http.StatusOK, map[string]any{"passkeys": out})
}

// removeHeld serves DELETE /v1/account/passkeys/held/{id}: an owner or admin
// removes a passkey in its hold. After the hold it's the person's own to
// remove (DELETE /v1/me/passkeys/{id}).
func (h *BrowserPasskeysHandler) removeHeld(w http.ResponseWriter, r *http.Request) {
	id, ok := browserPerson(r)
	if !ok || !id.ManagesAccount() {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "admins_only"})
		return
	}
	keyID := r.PathValue("id")
	var owner string
	if keys, err := h.passkeys.ListActiveInTenant(r.Context(), id.Tenant); err == nil {
		for _, k := range keys {
			if k.KeyID == keyID {
				owner = k.Subject
			}
		}
	}
	switch err := h.passkeys.RevokeHeld(r.Context(), id.Tenant, keyID, h.clock()); {
	case errors.Is(err, auth.ErrPasskeyNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "no held passkey with that id"})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not remove the passkey"})
		return
	}
	if err := h.members.RecordPasskeyCancelled(r.Context(), id.Tenant, membership.Actor{Subject: id.Subject, AuthMethod: string(id.Method)}, owner, keyID, "admin"); err != nil {
		h.logger.ErrorContext(r.Context(), "passkeys browser: audit of a removal failed", slog.String("tenant", id.Tenant))
	}
	w.WriteHeader(http.StatusNoContent)
}

// cancel serves POST /v1/passkeys/cancel: the email's link, with no sign-in.
// Its token removes the one passkey it was made for, only in its hold, once;
// anything else is 404, the same for every token.
func (h *BrowserPasskeysHandler) cancel(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || strings.TrimSpace(req.Token) == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	p, err := h.passkeys.CancelHeld(r.Context(), auth.CancelTokenHash(strings.TrimSpace(req.Token)), h.clock())
	switch {
	case errors.Is(err, auth.ErrPasskeyNotFound):
		writeJSON(w, http.StatusNotFound, map[string]string{"error": "nothing_to_cancel"})
		return
	case err != nil:
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "could not cancel"})
		return
	}
	if err := h.members.RecordPasskeyCancelled(r.Context(), p.Tenant, membership.Actor{}, p.Subject, p.KeyID, "link"); err != nil {
		h.logger.ErrorContext(r.Context(), "passkeys browser: audit of a cancel failed", slog.String("tenant", p.Tenant))
	}
	writeJSON(w, http.StatusOK, map[string]any{"cancelled": true, "name": p.Name})
}
