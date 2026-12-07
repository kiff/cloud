package handlers

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/notify"
	"github.com/kiff/cloud/api/internal/personlang"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

// Restoring an account deleted from the dashboard, by the link in the email
// sent at the deletion (tenant.NewRestoreLink). The email goes to the
// account owner's own address, resolved at send time, never to one a request
// names. Opening the link shows a page with a button; only the button's POST
// restores, so a mail scanner that opens links restores nothing. A restore
// signs nobody in and makes no key.

// restoreMail is what sends the two restore emails; nil: no link is made
// and the deletion email isn't sent.
type restoreMail struct {
	owners   OwnerEmailResolver
	notifier notify.RestoreNotifier
	// pageBase is the site the link opens (KIFF_APP_BASE_URL).
	pageBase string
	// dispatch runs a send detached; go by default, inline in tests.
	dispatch func(func())
	logger   *slog.Logger
}

// WithRestoreEmail makes a dashboard deletion email the account's owner a
// link that restores it inside its grace window, and a restore email them
// that it's done. Any of owners, notifier or pageBase empty turns it off.
func (h *AccountHandler) WithRestoreEmail(owners OwnerEmailResolver, notifier notify.RestoreNotifier, pageBase string, logger *slog.Logger) *AccountHandler {
	pageBase = strings.TrimRight(strings.TrimSpace(pageBase), "/")
	if owners == nil || notifier == nil || pageBase == "" {
		return h
	}
	if logger == nil {
		logger = slog.Default()
	}
	h.restore = &restoreMail{owners: owners, notifier: notifier, pageBase: pageBase, logger: logger,
		dispatch: func(f func()) { go f() }}
	return h
}

// WithRuntimeReset evicts an account's cached runtime once it's restored, so
// it serves at once and not when the cache expires.
func (h *AccountHandler) WithRuntimeReset(r RuntimeResetter) *AccountHandler {
	h.resetter = r
	return h
}

// restoreURL is the page a restore link opens.
func (m *restoreMail) restoreURL(token string) string {
	return m.pageBase + "/account/restore/" + url.PathEscape(token)
}

// send resolves the owner's address and sends one email, detached: a send
// that fails is logged, without the address, and never undoes what sent it.
func (m *restoreMail) send(what, tenantID string, f func(ctx context.Context, to string) error) {
	m.dispatch(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
		defer cancel()
		to, err := m.owners.Email(ctx, tenantID)
		if err != nil || to == "" {
			m.logger.InfoContext(ctx, "account restore: email skipped", slog.String("tenant", tenantID), slog.String("email", what))
			return
		}
		if err := f(ctx, to); err != nil {
			m.logger.ErrorContext(ctx, "account restore: email failed", slog.String("tenant", tenantID), slog.String("email", what),
				slog.String("err", err.Error()))
			return
		}
		m.logger.InfoContext(ctx, "account restore: email sent", slog.String("tenant", tenantID), slog.String("email", what))
	})
}

// newRestoreLink keeps a new restore link's hash on the account, before the
// deletion commits, so the link works from the moment it does. When restore
// emails are off, or linkable is false (a deletion no link may undo), it
// drops any hash an earlier deletion left instead, and returns "": an old
// link never restores a later deletion.
func (h *AccountHandler) newRestoreLink(ctx context.Context, tenantID string, linkable bool) (string, error) {
	if h.restore == nil || !linkable {
		return "", h.tenants.SetMetadata(ctx, tenantID, tenant.MetadataKeyRestoreLink, nil)
	}
	token, hash, err := tenant.NewRestoreLink(tenantID)
	if err != nil {
		return "", err
	}
	if err := h.tenants.SetMetadata(ctx, tenantID, tenant.MetadataKeyRestoreLink, hash); err != nil {
		return "", err
	}
	return token, nil
}

// sendRestoreLink emails the account's owner the link, once its deletion
// committed.
func (h *AccountHandler) sendRestoreLink(tenantID, token string, until time.Time) {
	if h.restore == nil || token == "" {
		return
	}
	link := h.restore.restoreURL(token)
	h.restore.send("restore link", tenantID, func(ctx context.Context, to string) error {
		return h.restore.notifier.RestoreLink(ctx, to, notify.RestoreLink{URL: link, Until: until, Lang: h.accountLang(ctx, tenantID)})
	})
}

func (h *AccountHandler) accountLang(ctx context.Context, tenantID string) words.Lang {
	t, err := h.tenants.Get(ctx, tenantID)
	if err != nil {
		return personlang.Account(tenant.Tenant{})
	}
	return personlang.Account(t)
}

// restoreRefused is every refusal of a link: used, past its window, being
// erased, from the app, or naming no account all read the same.
func restoreRefused(w http.ResponseWriter) {
	writeJSON(w, http.StatusGone, map[string]string{"error": "link_not_valid",
		"detail": "this link was used already, its time is over, or it restores no account"})
}

// restoreByLink serves POST /v1/account-deletions/restore {token}, with no
// session: the link's token is its only credential. 200 {status: active};
// 410 link_not_valid for any link that restores nothing, the same however it
// fails; 401 token_required with no token shaped as a link's.
func (h *AccountHandler) restoreByLink(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Token string `json:"token"`
	}
	// The link's token is this route's only credential: without one shaped as
	// a link's, the request is unauthenticated, whatever else it carries.
	err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4<<10)).Decode(&req)
	id, ok := tenant.ParseRestoreLink(req.Token)
	if err != nil || !ok {
		writeJSON(w, http.StatusUnauthorized, map[string]string{"error": "token_required", "detail": "this takes the token in the restore link"})
		return
	}
	restorer, can := h.tenants.(tenant.LinkRestorer)
	if !can {
		restoreRefused(w)
		return
	}
	err = restorer.RestoreByLink(r.Context(), id, tenant.RestoreLinkHash(req.Token), time.Now().UTC())
	if errors.Is(err, tenant.ErrRestoreRefused) {
		restoreRefused(w)
		return
	}
	if err != nil {
		writeJSON(w, http.StatusInternalServerError, map[string]string{"error": "the account could not be restored; try again"})
		return
	}
	if h.resetter != nil {
		h.resetter.ResetTenant(id)
	}
	// It resumes at tafs cloud and planque now; the reconcile is the retry.
	if h.deletionKick != nil {
		h.deletionKick(id)
	}
	if h.restore != nil {
		h.restore.send("restored", id, func(ctx context.Context, to string) error {
			return h.restore.notifier.AccountRestored(ctx, to, h.accountLang(ctx, id))
		})
	}
	writeJSON(w, http.StatusOK, map[string]string{"status": string(tenant.StatusActive)})
}
