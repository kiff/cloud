package thumb

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
)

// Path is the route tafs cloud calls for a product's picture. tafs cloud
// serves the app's GET /v1/thumbs/{thumb_ref} (contracts/commerce-v1.json)
// by passing these bytes through.
const Path = "POST /v1/commerce/thumb"

// Handler answers POST /v1/commerce/thumb: {"image_url": "https://…"} →
// the picture as a small JPEG, or 422 {"error": "no_picture"}. The picture's
// host must be one a live registration of the calling key's account holds
// exactly (Hosts: what planque saw the account's page load), so the caller
// never names a host KIFF fetches from. The answer never says why, so it
// can't be used to probe a host; the reason goes to KIFF's log with the host
// alone.
//
// Pace, when set, bounds the fetches per host and per account (pace.go). A
// fetch it turns away answers the same 422.
type Handler struct {
	Fetcher *Fetcher
	Hosts   PictureHosts
	Pace    *Pace
	Logger  *slog.Logger
	// Now is the clock (tests); time.Now when nil.
	Now func() time.Time
}

func (h Handler) now() time.Time {
	if h.Now != nil {
		return h.Now()
	}
	return time.Now()
}

// Register adds the route.
func (h Handler) Register(mux interface {
	Handle(string, http.Handler)
}) {
	mux.Handle(Path, h)
}

type request struct {
	ImageURL string `json:"image_url"`
}

// allowed reports whether id may have its account's pictures: the
// account's own key, or a person's session (the web's, or the app's that
// tafs cloud relays as it is) whose membership in that account the auth
// middleware resolved from the store (Identity.MemberRole, never from the
// request). The account is always the identity's, so one caller never
// reads another account's hosts. A voice call's session is kept to its
// call and gets none.
func allowed(id auth.Identity) bool {
	if id.Tenant == "" {
		return false
	}
	if id.APIKey {
		return true
	}
	return id.MemberRole != "" && id.SessionPurpose != auth.SessionPurposeVoice
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || !allowed(id) {
		writeError(w, http.StatusForbidden, "not_allowed")
		return
	}
	var req request
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.ImageURL == "" || len(req.ImageURL) > 2048 {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	start := time.Now()
	out, err := h.fetch(r.Context(), id.Tenant, req)
	outcome := "ok"
	if err != nil {
		outcome = "error"
		var ref *Refused
		if errors.As(err, &ref) {
			outcome = ref.Reason
		}
	}
	if h.Logger != nil {
		h.Logger.Info("commerce thumb", "tenant", id.Tenant, "host", Host(req.ImageURL),
			"outcome", outcome, "ms", time.Since(start).Milliseconds())
	}
	if err != nil {
		writeError(w, http.StatusUnprocessableEntity, "no_picture")
		return
	}
	w.Header().Set("Content-Type", "image/jpeg")
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(out)
}

func (h Handler) fetch(ctx context.Context, account string, req request) (out []byte, err error) {
	host := strings.TrimSuffix(strings.ToLower(Host(req.ImageURL)), ".")
	// The address rules first (https, a plain DNS name, never an address
	// literal), with the URL's own host: no lookup for a URL they refuse.
	if err := h.Fetcher.Check(req.ImageURL, []string{host}); err != nil {
		return nil, err
	}
	if h.Hosts == nil {
		return nil, refused(ReasonNotThisPage)
	}
	ok, err := h.Hosts.Has(ctx, account, host, h.now())
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, refused(ReasonNotThisPage)
	}
	if h.Pace == nil {
		return h.Fetcher.Fetch(ctx, req.ImageURL, []string{host})
	}
	done, outcome := h.Pace.Admit(account, host)
	if outcome != "" {
		return nil, refused(outcome)
	}
	// Deferred, so a panic in the decoder (which net/http recovers) still
	// frees the host's in-flight place.
	defer func() { done(err) }()
	return h.Fetcher.Fetch(ctx, req.ImageURL, []string{host})
}

// HostsPath is the route planque registers a page's picture hosts on.
const HostsPath = "POST /v1/commerce/picture-hosts"

// HostsHandler answers POST /v1/commerce/picture-hosts: {"page_host":
// "shop.example", "image_hosts": ["shop.example", "img.shop.example"]} →
// 204, kept for the calling key's account for PictureHostsLife. Only
// planque's connector key registers, for its own account: it's the one
// that saw the page and the pictures it loaded. A page on a blocked site
// registers nothing (planque's own check, before it calls).
type HostsHandler struct {
	Hosts  PictureHosts
	Logger *slog.Logger
	// Now is the clock (tests); time.Now when nil.
	Now func() time.Time
}

// Register adds the route.
func (h HostsHandler) Register(mux interface {
	Handle(string, http.Handler)
}) {
	mux.Handle(HostsPath, h)
}

func (h HostsHandler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	if err != nil || !id.IsConnector() || id.Tenant == "" {
		writeError(w, http.StatusForbidden, "connector_only")
		return
	}
	var req struct {
		PageHost   string   `json:"page_host"`
		ImageHosts []string `json:"image_hosts"`
	}
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request")
		return
	}
	hosts, err := PictureHostList(req.PageHost, req.ImageHosts)
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_hosts")
		return
	}
	now := time.Now()
	if h.Now != nil {
		now = h.Now()
	}
	if err := h.Hosts.Register(r.Context(), id.Tenant, req.PageHost, hosts, now); err != nil {
		if h.Logger != nil {
			h.Logger.ErrorContext(r.Context(), "picture hosts: register failed", "tenant", id.Tenant, "err", err.Error())
		}
		writeError(w, http.StatusServiceUnavailable, "unavailable")
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

func writeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}
