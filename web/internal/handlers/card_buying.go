package handlers

import (
	"log/slog"
	"net/http"
	"net/url"

	"github.com/kiff/cloud/web/internal/session"
)

// stopCardBuying handles POST /cards/{id}/buying: the Card asks before every purchase from now on.
func (h *DashboardHandler) stopCardBuying(w http.ResponseWriter, r *http.Request) {
	_, bearer, ok := h.cardSession(w, r)
	if !ok || !toolsForm(w, r) {
		return
	}
	id := r.PathValue("id")
	flash := session.Flash{Kind: session.FlashNotificationSaved, Message: "It asks you before every purchase from now on."}
	if h.api == nil {
		flash = session.Flash{Kind: session.FlashError, Message: "Nothing was changed. Try again, or revoke the Card."}
	} else if err := h.api.StopCardBuyingBearer(r.Context(), bearer, id); err != nil {
		h.logger.WarnContext(r.Context(), "dashboard: a Card's buying wasn't stopped", slog.String("err", err.Error()))
		flash = session.Flash{Kind: session.FlashError, Message: "Nothing was changed. Try again, or revoke the Card."}
	}
	_ = h.sessions.IssueFlash(w, flash)
	http.Redirect(w, r, "/cards/"+url.PathEscape(id)+"/buying", http.StatusSeeOther)
}
