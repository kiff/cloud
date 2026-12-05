package handlers

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/pages"
)

// Control-plane mutation handlers for the operator console. Plain
// server-rendered POST forms (no JS, but for the money writes'
// passkey step): on success they redirect back to
// the tenant detail so the operator sees the new state and the fresh
// audit row. The real enforcement + audit happen in apps/api; these
// just forward the operator's bearer.

func (h *OpsHandler) suspend(w http.ResponseWriter, r *http.Request) {
	h.tenantAction(w, r, "suspend")
}

func (h *OpsHandler) unsuspend(w http.ResponseWriter, r *http.Request) {
	h.tenantAction(w, r, "unsuspend")
}

func (h *OpsHandler) tenantAction(w http.ResponseWriter, r *http.Request, action string) {
	id := r.PathValue("id")
	if h.api == nil {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		_ = pages.OpsUnavailable("Tenant", h.chrome(r)).Render(r.Context(), w)
		return
	}
	bearer, ok := h.bearer(r)
	if !ok {
		http.Redirect(w, r, "/sign-in?next=/ops/tenants", http.StatusFound)
		return
	}
	reason := r.FormValue("reason")
	var err error
	switch action {
	case "suspend":
		err = h.api.OpsSuspendBearer(r.Context(), bearer, id, reason)
	case "unsuspend":
		err = h.api.OpsUnsuspendBearer(r.Context(), bearer, id, reason)
	}
	if err != nil {
		h.logger.WarnContext(r.Context(), "ops console: tenant action failed",
			slog.String("action", action),
			slog.String("tenant", id),
			slog.String("err", err.Error()),
		)
		// Re-render the detail with whatever the API reports; the
		// detail call will surface the current state.
	}
	http.Redirect(w, r, "/ops/tenants/"+id, http.StatusSeeOther)
}

func (h *OpsHandler) auditLog(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	chrome := h.chrome(r)
	if h.api == nil {
		_ = pages.OpsUnavailable("Audit", chrome).Render(r.Context(), w)
		return
	}
	bearer, ok := h.bearer(r)
	if !ok {
		http.Redirect(w, r, "/sign-in?next=/ops/audit", http.StatusFound)
		return
	}
	entries, err := h.api.OpsAuditBearer(r.Context(), bearer, "")
	if err != nil {
		h.renderError(w, r, "Audit", chrome, err)
		return
	}
	_ = pages.OpsAudit(entries, chrome).Render(r.Context(), w)
}

// setLabel sets the operators' label on the tenant (display only). A
// failure is logged; the tenant page shows the label it has either way.
func (h *OpsHandler) setLabel(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	if bearer, ok := h.guardMutation(w, r); ok {
		if err := h.api.OpsSetLabelBearer(r.Context(), bearer, id, r.FormValue("label"), r.FormValue("reason")); err != nil {
			h.logger.WarnContext(r.Context(), "ops console: label failed", slog.String("tenant", id), slog.String("err", err.Error()))
		}
	}
	http.Redirect(w, r, "/ops/tenants/"+id, http.StatusSeeOther)
}

// moneyWrite sends one money write the operator approved with their passkey
// in the browser (ops-passkey.js): the body exactly as signed and the
// approval, to the API's path for action on this account, which checks both.
// The console never makes the body: one it made wouldn't be what was
// approved. The tenant page then says what happened (?money=).
func (h *OpsHandler) moneyWrite(action string) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		id := r.PathValue("id")
		back := "/ops/tenants/" + url.PathEscape(id) + "?money="
		bearer, ok := h.guardMutation(w, r)
		if !ok {
			return
		}
		body, assertion := []byte(r.FormValue("body")), r.FormValue("passkey")
		if assertion == "" || len(body) == 0 || len(body) > 4<<10 || !json.Valid(body) {
			http.Redirect(w, r, back+"passkey", http.StatusSeeOther)
			return
		}
		err := h.api.OpsMoneyWriteBearer(r.Context(), bearer, id, action, body, assertion)
		outcome := "done"
		switch {
		case err == nil:
		case errors.Is(err, apiclient.ErrPasskeyRequired):
			outcome = "passkey"
		case errors.Is(err, apiclient.ErrConflict), errors.Is(err, apiclient.ErrForbidden):
			outcome = "refused"
		default:
			outcome = "failed"
		}
		if err != nil {
			h.logger.WarnContext(r.Context(), "ops console: money write refused", slog.String("tenant", id), slog.String("action", action), slog.String("err", err.Error()))
		}
		http.Redirect(w, r, back+outcome, http.StatusSeeOther)
	}
}

func (h *OpsHandler) syncAlerts(w http.ResponseWriter, r *http.Request) {
	if bearer, ok := h.guardMutation(w, r); ok {
		if _, err := h.api.OpsSyncAlertsBearer(r.Context(), bearer); err != nil {
			h.logger.WarnContext(r.Context(), "ops console: alert sync failed", slog.String("err", err.Error()))
		}
	}
	http.Redirect(w, r, "/ops/alerts", http.StatusSeeOther)
}

func (h *OpsHandler) ackAlert(w http.ResponseWriter, r *http.Request) { h.alertAction(w, r, "ack") }
func (h *OpsHandler) resolveAlert(w http.ResponseWriter, r *http.Request) {
	h.alertAction(w, r, "resolve")
}

func (h *OpsHandler) alertAction(w http.ResponseWriter, r *http.Request, action string) {
	if bearer, ok := h.guardMutation(w, r); ok {
		id := r.PathValue("id")
		if err := h.api.OpsAlertActionBearer(r.Context(), bearer, id, action, r.FormValue("reason")); err != nil {
			h.logger.WarnContext(r.Context(), "ops console: alert action failed",
				slog.String("action", action), slog.String("err", err.Error()))
		}
	}
	http.Redirect(w, r, "/ops/alerts", http.StatusSeeOther)
}

func (h *OpsHandler) alerts(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	chrome := h.chrome(r)
	if h.api == nil {
		_ = pages.OpsUnavailable("Alerts", chrome).Render(r.Context(), w)
		return
	}
	bearer, ok := h.bearer(r)
	if !ok {
		http.Redirect(w, r, "/sign-in?next=/ops/alerts", http.StatusFound)
		return
	}
	list, err := h.api.OpsAlertsBearer(r.Context(), bearer, false)
	if err != nil {
		h.renderError(w, r, "Alerts", chrome, err)
		return
	}
	_ = pages.OpsAlerts(list, chrome).Render(r.Context(), w)
}

// resetStoreBilling puts a review or test account back to no plan after a
// store purchase (App Review's account after a TestFlight Solo), as a money
// write the operator approved with their passkey, then shows the account
// read back from the API, or why nothing changed.
func (h *OpsHandler) resetStoreBilling(w http.ResponseWriter, r *http.Request) {
	id := r.PathValue("id")
	bearer, ok := h.guardMutation(w, r)
	if !ok {
		if h.api == nil {
			http.Redirect(w, r, "/ops/tenants/"+url.PathEscape(id), http.StatusSeeOther)
		}
		return
	}
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	body, assertion := []byte(r.FormValue("body")), r.FormValue("passkey")
	if assertion == "" || len(body) == 0 || len(body) > 4<<10 || !json.Valid(body) {
		_ = pages.OpsStoreResetResult(id, nil, "it needs an approval with your own passkey.", h.chrome(r)).Render(r.Context(), w)
		return
	}
	v, err := h.api.OpsStoreResetMoneyBearer(r.Context(), bearer, id, body, assertion)
	if err != nil {
		h.logger.WarnContext(r.Context(), "ops console: store billing reset failed", slog.String("tenant", id), slog.String("err", err.Error()))
		why := apiRefusal(err)
		if errors.Is(err, apiclient.ErrPasskeyRequired) {
			why = "it needs a fresh approval with your own passkey for your KIFF account, and you must be a money operator."
		}
		_ = pages.OpsStoreResetResult(id, nil, why, h.chrome(r)).Render(r.Context(), w)
		return
	}
	_ = pages.OpsStoreResetResult(id, v, "", h.chrome(r)).Render(r.Context(), w)
}

// guardMutation resolves the bearer for a POST mutation; on a missing
// api client or session it writes the appropriate response and returns
// ok=false so the caller redirects.
func (h *OpsHandler) guardMutation(w http.ResponseWriter, r *http.Request) (string, bool) {
	if h.api == nil {
		return "", false
	}
	bearer, ok := h.bearer(r)
	if !ok {
		http.Redirect(w, r, "/sign-in?next=/ops", http.StatusFound)
		return "", false
	}
	return bearer, true
}

// apiRefusal is what an operator's page says when a write through the API failed: the API's own sentence (a refusal,
// or a fixed sentence with a request id), never the request or a transport error, which stay in the log.
func apiRefusal(err error) string {
	var se *apiclient.StatusError
	if errors.As(err, &se) {
		if m := se.Message(); m != "" {
			return m
		}
	}
	return "the API didn't answer as expected; read the account again before you retry"
}
