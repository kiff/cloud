package handlers

import (
	"context"
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
)

// aloneStops keeps which Cards their owner stopped from buying by themselves.
type aloneStops interface {
	PausedCard(ctx context.Context, tenant, cardID string) (purchase.Paused, error)
	StopAlone(ctx context.Context, tenant, cardID string) error
	StartAlone(ctx context.Context, tenant, cardID string) error
}

// WithMandatesAloneStops lets an owner stop a Card from buying by itself. Without it the routes answer 404.
func WithMandatesAloneStops(s aloneStops) MandatesOption {
	return func(h *MandatesHandler) { h.aloneStops = s }
}

// buysAlone is the Card in force cardID that buys by itself, or why there's none to stop, answered.
func (h *MandatesHandler) buysAlone(w http.ResponseWriter, r *http.Request) (tenantID string, m mandate.Mandate, ok bool) {
	id, tenantID, ok := h.identity(w, r)
	if !ok {
		return "", m, false
	}
	if !isMandateManagement(id) {
		writeJSON(w, http.StatusForbidden, map[string]string{"error": "what a Card buys by itself is its owner's to see and to stop"})
		return "", m, false
	}
	cards, err := h.store.List(r.Context(), tenantID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "the Card couldn't be read; try again"})
		return "", m, false
	}
	for _, c := range cards {
		if h.aloneStops != nil && c.ID == r.PathValue("id") && c.Active(h.now()) && decidesAlone(c) {
			return tenantID, c, h.mayChangeCard(w, r, id, tenantID, c.ID)
		}
	}
	writeJSON(w, http.StatusNotFound, map[string]string{"error": "no Card in force by that id buys by itself"})
	return "", m, false
}

func decidesAlone(m mandate.Mandate) bool {
	for _, g := range m.Grants {
		if g.Purchase != nil && g.Purchase.DecidesAlone() {
			return true
		}
	}
	return false
}

// buying says whether a Card that buys by itself still does.
func (h *MandatesHandler) buying(w http.ResponseWriter, r *http.Request) {
	tenantID, m, ok := h.buysAlone(w, r)
	if !ok {
		return
	}
	p, err := h.aloneStops.PausedCard(r.Context(), tenantID, m.ID)
	if err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "whether it buys by itself couldn't be read; try again"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": m.ID, "stopped": p != (purchase.Paused{}), "by_owner": p.Reason == purchase.StoppedByOwner})
}

// stopBuying has a Card ask for every purchase from now on, one it decided and that isn't paid yet included. It asks for no
// signature: being more careful is always its owner's. To buy by itself again the Card is signed again (startsAlone).
func (h *MandatesHandler) stopBuying(w http.ResponseWriter, r *http.Request) {
	tenantID, m, ok := h.buysAlone(w, r)
	if !ok {
		return
	}
	if err := h.aloneStops.StopAlone(r.Context(), tenantID, m.ID); err != nil {
		writeJSON(w, http.StatusServiceUnavailable, map[string]string{"error": "it wasn't stopped: try again, or revoke the Card"})
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"id": m.ID, "stopped": true})
}

// startsAlone ends its owner's stop on each Card issued that says it buys by itself, where their approval key signed that very
// Card: they read the line that says so. Any other write leaves the stop. A stop that couldn't be ended stays, which asks.
func (h *MandatesHandler) startsAlone(ctx context.Context, r *http.Request, tenantID string, issued []mandate.Mandate) {
	if h.aloneStops == nil || !criticallySigned(r) {
		return
	}
	for _, m := range issued {
		if !decidesAlone(m) {
			continue
		}
		if err := h.aloneStops.StartAlone(ctx, tenantID, m.ID); err != nil {
			h.logger.WarnContext(ctx, "a Card signed again still asks for every purchase", slog.String("tenant", tenantID), slog.String("err", err.Error()))
		}
	}
}
