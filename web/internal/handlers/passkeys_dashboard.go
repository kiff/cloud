package handlers

import (
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"strings"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/session"
)

// Settings › Account's "Add a passkey" (account-passkey.js), for an owner or
// admin with no tafs app. The page makes the passkey in the browser; these
// routes carry its steps to the API, which checks every one:
//
//	POST /dashboard/passkeys/start            the flow (and, on the email path, the code sent)
//	POST /dashboard/passkeys/add              the creation, with the code or the person's passkey approving it
//	POST /dashboard/passkeys/held/{id}/remove an owner or admin removes a passkey in its first day
//
// The flow's id goes to the page, which sends it back in the body the
// passkey path signs, and into a sealed cookie bound to this browser: an add
// whose flow isn't the cookie's isn't sent.
const (
	passkeyFlowCookie = "kiff_passkey_flow"
	passkeyFlowSeal   = "passkey-browser-flow"
	passkeyFlowPath   = "/dashboard/passkeys"
)

// passkeyPageLang is the Account › Passkeys page's language. The page is in
// English, so KIFF's refusals shown on it are too, never in another
// language than the page around them. Its emails stay in the person's.
const passkeyPageLang = "en"

func (h *DashboardHandler) passkeyBearer(w http.ResponseWriter, r *http.Request) (string, bool) {
	s, ok := SessionFrom(r.Context())
	if !ok || h.api == nil {
		writeJSONError(w, http.StatusUnauthorized, "sign_in")
		return "", false
	}
	bearer, err := h.bearer(r.Context(), s)
	if err != nil {
		writeJSONError(w, http.StatusUnauthorized, "sign_in")
		return "", false
	}
	return bearer, true
}

func writeJSONError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}

// passAnswer writes the API's answer as it came: the page shows its words.
func passAnswer(w http.ResponseWriter, a apiclient.PasskeyAnswer) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(a.Status)
	_, _ = w.Write(a.Body)
}

func (h *DashboardHandler) passkeyStart(w http.ResponseWriter, r *http.Request) {
	bearer, ok := h.passkeyBearer(w, r)
	if !ok {
		return
	}
	a, err := h.api.PasskeyBrowserStartBearer(apiclient.WithLanguage(r.Context(), passkeyPageLang), bearer)
	if err != nil {
		if errors.Is(err, apiclient.ErrUnauthorized) {
			writeJSONError(w, http.StatusUnauthorized, "sign_in")
			return
		}
		h.logger.WarnContext(r.Context(), "passkeys: start failed", slog.String("err", err.Error()))
		writeJSONError(w, http.StatusBadGateway, "unavailable")
		return
	}
	if a.Status == http.StatusOK {
		var flow struct {
			FlowID string `json:"flow_id"`
		}
		if json.Unmarshal(a.Body, &flow) != nil || flow.FlowID == "" {
			writeJSONError(w, http.StatusBadGateway, "unavailable")
			return
		}
		http.SetCookie(w, &http.Cookie{Name: passkeyFlowCookie, Value: h.sessions.Seal(passkeyFlowSeal, flow.FlowID),
			Path: passkeyFlowPath, MaxAge: 15 * 60, HttpOnly: true, Secure: h.sessions.CookieSecure(), SameSite: http.SameSiteStrictMode})
	}
	passAnswer(w, a)
}

func (h *DashboardHandler) passkeyAdd(w http.ResponseWriter, r *http.Request) {
	bearer, ok := h.passkeyBearer(w, r)
	if !ok {
		return
	}
	var req struct {
		// Body is the API body, exactly as the page made (and on the passkey
		// path signed) it.
		Body    string `json:"body"`
		Passkey string `json:"passkey"`
	}
	dec := json.NewDecoder(io.LimitReader(r.Body, 32<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Body == "" || len(req.Body) > 16<<10 || !json.Valid([]byte(req.Body)) {
		writeJSONError(w, http.StatusBadRequest, "invalid_request")
		return
	}
	// The flow is this browser's: the sealed cookie names it.
	c, err := r.Cookie(passkeyFlowCookie)
	if err != nil {
		writeJSONError(w, http.StatusConflict, "flow_gone")
		return
	}
	sealed, ok := h.sessions.Open(passkeyFlowSeal, c.Value)
	var body struct {
		FlowID string `json:"flow_id"`
	}
	if !ok || json.Unmarshal([]byte(req.Body), &body) != nil || body.FlowID == "" || body.FlowID != sealed {
		writeJSONError(w, http.StatusConflict, "flow_gone")
		return
	}
	a, err := h.api.PasskeyBrowserAddBearer(apiclient.WithLanguage(r.Context(), passkeyPageLang), bearer, []byte(req.Body), strings.TrimSpace(req.Passkey))
	if err != nil {
		if errors.Is(err, apiclient.ErrUnauthorized) {
			writeJSONError(w, http.StatusUnauthorized, "sign_in")
			return
		}
		h.logger.WarnContext(r.Context(), "passkeys: add failed", slog.String("err", err.Error()))
		writeJSONError(w, http.StatusBadGateway, "unavailable")
		return
	}
	if a.Status == http.StatusCreated {
		http.SetCookie(w, &http.Cookie{Name: passkeyFlowCookie, Value: "", Path: passkeyFlowPath, MaxAge: -1,
			HttpOnly: true, Secure: h.sessions.CookieSecure(), SameSite: http.SameSiteStrictMode})
	}
	passAnswer(w, a)
}

func (h *DashboardHandler) passkeyRemoveHeld(w http.ResponseWriter, r *http.Request) {
	back := "/dashboard/settings"
	s, ok := SessionFrom(r.Context())
	if !ok || h.api == nil {
		http.Redirect(w, r, "/sign-in", http.StatusFound)
		return
	}
	bearer, err := h.bearer(r.Context(), s)
	if err == nil {
		err = h.api.RemoveHeldPasskeyBearer(r.Context(), bearer, r.PathValue("id"))
	}
	flash := session.Flash{Kind: session.FlashNotice, Message: "The passkey is removed."}
	if err != nil {
		h.logger.WarnContext(r.Context(), "passkeys: remove held failed", slog.String("err", err.Error()))
		flash = session.Flash{Kind: session.FlashError, Message: "The passkey couldn't be removed. It may be past its first day: then only its owner removes it."}
	}
	_ = h.sessions.IssueFlash(w, flash)
	http.Redirect(w, r, back, http.StatusSeeOther)
}
