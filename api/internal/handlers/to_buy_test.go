package handlers

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// buysBy reads the kinds and the purchases of its Cards, as the store's authorizer does.
type buysBy struct {
	MandateAuthorizer
	cards []mandate.Mandate
	at    time.Time
	err   error
}

func (b buysBy) KindClass(_ context.Context, _ string, req mandate.Request) (string, error) {
	return mandate.KindClass(b.cards, req, b.at), nil
}

func (b buysBy) ToBuy(_ context.Context, _ string, req mandate.Request, texts []string) (goes, held bool, err error) {
	goes, held = mandate.ToBuy(b.cards, req, texts, b.at)
	return b.err == nil && goes, b.err == nil && held, b.err
}

// Invariant: under a Card that buys by itself, what a purchase needs on the shop's pages goes, and everything else there asks its
// person: never refused, and never let by
// Category: authority, what leaves
// Attack: a newsletter, a message, a sign-up under "buy up to 30 euros by yourself"; the same clicks where each purchase asks;
// a caller outside KIFF's gateway that says it's to buy; Cards nobody can read
// Refused: each waits for its person
func TestTheClicksOfAPurchaseGoAndTheRestAsks(t *testing.T) {
	now := time.Date(2026, 12, 25, 9, 0, 0, 0, time.UTC)
	card := func(mode string, alone int64) mandate.Mandate {
		return mandate.Mandate{ID: "c1", Subject: "shop", Domain: gatewayDomain, OnExceed: mandate.OnExceedOwner, ValidFrom: now.Add(-time.Hour), ValidUntil: now.Add(time.Hour), Aggregates: []mandate.Aggregate{mandate.KIFFGuard()},
			Grants: []mandate.Grant{{Action: "browse_pay_k3x9", Opens: []mandate.Opening{{Class: mandate.ClassMoney}}, Purchase: &mandate.PurchaseRule{Mode: mode, Currency: "EUR", AloneUpTo: alone, PerWeek: 10000,
				Categories: []string{"stationery"}, DeliverTo: &mandate.DeliveryAddress{Line1: "1 rue de l'Exemple", PostalCode: "75001", City: "Paris", Country: "FR"}}},
				{Action: "browse_act_k3x9", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}}}}}
	}
	alone, each := card(mandate.PurchaseAsksAbove, 3000), card(mandate.PurchaseAskEachTime, 0)
	plainCard := card(mandate.PurchaseAsksAbove, 3000)
	plainCard.Grants = plainCard.Grants[1:]
	const goes, asks = mandate.OutcomeWithinLimit, mandate.OutcomeOwnerRequired
	for name, c := range map[string]struct {
		card  mandate.Mandate
		toBuy any
		err   error
		out   bool // not from KIFF's gateway
		plain bool // it sends nothing: a write by its steps
		want  mandate.Outcome
	}{
		"in the cart":             {card: alone, toBuy: []any{}, want: goes},
		"the address they signed": {card: alone, toBuy: []any{"1 rue de l'Exemple", "75001"}, want: goes},
		"a newsletter":            {card: alone, toBuy: []any{"a@b.example"}, want: asks},
		"a message left in a field, in the job's own words": {card: alone, toBuy: []any{"Where is my order?"}, plain: true, want: asks},
		"the same on a Card that doesn't buy":               {card: plainCard, toBuy: []any{"Where is my order?"}, plain: true, want: goes},
		"their address, left in its fields":                 {card: alone, toBuy: []any{"75001"}, plain: true, want: goes},
		"a message":                                         {card: alone, toBuy: []any{"Where is my order?"}, want: asks},
		"a form the gateway couldn't vouch for":             {card: alone, want: asks},
		"a word KIFF can't read":                            {card: alone, toBuy: "yes", want: asks},
		"where each purchase asks":                          {card: each, toBuy: []any{}, want: asks},
		"Cards nobody can read":                             {card: alone, toBuy: []any{}, err: errors.New("no database"), want: asks},
		"said by somebody else":                             {card: alone, toBuy: []any{}, out: true},
	} {
		params := map[string]any{GatewayClassParam: "irreversible", GatewayClassByParam: "unknown", GatewayReachesUnboundParam: true}
		if c.plain {
			params = map[string]any{GatewayClassParam: "write"}
		}
		if c.toBuy != nil {
			params[GatewayToBuyParam] = c.toBuy
		}
		ctx := context.Background()
		if !c.out {
			ctx = withGatewaySigned(ctx)
		}
		class, left := takeClass(ctx, domain.Spec{Domain: gatewayDomain}, kiffproposal.ActionProposal{ID: "p1", ActionName: "browse_act_k3x9", Parameters: params})
		if len(left.Parameters) != 0 {
			t.Errorf("%s: kept with the call: %v", name, left.Parameters)
		}
		if c.out {
			if class.toBuy {
				t.Errorf("%s: taken from a caller KIFF didn't sign for", name)
			}
			continue
		}
		h := &ProposalsHandler{mandates: buysBy{cards: []mandate.Mandate{c.card}, at: now, err: c.err}}
		req := mandate.Request{Subject: "shop", Domain: gatewayDomain, Action: "browse_act_k3x9"}
		h.classInto(withClass(ctx, class), "t1", &req)
		d, err := mandate.Trial([]mandate.Mandate{c.card}, req, mandate.UsageFunc(func(string, mandate.Quantity, time.Time) (int64, error) { return 0, nil }), now)
		if err != nil || d.Outcome != c.want {
			t.Errorf("%s: %s (%s) %v, want %s", name, d.Outcome, d.Reason, err, c.want)
		}
	}
}

// The purchase's line says what goes by itself on the shop's pages and what still asks, in every language whole; one that asks
// each time says nothing of it.
func TestAPurchaseSaysWhatItDoesOnTheShopsPages(t *testing.T) {
	p := cardwords.Purchase{Mode: mandate.PurchaseAsksAbove, Currency: "EUR", AloneUpTo: 3000, PerWeek: 10000, FillsIn: true, Categories: []string{"stationery_stores_office_and_school_supply_stores"}}
	line, err := cardwords.PurchaseLine(p, words.Of(words.EN))
	const says = "Buys up to €30.00 a purchase without asking you · to buy, it fills in and clicks on the shop's pages by itself, but a form that asks for your details asks you · "
	if err != nil || !strings.HasPrefix(line, says) && !strings.HasPrefix(line, strings.Replace(says, "€30.00", "€30", 1)) {
		t.Errorf("%q %v", line, err)
	}
	p.FillsIn = false
	if line, _ := cardwords.PurchaseLine(p, words.Of(words.EN)); strings.Contains(line, "fills in") {
		t.Errorf("without the pages: %q", line)
	}
	p.Mode, p.AloneUpTo, p.FillsIn = mandate.PurchaseAskEachTime, 0, true
	if line, _ := cardwords.PurchaseLine(p, words.Of(words.EN)); strings.Contains(line, "fills in") {
		t.Errorf("one that asks each time: %q", line)
	}
}
