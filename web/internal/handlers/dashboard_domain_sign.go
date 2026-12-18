package handlers

import (
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/components"
	"github.com/kiff/cloud/web/internal/pages"
	"github.com/kiff/cloud/web/internal/session"
)

// signHref is the sign page for the draft a form just saved, with back as
// the form to change it in.
func signHref(back string) string {
	return "/dashboard/domain-draft?back=" + url.QueryEscape(back)
}

// signBack is where "Change them" goes: a dashboard path the draft came
// from, or the new-domain form. Only a path on this site is followed.
func signBack(r *http.Request) string {
	b := r.URL.Query().Get("back")
	if strings.HasPrefix(b, "/dashboard/") && !strings.HasPrefix(b, "//") && !strings.ContainsAny(b, "\\\r\n") {
		return b
	}
	return "/dashboard/domains/new?draft=1"
}

// domainDraft renders GET /dashboard/domain-draft: the draft's lines in
// the reader's language, and Sign, which sends the digest of what was read.
func (h *DashboardHandler) domainDraft(w http.ResponseWriter, r *http.Request) {
	h.renderSign(w, r, "")
}

func (h *DashboardHandler) renderSign(w http.ResponseWriter, r *http.Request, errMsg string) {
	s, ok := SessionFrom(r.Context())
	if !ok {
		http.Redirect(w, r, "/sign-in", http.StatusFound)
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	flash, _ := h.sessions.ReadFlash(w, r)
	lang := components.RequestLanguage(r)
	view := pages.DashboardSignDomainView{Email: s.Email, Subject: s.Subject, DisplayName: s.DisplayName,
		Flash: convertFlash(flash), Lang: lang, Back: signBack(r), ErrMsg: errMsg}
	if h.api == nil {
		view.ErrMsg = "apps/api is not configured. Set KIFF_API_BASE_URL on the web binary to sign domains."
		view.NoDraft = true
		_ = pages.DashboardSignDomain(view).Render(r.Context(), w)
		return
	}
	bearer, err := h.bearer(r.Context(), s)
	if err != nil {
		h.sessions.Clear(w)
		http.Redirect(w, r, "/sign-in", http.StatusFound)
		return
	}
	if me, merr := h.api.GetMeBearer(r.Context(), bearer); merr == nil {
		view.Me = me
	}
	d, err := h.api.GetDraftBearer(apiclient.WithLanguage(r.Context(), lang), bearer)
	switch {
	case errors.Is(err, apiclient.ErrDraftNotFound):
		view.NoDraft = true
	case errors.Is(err, apiclient.ErrUnauthorized):
		h.sessions.Clear(w)
		http.Redirect(w, r, "/sign-in", http.StatusFound)
		return
	case err != nil:
		h.logger.WarnContext(r.Context(), "dashboard: read domain draft failed", slog.String("err", err.Error()))
		view.ErrMsg = "The rules waiting for your signature could not be read. Try again in a moment."
		// The draft itself wasn't read: not KIFF's "unknown" (a draft
		// read, the rules in force unread), so the page says only that.
		view.LinesError = "unread"
	default:
		view.Lines, view.LinesError, view.Issues, view.Digest = d.Lines, d.LinesError, d.Issues, d.Digest
	}
	_ = pages.DashboardSignDomain(view).Render(r.Context(), w)
}

// signDomainDraft handles POST /dashboard/domain-draft: it signs the draft
// whose digest the page showed, in the language its lines were read in. A
// draft changed since is never signed: the page shows it again.
func (h *DashboardHandler) signDomainDraft(w http.ResponseWriter, r *http.Request) {
	s, ok := SessionFrom(r.Context())
	if !ok {
		http.Redirect(w, r, "/sign-in", http.StatusFound)
		return
	}
	if h.api == nil {
		h.renderSign(w, r, "")
		return
	}
	bearer, err := h.bearer(r.Context(), s)
	if err != nil {
		h.sessions.Clear(w)
		http.Redirect(w, r, "/sign-in", http.StatusFound)
		return
	}
	lang := components.RequestLanguage(r)
	d, err := h.api.ActivateDraftBearer(apiclient.WithLanguage(r.Context(), lang), bearer, r.PostFormValue("digest"))
	var verr *apiclient.DomainValidationError
	switch {
	case err == nil:
	case errors.Is(err, apiclient.ErrUnauthorized):
		h.sessions.Clear(w)
		http.Redirect(w, r, "/sign-in", http.StatusFound)
		return
	case errors.Is(err, apiclient.ErrDraftChanged):
		h.renderSign(w, r, "These rules changed after you read them, so nothing was signed. Read them again.")
		return
	case errors.Is(err, apiclient.ErrDraftNotFound):
		h.renderSign(w, r, "")
		return
	case errors.Is(err, apiclient.ErrDomainLimitReached):
		h.renderSign(w, r, "You've reached your plan's domain limit. Delete a domain or upgrade your plan to add another.")
		return
	case errors.Is(err, apiclient.ErrDomainManageForbidden):
		h.renderSign(w, r, "Your role on this account can't change domains. Ask an admin or editor of the account.")
		return
	case errors.As(err, &verr):
		h.renderSign(w, r, "These rules can't be signed as they are. Nothing was signed.")
		return
	default:
		h.logger.WarnContext(r.Context(), "dashboard: sign domain draft failed", slog.String("err", err.Error()))
		h.renderSign(w, r, "Nothing was signed. Try again in a moment.")
		return
	}
	_ = h.sessions.IssueFlash(w, session.Flash{Kind: session.FlashDomainValidated, Message: "Signed. " + d.Domain + " is in force with the rules you read."})
	http.Redirect(w, r, "/dashboard/domains/"+url.PathEscape(d.Domain), http.StatusSeeOther)
}
