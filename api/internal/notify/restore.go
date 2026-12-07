package notify

import (
	"context"
	"time"

	"github.com/kiff/cloud/api/internal/words"
)

// RestoreNotifier sends the two emails about restoring an account deleted
// from the dashboard: the link, sent at the deletion, and the confirmation,
// sent once it's restored. Kept apart from Notifier so existing fakes stay
// valid; the Resend and no-op notifiers implement both.
type RestoreNotifier interface {
	RestoreLink(ctx context.Context, to string, l RestoreLink) error
	AccountRestored(ctx context.Context, to string, lang words.Lang) error
}

// RestoreLink is what the deletion email says.
type RestoreLink struct {
	// URL is the restore page, with the link's single-use token in it.
	URL string
	// Until is when the grace window ends: the link works until then.
	Until time.Time
	// Lang is the email's language; English when empty.
	Lang words.Lang
}

// RestoreLink implements RestoreNotifier. The email carries the link and
// nothing of the account's data.
func (r *ResendNotifier) RestoreLink(ctx context.Context, to string, l RestoreLink) error {
	lang := words.RestoreEmailLang(l.Lang)
	e := words.RestoreEmailFor(lang)
	// The window ends at the deletion's own time of day, so the hour is said too, in the language's own month names.
	body := e.RestoreLinkBody(words.Of(lang).DateTime(l.Until))
	text := body + "\n\n" + e.LinkOnce + "\n" + l.URL + "\n\n" + e.LinkNotYou
	return r.sendMail(ctx, to, e.LinkSubject, text, "", mail{Lang: lang, Lead: body,
		Paras: []string{e.LinkOnce}, Buttons: []mailButton{{Label: e.LinkButton, URL: l.URL}}, Small: []string{e.LinkNotYou}})
}

// AccountRestored implements RestoreNotifier.
func (r *ResendNotifier) AccountRestored(ctx context.Context, to string, lang words.Lang) error {
	lang = words.RestoreEmailLang(lang)
	e := words.RestoreEmailFor(lang)
	text := e.RestoredBody + "\n\n" + e.RestoredNotYou
	return r.sendMail(ctx, to, e.RestoredSubject, text, "", mail{Lang: lang, Lead: e.RestoredBody, Small: []string{e.RestoredNotYou}})
}

// RestoreLink implements RestoreNotifier (no-op).
func (NoopNotifier) RestoreLink(context.Context, string, RestoreLink) error { return nil }

// AccountRestored implements RestoreNotifier (no-op).
func (NoopNotifier) AccountRestored(context.Context, string, words.Lang) error { return nil }

var (
	_ RestoreNotifier = NoopNotifier{}
	_ RestoreNotifier = (*ResendNotifier)(nil)
)
