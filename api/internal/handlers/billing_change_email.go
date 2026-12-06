package handlers

import (
	"context"
	"log/slog"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/meter"
	"github.com/kiff/cloud/api/internal/notify"
	"github.com/kiff/cloud/api/internal/personlang"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

// BillingChangeMail emails everyone who manages billing on an account, the one who made the change included, when its
// spend limit is raised or voice calls are let into it: who did it, from which device, and what changed. Lowering it or
// turning voice off sends nothing. Best effort: the change and its record stand whether the email goes or not.
type BillingChangeMail struct {
	members MembersLister
	emails  EmailLookup
	mail    notify.MembershipNotifier
	appURL  string
	logger  *slog.Logger
	// after is called once a change's emails are sent (tests).
	after func()
}

// NewBillingChangeMail emails the account's billing managers: members lists them, emails finds their addresses (and
// the address of who made the change), mail sends, and appURL is kiff.dev's, for the Plan & usage link.
func NewBillingChangeMail(members MembersLister, emails EmailLookup, mail notify.MembershipNotifier, appURL string, logger *slog.Logger) *BillingChangeMail {
	if members == nil || emails == nil || mail == nil {
		return nil
	}
	if logger == nil {
		logger = slog.Default()
	}
	return &BillingChangeMail{members: members, emails: emails, mail: mail, appURL: strings.TrimRight(appURL, "/"), logger: logger}
}

// tell sends c's emails in the background, once its record is stored. t is the account as it is after the change.
func (m *BillingChangeMail) tell(t tenant.Tenant, c tenant.BillingChange) {
	if m == nil || !billingChangeMailed(c) {
		return
	}
	go func() {
		ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
		defer cancel()
		m.send(ctx, t, c)
		if m.after != nil {
			m.after()
		}
	}()
}

// billingChangeMailed says whether c sends an email: a raise of the limit, or voice let into it.
func billingChangeMailed(c tenant.BillingChange) bool {
	switch c.Kind {
	case tenant.BillingChangeSpendLimit:
		return c.To > c.From
	case tenant.BillingChangeVoiceIntoLimit:
		return c.From == 0 && c.To == 1
	}
	return false
}

func (m *BillingChangeMail) send(ctx context.Context, t tenant.Tenant, c tenant.BillingChange) {
	ms, err := m.members.List(ctx, t.ID)
	if err != nil {
		m.logger.WarnContext(ctx, "billing change: list billing managers failed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
		return
	}
	who := ""
	if e, err := m.emails.EmailForSubject(ctx, c.By); err == nil {
		who = strings.TrimSpace(e)
	}
	for _, p := range ms {
		if !p.Active() || !membership.Can(p.Role, membership.CapBilling) {
			continue
		}
		to, err := m.emails.EmailForSubject(ctx, p.Subject)
		if err != nil || strings.TrimSpace(to) == "" {
			continue
		}
		n := m.notice(t, c, who, personlang.Of(t, p.Subject))
		if err := m.mail.AccountNotice(ctx, to, n); err != nil {
			m.logger.WarnContext(ctx, "billing change: email failed", slog.String("tenant", t.ID), slog.String("err", err.Error()))
		}
	}
}

// notice is c's email in the reader's language: who made the change (their address, else "a member"), what changed,
// from where, what the reader can do if they didn't expect it, and why they get it. The device's name is the person's
// own text and goes in as it is.
func (m *BillingChangeMail) notice(t tenant.Tenant, c tenant.BillingChange, who string, lang words.Lang) notify.AccountNotice {
	b := words.OfBillingChange(lang)
	w := words.Of(b.Lang)
	if who == "" {
		who = words.OfNotice(b.Lang).AMember
	}
	eur := func(cents int64) string { return cardwords.Money(cents, "EUR", 2, w) }
	n := notify.AccountNotice{Lang: b.Lang}
	switch c.Kind {
	case tenant.BillingChangeSpendLimit:
		n.Subject = b.RaiseSubject()
		n.Body = b.Raise(who, eur(c.From), eur(c.To), c.Via) + " " + b.RaiseNotExpected(who) + " " + b.Why()
	case tenant.BillingChangeVoiceIntoLimit:
		limit := tenant.SpendLimitCents(t)
		if limit <= 0 {
			limit = meter.SpendLimitStepCents
		}
		n.Subject = b.VoiceSubject()
		n.Body = b.Voice(who, eur(limit), c.Via) + " " + b.VoiceNotExpected() + " " + b.Why()
		if m.appURL != "" {
			n.URL, n.LinkLabel = m.appURL+"/dashboard/settings", b.PlanUsage()
		}
	}
	return n
}
