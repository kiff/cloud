package thumb

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"sort"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
)

// Path is the route tafs cloud calls for a product's picture. tafs cloud
// serves the app's GET /v1/thumbs/{thumb_ref} (contracts/commerce-v1.json)
// by passing these bytes through.
const Path = "POST /v1/commerce/thumb"

// Shops are the shops on KIFF's shop list whose pictures KIFF fetches, each
// with the hosts its pictures may come from (its own domain and its
// declared image hosts). The caller names a shop; it never names hosts, so
// no account can make KIFF fetch from a host the list doesn't hold.
type Shops map[string][]string

// ParseShops reads the shop list from its setting:
// "otto=otto.de,i.otto.de;johnlewis=johnlewis.com". Every host must be a
// plain lowercase DNS name (punycode for a non-ASCII one), and a shop has 1
// to 10. Empty means no shop, and the route isn't served.
func ParseShops(raw string) (Shops, error) {
	shops := Shops{}
	for _, entry := range strings.Split(raw, ";") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		id, hosts, ok := strings.Cut(entry, "=")
		id = strings.TrimSpace(id)
		if !ok || !shopID(id) {
			return nil, errors.New("thumb: a shop entry is id=host,host")
		}
		if _, dup := shops[id]; dup {
			return nil, errors.New("thumb: shop " + id + " is named twice")
		}
		var list []string
		for _, h := range strings.Split(hosts, ",") {
			list = append(list, strings.TrimSpace(h))
		}
		checked, err := ShopHosts(list)
		if err != nil {
			return nil, errors.New("thumb: shop " + id + ": each host is a plain lowercase DNS name, 1 to 10 of them")
		}
		shops[id] = checked
	}
	return shops, nil
}

func shopID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for _, c := range s {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-' || c == '_' || c == '.') {
			return false
		}
	}
	return true
}

// IDs lists the shops, for the start-up log line.
func (s Shops) IDs() []string {
	out := make([]string, 0, len(s))
	for id := range s {
		out = append(out, id)
	}
	sort.Strings(out)
	return out
}

// Handler answers POST /v1/commerce/thumb: {"shop": "<id>", "image_url":
// "https://…"} → the picture as a small JPEG, or 422 {"error":
// "no_picture"}. The answer never says why, so it can't be used to probe a
// host; the reason goes to KIFF's log with the host alone.
//
// Pace, when set, bounds the fetches per shop and per account (pace.go). A
// fetch it turns away answers the same 422.
type Handler struct {
	Fetcher *Fetcher
	Shops   Shops
	Pace    *Pace
	Logger  *slog.Logger
}

// Register adds the route.
func (h Handler) Register(mux interface {
	Handle(string, http.Handler)
}) {
	mux.Handle(Path, h)
}

type request struct {
	Shop     string `json:"shop"`
	ImageURL string `json:"image_url"`
}

func (h Handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	id, err := auth.IdentityFrom(r.Context())
	// A key's caller only (tafs cloud's runtime): a person's app asks tafs
	// cloud, never KIFF, for a picture.
	if err != nil || !id.APIKey || id.Tenant == "" {
		writeError(w, http.StatusForbidden, "key_only")
		return
	}
	var req request
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, 8<<10))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil || req.Shop == "" || req.ImageURL == "" || len(req.ImageURL) > 2048 {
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
		h.Logger.Info("commerce thumb", "tenant", id.Tenant, "shop", req.Shop, "host", Host(req.ImageURL),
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
	hosts, ok := h.Shops[req.Shop]
	if !ok {
		return nil, refused("not_on_shop_list")
	}
	if h.Pace == nil {
		return h.Fetcher.Fetch(ctx, req.ImageURL, hosts)
	}
	// An address the rules refuse spends none of the shop's or the
	// account's pace.
	if err := h.Fetcher.Check(req.ImageURL, hosts); err != nil {
		return nil, err
	}
	done, outcome := h.Pace.Admit(account, req.Shop)
	if outcome != "" {
		return nil, refused(outcome)
	}
	// Deferred, so a panic in the decoder (which net/http recovers) still
	// frees the shop's in-flight place.
	defer func() { done(err) }()
	return h.Fetcher.Fetch(ctx, req.ImageURL, hosts)
}

func writeError(w http.ResponseWriter, status int, code string) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]string{"error": code})
}
