package handlers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/agents"
	"github.com/kiff/cloud/api/internal/domain"
	"github.com/kiff/cloud/api/internal/mandate"
	"github.com/kiff/cloud/api/internal/words"
)

// unreadAgents can't be read.
type unreadAgents struct{ agents.Store }

func (unreadAgents) Get(context.Context, string, string) (agents.Agent, error) {
	return agents.Agent{}, errors.New("down")
}

// Invariant: a taf keeps its own list with no Card, and nothing else goes without one
// Category: authority
// Attack: an agent of the account's own, an archived taf, a taf of another account, a call the gateway didn't mark, or a
// caller that marks its own, runs with no Card; a Card in force that holds or refuses the call is passed over, or one that
// ran out or was withdrawn frees the taf; or the call is more than a write on its list: a delete, money, one that reaches
// someone, or one the person asked to be asked about
// Refused: each needs its Card, and so does every call while KIFF can't read who is a taf
func TestATafKeepsItsOwnListWithNoCard(t *testing.T) {
	ctx := t.Context()
	store := agents.NewMemoryStore()
	at := time.Now()
	for _, a := range []agents.Agent{{TenantID: "tenant-a", ID: "rae", Kind: agents.KindTaf}, {TenantID: "tenant-a", ID: "mine"},
		{TenantID: "tenant-a", ID: "gone", Kind: agents.KindTaf}, {TenantID: "tenant-b", ID: "theirs", Kind: agents.KindTaf}} {
		a.CreatedAt = at
		if err := store.Create(ctx, a); err != nil {
			t.Fatal(err)
		}
	}
	if err := store.Archive(ctx, "tenant-a", "gone", at); err != nil {
		t.Fatal(err)
	}
	gatewaySpec := domain.Spec{Domain: gatewayDomain, Actions: []domain.ActionSpec{{Name: "create_item_q1", RequiresAuthority: true}}}
	for name, row := range map[string]struct {
		agent   string
		outcome mandate.Outcome
		marked  bool // the call carries the own-list mark
		signed  bool // KIFF's gateway signed it
		agents  agents.Store
		runs    bool
	}{
		"a taf, no Card": {"rae", mandate.OutcomeNotCovered, true, true, store, true},
		"a taf whose item Card ran out or was withdrawn": {"rae", mandate.OutcomeExpired, true, true, store, false},

		"a tool that isn't its list":        {"rae", mandate.OutcomeNotCovered, false, true, store, false},
		"a mark KIFF's gateway didn't make": {"rae", mandate.OutcomeNotCovered, true, false, store, false},
		"an agent of the account's own":     {"mine", mandate.OutcomeNotCovered, true, true, store, false},
		"an archived taf":                   {"gone", mandate.OutcomeNotCovered, true, true, store, false},
		"another account's taf":             {"theirs", mandate.OutcomeNotCovered, true, true, store, false},
		"an agent KIFF doesn't know":        {"nobody", mandate.OutcomeNotCovered, true, true, store, false},
		"who is a taf can't be read":        {"rae", mandate.OutcomeNotCovered, true, true, unreadAgents{}, false},
		"a Card in force that asks":         {"rae", mandate.OutcomeOwnerRequired, true, true, store, false},
		"a Card in force at its limit":      {"rae", mandate.OutcomeLimitReached, true, true, store, false},
	} {
		h := &ProposalsHandler{mandates: &stubMandates{decision: mandate.Decision{Outcome: row.outcome}}, logger: testLogger(), tenants: noRuntime{}, agents: row.agents}
		prop := propForTest(row.agent)
		prop.ActionName, prop.Parameters = "create_item_q1", map[string]any{GatewayClassParam: "write"}
		if row.marked {
			prop.Parameters[GatewayOwnListParam] = true
		}
		cctx := ctx
		if row.signed {
			cctx = withGatewaySigned(ctx)
		}
		class, taken := takeClass(cctx, gatewaySpec, prop)
		if _, left := taken.Parameters[GatewayOwnListParam]; left && row.signed {
			t.Errorf("%s: the mark stays in what's recorded", name)
		}
		if _, refused := h.mandateRefusal(withClass(cctx, class), keyBoundTo(row.agent), taken, gatewaySpec, "requested"); refused == row.runs {
			t.Errorf("%s: refused %v, want runs %v", name, refused, row.runs)
		}
	}
}

// Invariant: a taf's own list runs with no Card only as a plain read or write that nobody asked to be asked about
// Category: authority
// Attack: the person turned on "ask me each time" for adding an item, or the call fills a saved sign-in, reaches someone,
// deletes, pays, or may be more than a write, and with no Card KIFF lets it run
// Refused: each, decided and tried; a read or a write at its floor runs
func TestATafsOwnListIsOnlyPlainWork(t *testing.T) {
	store := agents.NewMemoryStore()
	if err := store.Create(t.Context(), agents.Agent{TenantID: "tenant-a", ID: "rae", Kind: agents.KindTaf, CreatedAt: time.Now()}); err != nil {
		t.Fatal(err)
	}
	gatewaySpec := domain.Spec{Domain: gatewayDomain, Actions: []domain.ActionSpec{{Name: "create_item_q1", RequiresAuthority: true}}}
	for name, row := range map[string]struct {
		params map[string]any
		ask    string
		runs   bool
	}{
		"a write":                  {map[string]any{GatewayClassParam: "write", GatewayClassFloorParam: "write"}, "", true},
		"a read":                   {map[string]any{GatewayClassParam: "read", GatewayClassFloorParam: "read"}, "", true},
		"a delete":                 {map[string]any{GatewayClassParam: "delete"}, "", false},
		"money":                    {map[string]any{GatewayClassParam: "money"}, "", false},
		"it can't be undone":       {map[string]any{GatewayClassParam: "irreversible"}, "", false},
		"a write that may be more": {map[string]any{GatewayClassParam: "write", GatewayClassFloorParam: "irreversible"}, "", false},
		"it reaches someone":       {map[string]any{GatewayClassParam: "write", GatewayReachesUnboundParam: true}, "", false},
		"the person's own ask":     {map[string]any{GatewayClassParam: "write"}, words.OwnerAskEachCall, false},
		"a saved sign-in":          {map[string]any{GatewayClassParam: "write"}, words.OwnerAskSealedFill, false},
		"a hold on the taf's run":  {map[string]any{GatewayClassParam: "write"}, mandate.OwnerAskRunRecord, false},
	} {
		h := &ProposalsHandler{mandates: &stubMandates{decision: mandate.Decision{Outcome: mandate.OutcomeNotCovered}}, logger: testLogger(), tenants: noRuntime{}, agents: store}
		prop := propForTest("rae")
		prop.ActionName, prop.Parameters = "create_item_q1", row.params
		prop.Parameters[GatewayOwnListParam] = true
		class, taken := takeClass(withGatewaySigned(t.Context()), gatewaySpec, prop)
		ctx := withOwnerAsk(withClass(withGatewaySigned(t.Context()), class), row.ask)
		if _, refused := h.mandateRefusal(ctx, keyBoundTo("rae"), taken, gatewaySpec, "requested"); refused == row.runs {
			t.Errorf("%s: refused %v, want runs %v", name, refused, row.runs)
		}
		req := h.mandateRequest(ctx, keyBoundTo("rae"), taken, gatewaySpec, gatewayTrialState)
		if tried, _ := h.ownListCall(ctx, "tenant-a", "rae", req, mandate.Decision{Outcome: mandate.OutcomeNotCovered}); tried != row.runs {
			t.Errorf("%s: tried %v, want %v", name, tried, row.runs)
		}
	}
}
