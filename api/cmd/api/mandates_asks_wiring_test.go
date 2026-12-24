package main

import (
	"io"
	"log/slog"
	"testing"

	"github.com/kiff/cloud/api/internal/asks"
	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/handlers"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/receipt"
)

// The router KIFF runs wires a computer's asks both ways: the mandates
// handler closes the ask a phone's approve-once answers, and the asks handler
// can tell the holds only the phone answers. Without the first, the approval
// goes through, the ask stays open until it expires and counts as a miss, and
// enough of them pause the person's own computer. Without the second, no
// approve-once ask is ever taken.
func TestTheRouterWiresAnApproveOnceToItsAsk(t *testing.T) {
	var gotMandates *handlers.MandatesHandler
	var gotAsks *handlers.AsksHandler
	builtMandates = func(m *handlers.MandatesHandler, a *handlers.AsksHandler) { gotMandates, gotAsks = m, a }
	t.Cleanup(func() { builtMandates = nil })
	resolver := auth.NewMapResolver()
	newRouter(routerDeps{
		provider: auth.NewStubProvider(resolver), apiKeyStore: auth.NewMemoryAPIKeyStore(),
		walletNonceStore: auth.NewMemoryWalletNonceStore(), walletStore: auth.NewMemoryWalletStore(),
		receiptStore: receipt.NewMemoryStore(), resolver: resolver, logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		mandateStore: mandate.NewMemoryStore(), deviceStore: auth.NewMemoryDeviceStore(), asks: asks.NewMemoryStore(),
	})
	if gotMandates == nil || gotAsks == nil {
		t.Fatalf("the router built mandates %v and asks %v", gotMandates != nil, gotAsks != nil)
	}
	if !gotMandates.ClosesAsks() {
		t.Error("KIFF keeps asks, yet an approve-once closes none")
	}
	if !gotAsks.ChecksPhoneOnly() {
		t.Error("the asks handler can't tell a hold only the phone answers, so it takes no approve-once ask")
	}
}

// With no asks kept, the mandates handler has no closer.
func TestNoAsksNoCloser(t *testing.T) {
	if handlers.NewMandatesHandler(mandate.NewMemoryStore(), nil, mandatesAsks(routerDeps{})).ClosesAsks() {
		t.Fatal("no asks, yet a closer")
	}
}

// A confirm signed together with a taf's switch counts only after it (after_with), so the router KIFF runs gives the
// mandates handler the record the switch's check writes to. Without it every such confirm is refused.
func TestTheRouterWiresAPairedConfirmToTheOtherRequest(t *testing.T) {
	var got *handlers.MandatesHandler
	builtMandates = func(m *handlers.MandatesHandler, _ *handlers.AsksHandler) { got = m }
	t.Cleanup(func() { builtMandates = nil })
	resolver, made := auth.NewMapResolver(), auth.NewMemorySignedRequests()
	newRouter(routerDeps{
		provider: auth.NewStubProvider(resolver), apiKeyStore: auth.NewMemoryAPIKeyStore(),
		walletNonceStore: auth.NewMemoryWalletNonceStore(), walletStore: auth.NewMemoryWalletStore(),
		receiptStore: receipt.NewMemoryStore(), resolver: resolver, logger: slog.New(slog.NewTextHandler(io.Discard, nil)),
		mandateStore: mandate.NewMemoryStore(), signedRequests: made,
	})
	if got == nil || got.SignedRequests() != made {
		t.Fatal("the confirm doesn't read the record that the other request's check writes to")
	}
}
