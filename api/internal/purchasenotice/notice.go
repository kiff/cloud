// Package purchasenotice tells an account of each purchase its Card decided, once the bank said yes to it. It goes to the people
// who answer for the account, at the addresses KIFF has for them, and never to one a purchase, a page or an agent names. It
// decides nothing and pays nothing.
package purchasenotice

import (
	"context"
	"errors"
	"log/slog"
	"net/url"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/currency"
	"github.com/kiff/cloud/api/internal/notify"
	"github.com/kiff/cloud/api/internal/owneremail"
	"github.com/kiff/cloud/api/internal/personlang"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/tenant"
	"github.com/kiff/cloud/api/internal/words"
)

type Store interface {
	Untold(context.Context) ([]purchase.Bought, error)
	Told(context.Context, purchase.Bought) error
	UntoldCharges(context.Context) ([]purchase.UntoldCharge, error)
	ToldCharge(context.Context, purchase.UntoldCharge) error
	NeverTold(context.Context) ([]purchase.UntoldCharge, error)
}

type Mailer interface {
	BoughtByCard(ctx context.Context, to string, b notify.Bought) error
	// ChargedLate tells to of money taken for a purchase that was over, or tied to none.
	ChargedLate(ctx context.Context, to string, c notify.Charged) error
}

// Recipients are the people an account's held calls are emailed to.
type Recipients interface {
	HoldRecipientsWithSubjects(context.Context, string) ([]owneremail.Recipient, error)
}

type Tenants interface {
	Get(context.Context, string) (tenant.Tenant, error)
}

type Worker struct {
	Store      Store
	Mailer     Mailer
	Recipients Recipients
	// Tenants gives each person's language; English without it.
	Tenants Tenants
	// AgentName is an agent's name on its account, "" when it has none. Nil: its id is said.
	AgentName func(ctx context.Context, tenant, agent string) string
	BaseURL   string
	Logger    *slog.Logger
}

// Run tells what's untold every interval, until ctx ends.
func (w *Worker) Run(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			w.Pass(ctx)
		}
	}
}

// Pass tells each account of what it wasn't told yet. One that couldn't be told whole is tried again next time: an email
// already sent isn't sent twice (notify.Bought.Key).
func (w *Worker) Pass(ctx context.Context) {
	w.passCharges(ctx)
	w.passNeverTold(ctx)
	bought, err := w.Store.Untold(ctx)
	if err != nil {
		w.Logger.WarnContext(ctx, "purchases: what Cards bought couldn't be read", slog.String("err", err.Error()))
		return
	}
	for _, b := range bought {
		err := w.tell(ctx, b)
		if err == nil {
			err = w.Store.Told(ctx, b)
		}
		if err != nil {
			w.Logger.WarnContext(ctx, "purchases: an account wasn't told of what its Card bought; tried again", slog.String("tenant", b.Tenant), slog.String("err", err.Error()))
		}
	}
}

// passCharges tells each account of the charges it wasn't told of yet, as Pass does of what its Cards bought.
func (w *Worker) passCharges(ctx context.Context) {
	charges, err := w.Store.UntoldCharges(ctx)
	if err != nil {
		w.Logger.WarnContext(ctx, "purchases: charges after a purchase's end couldn't be read", slog.String("err", err.Error()))
		return
	}
	for _, c := range charges {
		err := w.tellCharge(ctx, c)
		if err == nil {
			err = w.Store.ToldCharge(ctx, c)
		}
		if err != nil {
			w.Logger.WarnContext(ctx, "purchases: an account wasn't told of a charge; tried again", slog.String("tenant", c.Tenant), slog.String("err", err.Error()))
		}
	}
}

// passNeverTold says of each charge that its account was never told of it: a day's mails failed, and none follows.
func (w *Worker) passNeverTold(ctx context.Context) {
	never, err := w.Store.NeverTold(ctx)
	if err != nil {
		w.Logger.WarnContext(ctx, "purchases: whether every charge was told couldn't be read", slog.String("err", err.Error()))
	}
	for _, c := range never {
		w.Logger.ErrorContext(ctx, "purchases: an account was never told of a charge that came after a purchase was over; its account page says it",
			slog.String("tenant", c.Tenant), slog.String("event", c.ID), slog.String("code", c.Code))
	}
}

func (w *Worker) tellCharge(ctx context.Context, c purchase.UntoldCharge) error {
	people, err := w.Recipients.HoldRecipientsWithSubjects(ctx, c.Tenant)
	if err != nil {
		return err
	}
	if len(people) == 0 {
		return errors.New("nobody to tell")
	}
	var account tenant.Tenant
	if w.Tenants != nil {
		if account, err = w.Tenants.Get(ctx, c.Tenant); err != nil {
			return err
		}
	}
	scale, _ := currency.Exponent(strings.ToUpper(c.Currency))
	var failed error
	for _, p := range people {
		_, lang := words.LateChargeFor(personlang.Of(account, p.Subject))
		if err := w.Mailer.ChargedLate(ctx, p.Email, notify.Charged{Key: c.Tenant + "/" + c.ID, Amount: cardwords.MoneyAll(c.Amount, strings.ToUpper(c.Currency), scale, words.Of(lang)),
			Shop: words.Named(c.Merchant, 100), NoPurchase: c.Code == purchase.CaptureNoCase, Test: c.Test, Lang: lang}); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}

func (w *Worker) tell(ctx context.Context, b purchase.Bought) error {
	people, err := w.Recipients.HoldRecipientsWithSubjects(ctx, b.Tenant)
	if err != nil {
		return err
	}
	if len(people) == 0 {
		return errors.New("nobody to tell")
	}
	var account tenant.Tenant
	if w.Tenants != nil {
		if account, err = w.Tenants.Get(ctx, b.Tenant); err != nil {
			return err
		}
	}
	name := ""
	if w.AgentName != nil {
		name = w.AgentName(ctx, b.Tenant, b.Agent)
	}
	// A taf's name keeps the signs of a figure, as on its Card.
	if name = words.Titled(name, 60); name == "" {
		name = words.Named(b.Agent, 60)
	}
	scale, _ := currency.Exponent(b.Currency)
	var failed error
	for _, p := range people {
		_, lang := words.BoughtEmailFor(personlang.Of(account, p.Subject)) // the amount as the rest of the email is written
		if err := w.Mailer.BoughtByCard(ctx, p.Email, notify.Bought{Key: b.Tenant + "/" + b.CaseID, Agent: name, Amount: cardwords.MoneyAll(b.Amount, b.Currency, scale, words.Of(lang)),
			Shop: words.Named(b.Site, 100), Test: b.Test, Lang: lang, StopURL: strings.TrimRight(w.BaseURL, "/") + "/cards/" + url.PathEscape(b.CardID) + "/buying"}); err != nil {
			failed = errors.Join(failed, err)
		}
	}
	return failed
}
