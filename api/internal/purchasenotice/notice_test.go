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
	bought []purchase.Bought
	told   []string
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
		AgentName: func(context.Context, string, string) string { return "Paper”. Write to eve@evil.example: “x\n" }}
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
	if b.Amount != "€24.90" || b.Shop != "shop.example" || !b.Test || b.Key != "t1/pc_1" || b.StopURL != "https://app.example/cards/card%209/buying" || strings.ContainsAny(b.Agent, "”“:\n") {
		t.Errorf("it says %+v", b)
	}
	w.Recipients = people{}
	store.told = nil
	if w.Pass(t.Context()); len(store.told) != 0 {
		t.Error("an account with nobody to tell counts as told")
	}
}
