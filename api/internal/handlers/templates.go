package handlers

import (
	"encoding/json"
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/templates"
)

// TemplatesHandler exposes the cloud's curated starter-domain
// surface:
//
//	GET  /v1/templates                — list available templates
//
// A template comes into force only as a domain draft the person signs
// (PUT /v1/me/domain/draft, then activate by digest); there is no route
// that applies one directly.
//
// The list endpoint sits behind the auth middleware (it returns
// the same data to every caller, but we don't expose the catalog
// to anonymous traffic in v0.1; if a public unauthenticated
// listing is ever wanted, the dashboard's onboarding panel can
// consume that via a different route).

type TemplatesHandler struct {
	logger *slog.Logger
}

// RuntimeResetter is the subset of runtime.TenantRuntime the
// handler needs: invalidate the cached runtime so the next
// resolution picks up the freshly-applied YAML. Pulled into its
// own interface so tests can stub it without dragging in the
// pgxpool internals.
type RuntimeResetter interface {
	ResetTenant(tenantID string)
}

// TemplatesOption configures TemplatesHandler.
type TemplatesOption func(*TemplatesHandler)

// WithTemplatesLogger substitutes the logger.
func WithTemplatesLogger(l *slog.Logger) TemplatesOption {
	return func(h *TemplatesHandler) {
		if l != nil {
			h.logger = l
		}
	}
}

// NewTemplatesHandler returns a handler ready to register.
func NewTemplatesHandler(opts ...TemplatesOption) *TemplatesHandler {
	h := &TemplatesHandler{logger: slog.Default()}
	for _, opt := range opts {
		opt(h)
	}
	return h
}

// Register attaches the handler's routes to mux. Idempotent if
// mux has not seen the patterns before.
func (h *TemplatesHandler) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /v1/templates", h.list)
}

// listResponse mirrors the response body shape the dashboard
// consumes. Defined here (not in the templates package) so the
// templates package stays free of HTTP concerns.
type listResponse struct {
	Templates []templates.Template `json:"templates"`
}

// list handles GET /v1/templates. The response includes every
// template's slug, name, description, and sample event payload.
// The YAML body is not exposed by this endpoint — fetching the
// raw YAML for a template is a follow-up if any caller asks.
//
// Authentication is required (cheaper than carrying a public
// /v1/templates surface), but the response is the same for every
// caller.
func (h *TemplatesHandler) list(w http.ResponseWriter, r *http.Request) {
	if _, err := auth.IdentityFrom(r.Context()); err != nil {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": err.Error()})
		return
	}
	all := templates.List()
	writeJSON(w, http.StatusOK, listResponse{Templates: all})
}

// writeJSON is the local helper for the templates handler.
// Mirrors the auth package's writeJSON (we don't import that one
// because it's unexported there). Sets Content-Type, writes the
// status, and JSON-encodes the body. Encoding errors are
// swallowed because we've already written the status; logging
// would just clutter the path.
func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}
