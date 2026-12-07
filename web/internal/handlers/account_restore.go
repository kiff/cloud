package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"net/url"

	"github.com/kiff/cloud/web/internal/apiclient"
	"github.com/kiff/cloud/web/internal/pages"
)

// AccountRestorer restores an account by its emailed link's token
// (apiclient.Client.RestoreAccount).
type AccountRestorer interface {
	RestoreAccount(ctx context.Context, token string) error
}

// AccountRestore serves /account/restore/{token}, the page the link in a
// dashboard deletion's email opens. GET only shows a button: a mail scanner
// that opens the link restores nothing. The button's POST, from this page
// only (SameOriginOnly), restores the account. It signs nobody in: the
// person signs in afterwards, as before. The page never says whether an
// account exists; a link that restores nothing reads the same however it
// fails.
func AccountRestore(api AccountRestorer, logger *slog.Logger) http.Handler {
	if logger == nil {
		logger = slog.Default()
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		token := r.PathValue("token")
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		w.Header().Set("X-Robots-Tag", "noindex")
		w.Header().Set("Cache-Control", "no-store")
		// The token is in this page's address: no link on it sends it on.
		w.Header().Set("Referrer-Policy", "no-referrer")
		action := "/account/restore/" + url.PathEscape(token)
		state := pages.AccountRestoreAsk
		if r.Method == http.MethodPost {
			switch err := restore(r.Context(), api, token); {
			case err == nil:
				state = pages.AccountRestoreDone
			case errors.Is(err, apiclient.ErrRestoreLinkNotValid):
				state = pages.AccountRestoreNotValid
				w.WriteHeader(http.StatusGone)
			default:
				logger.ErrorContext(r.Context(), "account restore failed", slog.String("err", err.Error()))
				state = pages.AccountRestoreFailed
				w.WriteHeader(http.StatusBadGateway)
			}
		}
		_ = pages.AccountRestore(state, action).Render(r.Context(), w)
	})
}

func restore(ctx context.Context, api AccountRestorer, token string) error {
	if api == nil {
		return errors.New("no API client")
	}
	if token == "" || len(token) > 256 {
		return apiclient.ErrRestoreLinkNotValid
	}
	return api.RestoreAccount(ctx, token)
}
