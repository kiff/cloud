package purchase

import (
	"context"
	"errors"
	"testing"
)

// Invariant: a test tenant recorded on the issuer platform (KIFF_PURCHASE_ACCOUNTS "tenant=platform") has the
// platform's own events read, with no account, and only in the test phase; a tenant on a connected account, and every
// tenant in the live phase, keep the connected-account match
// Category: money
// Attack: the platform's own event, which carries no account, is read for a tenant on a connected account, or in the
// live phase, or a connected account's event is read for the platform's tenant: money from one account approves,
// settles or declines a case on another
// Refused: for a platform tenant in the test phase only an event with no account approves, counts or declines; another
// tenant's event with no account is declined another_account; in the live phase a platform tenant matches nothing
func TestAPlatformTestTenantsEventsAreReadInTheTestPhaseOnly(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	if err := s.SetAccount(ctx, "t_acme", PlatformAccount); err != nil {
		t.Fatal(err)
	}

	// The authorization: a connected account's is declined, the platform's own is approved.
	c := executing(t, s, "pc_plat", "ic_plat")
	if a := s.Authorize(ctx, auth("iauth_plat_acct", "ic_plat", 8570)); a.Approved || a.Reason != DeclineAccount {
		t.Fatalf("a connected account's authorization for the platform's tenant: %+v", a)
	}
	own := auth("iauth_plat", "ic_plat", 8570)
	own.Account = ""
	if a := s.Authorize(ctx, own); !a.Approved {
		t.Fatalf("the platform's own authorization: %+v", a)
	}
	// The capture: a connected account's isn't counted, the platform's own is.
	if _, err := s.RecordMoney(ctx, MoneyEvent{EventID: "evt_plat_acct", Account: "acct_acme", Card: "ic_plat", Kind: EventCapture, Authorization: "iauth_plat", Amount: 8570}); !errors.Is(err, ErrOtherAccount) {
		t.Fatalf("a connected account's capture: %v", err)
	}
	if _, err := s.RecordMoney(ctx, MoneyEvent{EventID: "evt_plat", Account: "", Card: "ic_plat", Kind: EventCapture, Authorization: "iauth_plat", Amount: 8570}); err != nil {
		t.Fatal(err)
	}
	if money, _ := s.Settlement(ctx, c.Tenant, c.CaseID, 1); money.Captured != 8570 {
		t.Fatalf("the platform's own capture: %+v", money)
	}

	// The issuer's decline: the platform's own is applied, by the card's tenant.
	roomFree(t, s)
	d := executing(t, s, "pc_plat_dec", "ic_plat_dec")
	ownDec := auth("iauth_plat_dec", "ic_plat_dec", 8570)
	ownDec.Account = ""
	if a := s.Authorize(ctx, ownDec); !a.Approved {
		t.Fatalf("the second case's authorization: %+v", a)
	}
	if n, err := s.IssuerDeclined(ctx, "acct_acme", "ic_plat_dec", []string{"iauth_plat_dec"}); err != nil || n != 0 {
		t.Fatalf("a connected account's decline for the platform's tenant: %d %v", n, err)
	}
	if n, err := s.IssuerDeclined(ctx, "", "ic_plat_dec", []string{"iauth_plat_dec"}); err != nil || n != 1 {
		t.Fatalf("the platform's own decline: %d %v", n, err)
	}
	if money, _ := s.Settlement(ctx, d.Tenant, d.CaseID, 1); money.Authorized != 0 {
		t.Fatalf("the declined authorization still counts: %+v", money)
	}

	// A tenant on a connected account: the platform's own authorization is declined, and the platform's own decline
	// of its approved request changes nothing (the decline's join finds only a tenant recorded on the platform).
	if err := s.SetAccount(ctx, "t_acme", "acct_acme"); err != nil {
		t.Fatal(err)
	}
	roomFree(t, s)
	conn := executing(t, s, "pc_plat_conn", "ic_plat_conn")
	noAccount := auth("iauth_plat_conn", "ic_plat_conn", 8570)
	noAccount.Account = ""
	if a := s.Authorize(ctx, noAccount); a.Approved || a.Reason != DeclineAccount {
		t.Fatalf("the platform's own authorization for a connected account's tenant: %+v", a)
	}
	if a := s.Authorize(ctx, auth("iauth_plat_conn_ok", "ic_plat_conn", 8570)); !a.Approved {
		t.Fatalf("its own account's authorization: %+v", a)
	}
	if n, err := s.IssuerDeclined(ctx, "", "ic_plat_conn", []string{"iauth_plat_conn_ok"}); err != nil || n != 0 {
		t.Fatalf("the platform's own decline for a connected account's tenant: %d %v", n, err)
	}
	if money, _ := s.Settlement(ctx, conn.Tenant, conn.CaseID, 1); money.Authorized != 8570 {
		t.Fatalf("the platform's own decline took money off a connected account's case: %+v", money)
	}

	// A row recorded with no account fails closed: the platform's own event isn't its tenant's.
	if _, err := s.Pool.Exec(ctx, `UPDATE purchase.accounts SET account = '' WHERE tenant_id = 't_acme'`); err != nil {
		t.Fatal(err)
	}
	roomFree(t, s)
	executing(t, s, "pc_plat_empty", "ic_plat_empty")
	empty := auth("iauth_plat_empty", "ic_plat_empty", 8570)
	empty.Account = ""
	if a := s.Authorize(ctx, empty); a.Approved || a.Reason != DeclineAccount {
		t.Fatalf("the platform's own authorization for a tenant recorded with no account: %+v", a)
	}

	// The live phase: a platform tenant matches nothing, with or without an account. Its case has an approved request
	// (made while the tenant was on its connected account), which the platform's own decline mustn't change.
	live := &Store{Pool: s.Pool, Now: s.Now, Live: true}
	if err := live.SetAccount(ctx, "t_acme", PlatformAccount); err != nil {
		t.Fatal(err)
	}
	roomFree(t, s)
	lc := newCase(t, "pc_plat_live")
	if err := live.Decide(ctx, lc.Tenant, lc.CaseID, 1, open(t, live, lc), owner); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := live.Lease(ctx, lc.Tenant, lc.CaseID, 1, "exe_pc_plat_live"); !ok || err != nil {
		t.Fatalf("lease: %v %v", ok, err)
	}
	if err := live.AttachCard(ctx, lc.Tenant, lc.CaseID, 1, "ic_plat_live"); err != nil {
		t.Fatal(err)
	}
	liveOwn := auth("iauth_plat_live", "ic_plat_live", 8570)
	liveOwn.Account, liveOwn.Livemode = "", true
	if a := live.Authorize(ctx, liveOwn); a.Approved || a.Reason != DeclineAccount {
		t.Fatalf("the platform's own authorization in the live phase: %+v", a)
	}
	if err := live.SetAccount(ctx, "t_acme", "acct_acme"); err != nil {
		t.Fatal(err)
	}
	approvedLive := auth("iauth_plat_live_ok", "ic_plat_live", 8570)
	approvedLive.Livemode = true
	if a := live.Authorize(ctx, approvedLive); !a.Approved {
		t.Fatalf("the live case's own account's authorization: %+v", a)
	}
	if err := live.SetAccount(ctx, "t_acme", PlatformAccount); err != nil {
		t.Fatal(err)
	}
	if n, err := live.IssuerDeclined(ctx, "", "ic_plat_live", []string{"iauth_plat_live_ok"}); err != nil || n != 0 {
		t.Fatalf("the platform's own decline in the live phase: %d %v", n, err)
	}
	if money, _ := live.Settlement(ctx, lc.Tenant, lc.CaseID, 1); money.Authorized != 8570 {
		t.Fatalf("the platform's own decline in the live phase took money off: %+v", money)
	}
}

// The accounts list takes "tenant=platform" beside "tenant=acct_…"; anything else is a bad entry.
func TestThePlatformIsAnAccountsEntry(t *testing.T) {
	accounts, bad := ParseAccounts("t_test=platform, t_two=acct_2, t_bad=platforms, t_none=")
	if bad != 2 || accounts["t_test"] != PlatformAccount || accounts["t_two"] != "acct_2" || len(accounts) != 2 {
		t.Fatalf("accounts %v, bad %d", accounts, bad)
	}
}
