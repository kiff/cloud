package handlers

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/kiff/cloud/api/internal/auth"
	"github.com/kiff/cloud/api/internal/billing"
	"github.com/kiff/cloud/api/internal/membership"
)

type downRates struct{ billing.DiscountStore }

func (downRates) Open(context.Context, string) (billing.Discount, bool, error) {
	return billing.Discount{}, false, errors.New("down")
}

// /v1/me says the account's rate as a checkout reads it (on, in force, its
// coupon made), and only to whoever manages the account's billing.
func TestMeSaysTheRateToWhoeverManagesBilling(t *testing.T) {
	t.Parallel()
	now := time.Date(2026, 12, 4, 18, 0, 0, 0, time.UTC)
	rates := billing.NewMemoryDiscounts()
	d := billing.Discount{ID: "disc_1", TenantID: "acme", Rate: 20, Covers: billing.CoversBoth, Why: "nonprofit",
		StartsAt: now.Add(-time.Hour), EndsAt: time.Date(2027, 6, 1, 0, 0, 0, 0, time.UTC), CouponID: "coup_1"}
	if err := rates.Create(context.Background(), d); err != nil {
		t.Fatal(err)
	}
	on := true
	h := &MeHandler{rates: rates, ratesOn: func(context.Context) bool { return on }, now: func() time.Time { return now }}
	person := func(role membership.Role) auth.Identity {
		return auth.Identity{Tenant: "acme", Subject: "p", Method: auth.MethodSession, Roles: []string{"member"}, MemberRole: role}
	}
	owner := auth.Identity{Tenant: "acme", Subject: "owner", Method: auth.MethodSession, Roles: []string{"tenant_owner"}}
	for name, c := range map[string]struct {
		id   auth.Identity
		sees bool
	}{
		"the owner":               {owner, true},
		"an admin":                {person(membership.RoleAdmin), true},
		"a full account key":      {auth.Identity{Tenant: "acme", Subject: "key_o", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{"tenant_owner"}}, true},
		"an editor":               {person(membership.RoleEditor), false},
		"a viewer":                {person(membership.RoleViewer), false},
		"an agent's runtime key":  {auth.Identity{Tenant: "acme", Subject: "key_r", Method: auth.MethodAPIKey, APIKey: true, AgentID: "refunds"}, false},
		"an agent's key as admin": {auth.Identity{Tenant: "acme", Subject: "key_a", Method: auth.MethodAPIKey, APIKey: true, AgentID: "refunds", Roles: []string{"admin"}}, false},
		"a connector":             {auth.Identity{Tenant: "acme", Subject: "key_c", Method: auth.MethodAPIKey, APIKey: true, Roles: []string{auth.RoleConnector, "admin"}}, false},
		"another account's owner": {auth.Identity{Tenant: "other", Subject: "o2", Method: auth.MethodSession, Roles: []string{"tenant_owner"}}, false},
	} {
		got := h.rateOf(context.Background(), c.id)
		if (got != nil) != c.sees {
			t.Errorf("%s: %+v", name, got)
		}
	}
	got := h.rateOf(context.Background(), owner)
	if got == nil || *got != (MeRate{Percent: 20, Covers: "both", Until: "2027-05-31"}) {
		t.Fatalf("the rate: %+v", got)
	}
	// Off: none, whatever is stored.
	on = false
	if got := h.rateOf(context.Background(), owner); got != nil {
		t.Fatalf("off: %+v", got)
	}
	on = true
	// Its coupon not made yet: no checkout carries it, so none is said.
	nc := d
	nc.ID, nc.TenantID, nc.CouponID = "disc_2", "beta", ""
	if err := rates.Create(context.Background(), nc); err != nil {
		t.Fatal(err)
	}
	betaOwner := owner
	betaOwner.Tenant = "beta"
	if got := h.rateOf(context.Background(), betaOwner); got != nil {
		t.Fatalf("no coupon: %+v", got)
	}
	// Past its date, though the sweep hasn't ended it yet: none.
	h.now = func() time.Time { return d.EndsAt }
	if got := h.rateOf(context.Background(), owner); got != nil {
		t.Fatalf("past its date: %+v", got)
	}
	h.now = func() time.Time { return now }
	// Ended: none.
	if err := rates.End(context.Background(), "disc_1", now); err != nil {
		t.Fatal(err)
	}
	if got := h.rateOf(context.Background(), owner); got != nil {
		t.Fatalf("ended: %+v", got)
	}
	// Unreadable: left out.
	down := &MeHandler{rates: downRates{}, ratesOn: func(context.Context) bool { return true }}
	if got := down.rateOf(context.Background(), owner); got != nil {
		t.Fatalf("down: %+v", got)
	}
}
