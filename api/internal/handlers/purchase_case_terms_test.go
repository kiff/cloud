package handlers

import (
	"context"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/purchase"
	"github.com/kiff/cloud/api/internal/words"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// Invariant: a pay whose case KIFF opened is decided as a purchase at that
// case's most it can charge, in the case's currency, whether the case was
// decided within the Card's limits or waits for the owner. A call with no
// case is not a purchase.
// Category: money
// Attack: a pay decided at an amount other than its case's most, or not as a purchase at all
// Refused: the request carries the case's most and currency, set by KIFF
func TestAPayIsDecidedAtItsCasesMost(t *testing.T) {
	h := &ProposalsHandler{}
	id := auth.Identity{Tenant: "t1"}
	prop := kiffproposal.ActionProposal{ActorID: "agent://buyer", ActionName: "CHECKOUT_PAY",
		Parameters: map[string]any{mandate.PurchaseAmountParam: 1}}
	for _, decided := range []bool{true, false} {
		o := &openedCase{decided: decided, row: purchase.Row{Case: purchase.Case{Currency: "EUR", Price: purchase.Price{Total: 3900, Max: 4200}}}}
		req := h.mandateRequest(withPurchaseOpened(context.Background(), o), id, prop, domain.Spec{}, "")
		if !req.Purchase || req.PurchaseAmount != 4200 || req.PurchaseCurrency != "EUR" {
			t.Fatalf("decided %v: %v %d %q", decided, req.Purchase, req.PurchaseAmount, req.PurchaseCurrency)
		}
	}
	plain := h.mandateRequest(context.Background(), id, prop, domain.Spec{}, "")
	if plain.Purchase || plain.PurchaseAmount != 0 || plain.PurchaseCurrency != "" {
		t.Fatalf("a call with no case: %+v", plain)
	}
}

// Invariant: a pay KIFF opened a case for is asked by its Card's rule alone: what a pay's registration asks on each call
// doesn't ask again what the Card decided, nor hide the case's own ask. Every other reason to ask stays, and a pay with no
// case asks as its registration says.
// Category: money
func TestAPayWithACaseIsAskedByItsCardAlone(t *testing.T) {
	with := func(decided bool) context.Context {
		return withPurchaseOpened(context.Background(), &openedCase{decided: decided, row: purchase.Row{Case: purchase.Case{Currency: "EUR", Price: purchase.Price{Max: 250}}}})
	}
	each, run, fill, buy := words.OwnerAskEachCall, words.OwnerAskRunRecord, words.OwnerAskSealedFill, words.OwnerAskPurchase
	for _, c := range []struct {
		name                 string
		ctx                  context.Context
		ask, tool, why       string
		wantAsk, wantBesides string
	}{
		{"decided by its Card", with(true), each, "", "", "", ""},
		{"waiting for its owner", with(false), each, "", "", buy, ""},
		{"no case", context.Background(), each, "", "", each, ""},
		{"decided, and held by its run", with(true), run, each, "", run, ""},
		{"waiting, and held by its run", with(false), run, each, "", run, buy},
		{"a value from the person's records", with(true), each, "", eachCallWhyRecords, each, ""},
		{"an answer that hands out access", with(true), each, "", eachCallWhyHandsOut, each, ""},
		{"a sealed fill", with(true), fill, "", "", fill, ""},
	} {
		ask, tool := purchaseAsks(c.ctx, c.ask, c.tool, c.why)
		if got := ownerAskFrom(withOwnerAsk(c.ctx, ask)); got != c.wantAsk || tool != c.wantBesides {
			t.Errorf("%s: asks %q beside %q, want %q beside %q", c.name, got, tool, c.wantAsk, c.wantBesides)
		}
	}
}
