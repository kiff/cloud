package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/pages"
)

// PasskeyCanceller removes a held passkey by its emailed link's token
// (apiclient.Client.CancelPasskey).
type PasskeyCanceller interface {
	CancelPasskey(ctx context.Context, token string) (string, error)
}

// PasskeyCancel serves /passkeys/cancel, the page a held passkey's email
// links to. GET only shows a button (the token is in the link's fragment,
// which the page's script puts in the form); its POST, from this page only
// (SameOriginOnly), removes that one passkey, in its hold, once. It signs
// nobody in, and reads the same however a link fails.
func PasskeyCancel(api PasskeyCanceller, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("Cache-Control", "no-store")
		w.Header().Set("Referrer-Policy", "no-referrer")
		state := pages.PasskeyCancelAsk
		if r.Method == http.MethodPost {
			token := strings.TrimSpace(r.FormValue("token"))
			var err error
			switch {
			case api == nil:
				err = errors.New("no API client")
			case token == "" || len(token) > 256:
				err = apiclient.ErrNothingToCancel
			default:
				_, err = api.CancelPasskey(r.Context(), token)
			}
			switch {
			case err == nil:
				state = pages.PasskeyCancelDone
			case errors.Is(err, apiclient.ErrNothingToCancel):
				state = pages.PasskeyCancelNotValid
				w.WriteHeader(http.StatusGone)
			default:
				logger.ErrorContext(r.Context(), "passkey cancel failed", slog.String("err", err.Error()))
				state = pages.PasskeyCancelFailed
				w.WriteHeader(http.StatusBadGateway)
			}
		}
		_ = pages.PasskeyCancel(state).Render(r.Context(), w)
	})
}
