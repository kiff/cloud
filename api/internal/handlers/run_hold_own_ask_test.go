package handlers

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"
)

// holdCall decides one call as a gateway call is decided, through classInto
// and the authorizer, on a Card with onExceed that opens the irreversible
// and money classes and counts 10 calls a day. It returns the decision and
// whether a hold was kept.
func holdCall(t *testing.T, onExceed string, cls callClass, hold bool, toolAsk string) (mandate.Decision, bool) {
	t.Helper()
	at := time.Date(2026, 12, 10, 8, 0, 0, 0, time.UTC)
	store := mandate.NewMemoryStore()
	store.SetClock(func() time.Time { return at })
	if err := store.Issue(context.Background(), mandate.Mandate{ID: "card", TenantID: "t1", Subject: "claude", OnExceed: onExceed,
		Grants:     []mandate.Grant{{Action: "send_note", Opens: []mandate.Opening{{Class: mandate.ClassIrreversible}, {Class: mandate.ClassMoney}}}},
		Aggregates: []mandate.Aggregate{{Quantity: mandate.Quantity{Kind: mandate.KindCount}, Limit: 10, Window: mandate.WindowCalendarDay}}}, "owner"); err != nil {
		t.Fatal(err)
	}
	ctx := withClass(context.Background(), cls)
	if hold {
		ctx = withOwnerAsk(ctx, words.OwnerAskRunRecord)
		ctx = withToolOwnerAsk(ctx, toolAsk)
	} else {
		ctx = withOwnerAsk(ctx, toolAsk)
	}
	req := mandate.Request{Subject: "claude", Action: "send_note", Domain: "notes", Parameters: map[string]int64{},
		OwnerAsk: ownerAskFrom(ctx), OwnerAskWhy: ownerAskWhyFrom(ctx)}
	(&ProposalsHandler{}).classInto(ctx, "t1", &req)
	d, err := mandate.NewAuthorizer(store, nil, func() time.Time { return at }).Authorize(context.Background(), "t1", "p1", req)
	if err != nil {
		t.Fatal(err)
	}
	ex, found, _ := store.GetException(context.Background(), "t1", "p1")
	if found && ex.Request.OwnerAsk != req.OwnerAsk {
		t.Fatalf("the hold's code: %q, want %q", ex.Request.OwnerAsk, req.OwnerAsk)
	}
	return d, found
}

// Invariant: the run's hold (KIFF-Hold, run_record) only ever adds an ask. A call that asks its owner on its own — a money call, an irreversible call no review classed, a reviewed one no count answers, or a tool's own code beside the hold — is refused by a Card set to stop with the hold exactly as without it; on a Card that comes home it's held once, with the run's code. Only a call that asks nothing on its own, or whose own ask a counted opening answers, comes home from a Card set to stop.
// Category: authority
// Attack: a runtime adds KIFF-Hold to a money or unreviewed irreversible call, or to a tool that asks each call, on a Card set to stop, so the refusal it would get becomes an ask the owner may approve
// Refused: with or without the hold, a Card set to stop refuses those calls and holds nothing; the hold comes home only where the call's own ask wouldn't stand
func TestARunsHoldNeverTurnsAStopIntoAnAsk(t *testing.T) {
	for _, c := range []struct {
		name    string
		cls     callClass
		toolAsk string
		stopped bool // a Card set to stop refuses it without the hold
	}{
		{"money", callClass{class: mandate.ClassMoney}, "", true},
		{"unreviewed irreversible", callClass{class: mandate.ClassIrreversible}, "", true},
		{"a tool that asks each call", callClass{class: "write"}, words.OwnerAskEachCall, true},
		{"a sealed money tool", callClass{class: mandate.ClassMoney, reviewed: true}, words.OwnerAskSealedMoney, true},
		{"a counted reviewed irreversible call", callClass{class: mandate.ClassIrreversible, reviewed: true}, "", false},
		{"a write", callClass{class: "write"}, "", false},
	} {
		without, heldWithout := holdCall(t, mandate.OnExceedRefuse, c.cls, false, c.toolAsk)
		with, heldWith := holdCall(t, mandate.OnExceedRefuse, c.cls, true, c.toolAsk)
		rawWith, _ := json.Marshal(with)
		if c.stopped {
			if without.Allowed() || heldWithout || without.Outcome == mandate.OutcomeOwnerRequired {
				t.Fatalf("%s: a Card set to stop, without the hold: %+v", c.name, without)
			}
			if with.Allowed() || heldWith || with.Outcome != without.Outcome {
				t.Errorf("%s: the hold turned the Card's stop into %s (held %v), want %s", c.name, rawWith, heldWith, without.Outcome)
			}
		} else if with.Outcome != mandate.OutcomeOwnerRequired || !heldWith {
			t.Errorf("%s: the run's hold on a Card set to stop: %s (held %v)", c.name, rawWith, heldWith)
		}
		// On a Card that comes home, the hold holds it once, with the run's code.
		if home, held := holdCall(t, mandate.OnExceedOwner, c.cls, true, c.toolAsk); home.Outcome != mandate.OutcomeOwnerRequired || !held {
			t.Errorf("%s: the run's hold on a Card that comes home: %+v (held %v)", c.name, home, held)
		}
	}
}

// Invariant: the call's own ask beside the run's hold (kiff_owner_ask_tool) is a fact about the call: taken out before it's compared, recorded or decided, read only from the gateway's domain, and read as asking even when its value isn't a code KIFF knows.
// Category: authority
// Attack: an agent sends kiff_owner_ask_tool to change what a yes binds, or a made-up value so that its own ask is dropped and the hold comes home from a Card set to stop
// Refused: the parameter never stays in the call; another domain's reads as nothing; an unknown value still asks
func TestTheCallsOwnAskBesideTheHoldIsTakenOut(t *testing.T) {
	gw, other := domain.Spec{Domain: gatewayDomain}, domain.Spec{Domain: "runtime"}
	prop := kiffproposal.ActionProposal{Parameters: map[string]any{"id": "inv-1",
		GatewayOwnerAskParam:     words.OwnerAskRunRecord,
		GatewayOwnerAskToolParam: words.OwnerAskSealedMoney}}
	code, rest := takeToolOwnerAsk(gw, prop)
	if code != words.OwnerAskSealedMoney {
		t.Fatalf("the own ask: %q", code)
	}
	if _, in := rest.Parameters[GatewayOwnerAskToolParam]; in {
		t.Fatal("the own ask stayed in")
	}
	if _, in := prop.Parameters[GatewayOwnerAskToolParam]; !in {
		t.Fatal("the caller's map changed")
	}
	if code, _ := takeToolOwnerAsk(other, prop); code != "" {
		t.Fatalf("another domain's own ask was read: %q", code)
	}
	if code, _ := takeToolOwnerAsk(gw, kiffproposal.ActionProposal{Parameters: map[string]any{GatewayOwnerAskToolParam: "made_up"}}); code == "" {
		t.Fatal("an unknown own ask was read as none")
	}
	// takeOwnerAsk takes it too: compared and recorded without it.
	if code, rest := takeOwnerAsk(gw, prop); code != words.OwnerAskRunRecord || len(rest.Parameters) != 1 || rest.Parameters["id"] != "inv-1" {
		t.Fatalf("takeOwnerAsk: %q %v", code, rest.Parameters)
	}
}
