package handlers

import (
	"context"
	"errors"
	"testing"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/membership"
	"github.com/kiff/cloud/api/internal/purchase"
)

// The account's card exceptions are its money, read as the card holds are: an agent's runtime key and a connector
// read none of them; an account key, the owner and an admin read all; a member reads a capture_after_end of an agent
// whose holds they read (they manage it, or may answer holds on one they use), and never a capture_no_case, which
// names no agent and pauses the whole account. A scope or a store that can't be read reads none, never "none".
func TestTheCardExceptionsAreReadAsTheCardHoldsAre(t *testing.T) {
	t.Parallel()
	world := newOwnUseWorld(t)
	stray := purchase.CardException{ID: "evt_g", Code: purchase.CaptureNoCase, Card: purchase.AllCards, Merchant: "GADGETS INC", Amount: 4620, Currency: "eur"}
	refunds := purchase.CardException{ID: "evt_r", Code: purchase.CaptureAfterEnd, Card: "card_r", Case: "pc_r", Agent: "refunds", Merchant: "SHOP", Amount: 1200, Currency: "eur"}
	bills := purchase.CardException{ID: "evt_b", Code: purchase.CaptureAfterEnd, Card: "card_b", Case: "pc_b", Agent: "bills", Merchant: "SHOP", Amount: 900, Currency: "eur"}
	h := &MeHandler{ownUse: world.own, cardExceptions: func(context.Context, string) ([]purchase.CardException, error) {
		return []purchase.CardException{stray, refunds, bills}, nil
	}}
	person := func(subject string, role membership.Role) auth.Identity {
		return auth.Identity{Tenant: "acme", Subject: subject, Method: auth.MethodSession, Roles: []string{"member"}, MemberRole: role}
	}
	for name, c := range map[string]struct {
		id   auth.Identity
		want []string // nil: none read
	}{
		"an agent's runtime key":             {id: auth.Identity{Tenant: "acme", Subject: "key_r", Method: auth.MethodAPIKey, APIKey: true, AgentID: "refunds"}},
		"a runtime key bound to no agent":    {id: auth.Identity{Tenant: "acme", Subject: "key_x", Method: auth.MethodAPIKey, APIKey: true}},
		"an agent's key holding admin":       {id: auth.Identity{Tenant: "acme", Subject: "key_a", Method: auth.MethodAPIKey, APIKey: true, AgentID: "refunds", Roles: []string{"admin"}}},
		"a connector":                        {id: auth.Identity{Tenant: "acme", Subject: "key_c", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{auth.RoleConnector, "admin"}}},
		"a full account key":                 {id: auth.Identity{Tenant: "acme", Subject: "key_o", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{"tenant_owner"}}, want: []string{"evt_g", "evt_r", "evt_b"}},
		"a read-only account key":            {id: auth.Identity{Tenant: "acme", Subject: "key_v", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{auth.RoleAccountReader}}, want: []string{"evt_g", "evt_r", "evt_b"}},
		"the owner, from before roles":       {id: auth.Identity{Tenant: "acme", Subject: "owner", Method: auth.MethodSession, Roles: []string{"tenant_owner"}}, want: []string{"evt_g", "evt_r", "evt_b"}},
		"an admin":                           {id: person("ada", membership.RoleAdmin), want: []string{"evt_g", "evt_r", "evt_b"}},
		"the editor who manages Refunds":     {id: person("ed", membership.RoleEditor), want: []string{"evt_r"}},
		"an approver Refunds is shared with": {id: person("maria", membership.RoleApprover), want: []string{"evt_r"}},
		"a viewer Refunds is shared with":    {id: person("paul", membership.RoleViewer), want: []string{}},
	} {
		got, ok := h.cardExceptionsFor(context.Background(), c.id)
		if c.want == nil {
			if ok {
				t.Errorf("%s: read %+v", name, got)
			}
			continue
		}
		ids := []string{}
		for _, x := range got {
			ids = append(ids, x.ID)
		}
		if !ok || len(ids) != len(c.want) {
			t.Errorf("%s: %v (%v), want %v", name, ids, ok, c.want)
			continue
		}
		for i := range ids {
			if ids[i] != c.want[i] {
				t.Errorf("%s: %v, want %v", name, ids, c.want)
				break
			}
		}
	}
	// The store unread: none, never "none".
	down := &MeHandler{ownUse: world.own, cardExceptions: func(context.Context, string) ([]purchase.CardException, error) { return nil, errors.New("down") }}
	if got, ok := down.cardExceptionsFor(context.Background(), person("ada", membership.RoleAdmin)); ok {
		t.Errorf("a failed read: %+v", got)
	}
}
