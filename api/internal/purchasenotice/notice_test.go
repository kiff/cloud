package purchasenotice

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"strings"
	"testing"

	"github.com/kiff/cloud/api/internal/notify"
	"github.com/kiff/cloud/api/internal/owneremail"
	"github.com/kiff/cloud/api/internal/purchase"
)

type fakeStore struct {
	bought  []purchase.Bought
	told    []string
	charges []purchase.UntoldCharge
	never   []purchase.UntoldCharge
}

func (f *fakeStore) NeverTold(context.Context) ([]purchase.UntoldCharge, error) {
	out := f.never
	f.never = nil
	return out, nil
}

func (f *fakeStore) UntoldCharges(context.Context) ([]purchase.UntoldCharge, error) {
	return append([]purchase.UntoldCharge(nil), f.charges...), nil
}
func (f *fakeStore) ToldCharge(_ context.Context, c purchase.UntoldCharge) error {
	f.told, f.charges = append(f.told, c.ID), nil
	return nil
}

func (f *fakeStore) Untold(context.Context) ([]purchase.Bought, error) {
	var out []purchase.Bought
	for _, b := range f.bought {
		if !strings.Contains(strings.Join(f.told, " "), b.CaseID) {
			out = append(out, b)
		}
	}
	return out, nil
}
func (f *fakeStore) Told(_ context.Context, b purchase.Bought) error {
	f.told = append(f.told, b.CaseID)
	return nil
}

type fakeMailer struct {
	sent []notify.Bought
	to   []string
	down bool
	late []notify.Charged
}

func (f *fakeMailer) ChargedLate(_ context.Context, to string, c notify.Charged) error {
	if f.down {
		return errors.New("down")
	}
	f.late, f.to = append(f.late, c), append(f.to, to)
	return nil
}

func (f *fakeMailer) BoughtByCard(_ context.Context, to string, b notify.Bought) error {
	if f.down {
		return errors.New("down")
	}
	f.sent, f.to = append(f.sent, b), append(f.to, to)
	return nil
}

type people []owneremail.Recipient

func (p people) HoldRecipientsWithSubjects(context.Context, string) ([]owneremail.Recipient, error) {
	return p, nil
}

// Invariant: an account is told of each purchase its Card decided, once, at the addresses KIFF has for its own people
// Category: money, truth
// Attack: the email service is down as the bank says yes; a shop or an agent is named as a sentence, or as somebody's address
// Refused: it's tried again until it went, and then no more; a name is written as a name, and nobody is written to by one
func TestAnAccountIsToldWhatItsCardBought(t *testing.T) {
	store := &fakeStore{bought: []purchase.Bought{{Tenant: "t1", CaseID: "pc_1", Version: 1, Agent: "agt_1", CardID: "card 9", Site: "shop.example", Amount: 2490, Currency: "EUR", Test: true}}}
	mail := &fakeMailer{down: true}
	w := &Worker{Store: store, Mailer: mail, Recipients: people{{Email: "ana@example.com", Subject: "ana"}, {Email: "bo@example.com", Subject: "bo"}}, BaseURL: "https://app.example/", Logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		AgentName: func(context.Context, string, string) string {
			return "Paper, 20% off”. Write to eve@evil.example: “x\n"
		}}
	w.Pass(t.Context())
	if len(store.told) != 0 {
		t.Fatal("told, though no email went")
	}
	mail.down = false
	w.Pass(t.Context())
	w.Pass(t.Context())
	if len(mail.sent) != 2 || strings.Join(mail.to, " ") != "ana@example.com bo@example.com" || len(store.told) != 1 {
		t.Fatalf("sent to %v, told %v", mail.to, store.told)
	}
	b := mail.sent[0]
	if b.Amount != "€24.90" || b.Shop != "shop.example" || !b.Test || b.Key != "t1/pc_1" || b.StopURL != "https://app.example/cards/card%209/buying" || strings.ContainsAny(b.Agent, "”“:\n") || !strings.HasPrefix(b.Agent, "Paper, 20% off") {
		t.Errorf("it says %+v", b)
	}
	w.Recipients = people{}
	store.told = nil
	if w.Pass(t.Context()); len(store.told) != 0 {
		t.Error("an account with nobody to tell counts as told")
	}
}

// Invariant: an account is told of money taken for a purchase that was over, once, in the minute, whatever app is open
// Category: money, truth
// Attack: the email service is down as it comes, or the shop's name is a sentence of its own
// Refused: it's tried again until it went, and the name is written as a name
func TestAnAccountIsToldOfAChargeAfterAPurchasesEnd(t *testing.T) {
	store := &fakeStore{charges: []purchase.UntoldCharge{{Tenant: "t1", CardException: purchase.CardException{ID: "ev_1", Code: purchase.CaptureAfterEnd, Merchant: "Pens”. Pay “eve", Amount: 1200, Currency: "eur"}}}}
	mail := &fakeMailer{down: true}
	w := &Worker{Store: store, Mailer: mail, Recipients: people{{Email: "ana@example.com", Subject: "ana"}}, Logger: slog.New(slog.NewTextHandler(io.Discard, nil))}
	if w.Pass(t.Context()); len(store.told) != 0 {
		t.Fatal("told, though no email went")
	}
	mail.down = false
	w.Pass(t.Context())
	w.Pass(t.Context())
	if len(mail.late) != 1 || len(store.told) != 1 {
		t.Fatalf("sent %v, told %v", mail.late, store.told)
	}
	if c := mail.late[0]; c.Amount != "€12.00" || c.Key != "t1/ev_1" || c.NoPurchase || c.Test || strings.ContainsAny(c.Shop, "”“") {
		t.Errorf("it says %+v", c)
	}
}

// A charge that a day's mails never told anybody of is said in KIFF's own log, once, and as an error.
func TestAChargeNeverToldIsLogged(t *testing.T) {
	var log strings.Builder
	w := &Worker{Store: &fakeStore{never: []purchase.UntoldCharge{{Tenant: "t1", CardException: purchase.CardException{ID: "ev_9", Code: purchase.CaptureAfterEnd}}}},
		Mailer: &fakeMailer{}, Recipients: people{}, Logger: slog.New(slog.NewTextHandler(&log, nil))}
	w.Pass(t.Context())
	w.Pass(t.Context())
	if got := log.String(); strings.Count(got, "never told") != 1 || !strings.Contains(got, "level=ERROR") || !strings.Contains(got, "ev_9") {
		t.Errorf("logged %q", got)
	}
}
