package handlers

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/oklog/ulid/v2"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
)

// PlanqueKeyPath is where planque asks for an account's connector key.
const PlanqueKeyPath = "/v1/planque/connector-key"

// planqueKeyIDPrefix opens every id planque signs a request for a key with, so no signature over anything else it signs with
// the same secret is one over this.
const planqueKeyIDPrefix = "connector-key:"

// maxPlanqueKeyBody bounds the request: a signed message, its signature and two ids.
const maxPlanqueKeyBody = 16 << 10

// PlanqueKeyHandler gives planque an account's first connector key at the first signature of a device of the account's.
// planque can't ask KIFF whether a signature is a device's before it has that key (DeviceVerifyHandler), so an account that no
// app had set up was stopped at every step: its phone couldn't read the card it would have said yes to.
//
// planque signs the request with its own secret, which by itself gives nothing. What makes the key is the signed message in
// it, held to what making one takes on KIFF's own route (POST /v1/keys): a device whose session approves something itself, of
// a person who may make keys, and connect tools too. An agent's key makes none, nor does a session's, a view-only device's
// or a test key's.
type PlanqueKeyHandler struct {
	Secret string
	// URLs are the planques whose own messages count, as the message names them.
	URLs     []string
	Devices  auth.DeviceStore
	Members  auth.Memberships
	Sessions auth.DeveloperSessionStore
	Keys     auth.FirstConnectorStore
	// Record writes a key down in the account's own record, with the device it was given for: none is given that isn't.
	Record PlanqueKeyRecord
	// Accounts says that an account is being deleted.
	Accounts auth.AccountStates
	// Made has each message that was sent here, so one makes one key.
	Made auth.SignedRequests
	// Restriction names the test keys, which make no key.
	Restriction *auth.KeyRestriction
	Logger      *slog.Logger
	Now         func() time.Time
}

// PlanqueKeyRecord is the account's record of a key given to planque, in the place of those it never received.
type PlanqueKeyRecord interface {
	RecordPlanqueKeyGiven(ctx context.Context, tenant, subject, device, key string, inPlaceOf []string) error
}

// planqueKeyFresh is how far from KIFF's clock a signature may be that gives a key, and planque's own: a minute, and not what
// other signatures of a device have (auth.MaxAnswerSkew). planque asks as it receives the request, so a real one is seconds
// old, and one dated ahead can't be kept for later.
const planqueKeyFresh = time.Minute

// planqueKeyOnItsWay is how long one just given may take to be with planque, which asks who it is at once.
const planqueKeyOnItsWay = 15 * time.Second

// RegisterPublic attaches the route where everything it reads is there: planque's signature is its door.
func (h *PlanqueKeyHandler) RegisterPublic(mux *http.ServeMux) {
	if h.Secret == "" || len(h.URLs) == 0 || h.Devices == nil || h.Members == nil || h.Sessions == nil || h.Keys == nil || h.Record == nil || h.Accounts == nil || h.Made == nil {
		return
	}
	if h.Now == nil {
		h.Now = time.Now
	}
	if h.Logger == nil {
		h.Logger = slog.Default()
	}
	mux.HandleFunc("POST "+PlanqueKeyPath, h.give)
}

func (h *PlanqueKeyHandler) give(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	raw, err := io.ReadAll(io.LimitReader(r.Body, maxPlanqueKeyBody+1))
	if err != nil || len(raw) > maxPlanqueKeyBody {
		writeJSON(w, http.StatusRequestEntityTooLarge, map[string]string{"error": "too_large"})
		return
	}
	now := h.Now()
	if !h.signedByPlanque(r, raw, now) {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "signature_invalid"})
		return
	}
	var req struct {
		Account   string `json:"account"`
		Device    string `json:"device_id"`
		Message   string `json:"message"`   // base64 of the exact bytes signed
		Signature string `json:"signature"` // base64 DER ECDSA over the message's SHA-256
	}
	if err := json.Unmarshal(raw, &req); err != nil || req.Account == "" {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request"})
		return
	}
	message, err := base64.StdEncoding.DecodeString(req.Message)
	if err != nil {
		writeJSON(w, http.StatusBadRequest, map[string]string{"error": "invalid_request", "detail": "message is the base64 of the bytes signed"})
		return
	}
	d, reason, err := h.firstAct(r.Context(), req.Account, req.Device, message, req.Signature, now)
	if err != nil {
		writeServerError(w, r, http.StatusServiceUnavailable, err)
		return
	}
	var gen auth.GeneratedAPIKey
	if reason == "" {
		if gen, err = auth.NewAPIKey(req.Account, now); err != nil {
			writeServerError(w, r, http.StatusInternalServerError, err)
			return
		}
		id := ulid.MustNew(ulid.Timestamp(now), ulid.DefaultEntropy()).String()
		ended, err := h.Keys.InsertFirstConnector(r.Context(), auth.APIKeyRecord{ID: id, Tenant: req.Account, Subject: d.Subject,
			Label: auth.PlanqueKeyLabel, Roles: []string{auth.RoleConnector}, KeyHash: gen.Hash, CreatedAt: now}, now.Add(-planqueKeyOnItsWay))
		switch {
		case errors.Is(err, auth.ErrConnectorBefore):
			reason = "key_before"
		case errors.Is(err, auth.ErrConnectorJustMade): // planque asks again, and by then has it, or another is made
			writeJSON(w, http.StatusConflict, map[string]string{"error": "key_just_made"})
			return
		case err != nil:
			writeServerError(w, r, http.StatusServiceUnavailable, err)
			return
		default:
			// Not written down, it isn't given: nobody has it, and the next asking ends it and names it.
			if err := h.Record.RecordPlanqueKeyGiven(r.Context(), req.Account, d.Subject, d.ID, id, ended); err != nil {
				writeServerError(w, r, http.StatusServiceUnavailable, err)
				return
			}
		}
	}
	if reason != "" {
		h.Logger.InfoContext(r.Context(), "no key for planque", slog.String("tenant", req.Account), slog.String("device", req.Device), slog.String("reason", reason))
		writeJSON(w, http.StatusForbidden, map[string]string{"error": reason})
		return
	}
	h.Logger.InfoContext(r.Context(), "planque was given its key", slog.String("tenant", req.Account), slog.String("device", d.ID))
	writeJSON(w, http.StatusCreated, map[string]string{"key": gen.Plaintext})
}

// signedByPlanque checks planque's own signature over the request: HMAC-SHA256 with the secret its events are signed with.
func (h *PlanqueKeyHandler) signedByPlanque(r *http.Request, body []byte, now time.Time) bool {
	id, ts := r.Header.Get("Planque-Request-Id"), r.Header.Get("Planque-Request-Timestamp")
	at, err := strconv.ParseInt(ts, 10, 64)
	if err != nil || id == "" || len(id) > 256 || now.Sub(time.Unix(at, 0)).Abs() > planqueKeyFresh {
		return false
	}
	mac := hmac.New(sha256.New, []byte(h.Secret))
	mac.Write([]byte(planqueKeyIDPrefix + id + "." + ts + "."))
	mac.Write(body)
	return hmac.Equal([]byte(r.Header.Get("Planque-Request-Signature")), []byte("v1,"+base64.StdEncoding.EncodeToString(mac.Sum(nil))))
}

// firstAct says which device of the account's signed message, a request of it to planque's own API, and why that makes no key,
// or "".
func (h *PlanqueKeyHandler) firstAct(ctx context.Context, account, device string, message []byte, sig string, now time.Time) (auth.ApprovalDevice, string, error) {
	none := auth.ApprovalDevice{}
	lines, _, ok := planqueLines(string(message))
	if !ok || !slices.ContainsFunc(h.URLs, func(u string) bool { return strings.TrimRight(u, "/") == lines[1] }) ||
		lines[2] != account || !strings.HasPrefix(lines[4], "/v1/accounts/"+account+"/") {
		return none, "not_this_account", nil
	}
	if at, err := time.Parse(time.RFC3339, lines[6]); err != nil || now.Sub(at).Abs() > planqueKeyFresh {
		return none, "signed_at_out_of_range", nil
	}
	if gone, err := h.Accounts.Erasing(ctx, account); err != nil {
		return none, "", err
	} else if gone {
		return none, "account_deleted", nil
	}
	verify := &DeviceVerifyHandler{devices: h.Devices, members: h.Members, sessions: h.Sessions}
	d, m, _, reason, err := verify.checkDevice(ctx, account, device, message, sig, membership.CapToolsConnect, now)
	if err != nil || reason != "" {
		return none, reason, err
	}
	if !membership.Can(m.Role, membership.CapKeysManage) {
		return none, "not_allowed", nil
	}
	approves, err := h.approves(ctx, d, now)
	if err != nil {
		return none, "", err
	}
	if !approves {
		return none, "view_only", nil
	}
	used := sha256.Sum256(append([]byte("planque-key\n"+d.ID+"\n"), message...))
	if fresh, err := h.Made.Use(ctx, used[:], now, now.Add(2*planqueKeyFresh)); err != nil {
		return none, "", err
	} else if !fresh {
		return none, "signature_replayed", nil
	}
	return d, "", nil
}

// approves reports whether a session of d's approves something itself, as KIFF's own route for making a key asks of the
// session that calls it, and holds no test key.
func (h *PlanqueKeyHandler) approves(ctx context.Context, d auth.ApprovalDevice, now time.Time) (bool, error) {
	sessions, err := h.Sessions.ListActiveForSubject(ctx, d.Subject, now)
	if err != nil {
		return false, err
	}
	for _, s := range sessions {
		if s.DeviceID != d.ID || s.Tenant != d.Tenant || h.Restriction.Holds(d.PublicKey, s.ApprovalPublicKey) {
			continue
		}
		if id := (auth.Identity{ApprovalMode: s.ApprovalMode, ApprovalKey: s.ApprovalPublicKey, KeyStore: d.KeyStore, SessionPurpose: s.Purpose}); !id.ViewOnly() {
			return true, nil
		}
	}
	return false, nil
}
