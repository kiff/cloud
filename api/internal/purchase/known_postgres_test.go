package purchase

import (
	"context"
	"testing"
	"time"
)

// settleOrdered takes c's pay through an authorization at id (network id and
// acquirer as given), its capture, and planque's ordered answer.
func settleOrdered(t *testing.T, s *Store, c Case, card, authID, network, acquirer string, amount int64) Verdict {
	t.Helper()
	ctx := context.Background()
	a := auth(authID, card, amount)
	a.MerchantNetworkID, a.Acquirer = network, acquirer
	if ans := s.Authorize(ctx, a); !ans.Approved {
		t.Fatalf("authorization %s: %+v", authID, ans)
	}
	if _, err := s.RecordMoney(ctx, MoneyEvent{EventID: "evt_" + authID, Account: "acct_acme", Card: card, Kind: EventCapture, Authorization: authID, Amount: amount}); err != nil {
		t.Fatal(err)
	}
	holder := "exe_" + c.CaseID
	if err := s.Submitted(ctx, c.Tenant, c.CaseID, 1, holder, "g1", "as_"+authID); err != nil {
		t.Fatal(err)
	}
	sub, err := s.Submission(ctx, c.Tenant, c.CaseID, 1, holder, "as_"+authID)
	if err != nil {
		t.Fatal(err)
	}
	v, err := (&Reconciler{Store: s, Wait: 15 * time.Minute}).Settle(ctx, sub, Pulled{Outcome: "ordered", Last4: "1234", OrderRef: "PL-" + authID})
	if err != nil {
		t.Fatal(err)
	}
	return v
}

// roomFree frees the Card's room, so one test can open more cases than a day's room holds.
func roomFree(t *testing.T, s *Store) {
	t.Helper()
	if _, err := s.Pool.Exec(context.Background(), `TRUNCATE purchase.room; UPDATE purchase.cases SET reserved = 0`); err != nil {
		t.Fatal(err)
	}
}

func knownCount(t *testing.T, s *Store, table string) (n int) {
	t.Helper()
	if err := s.Pool.QueryRow(context.Background(), `SELECT count(*) FROM purchase.`+table).Scan(&n); err != nil {
		t.Fatal(err)
	}
	return
}

// Invariant: a shop KIFF knows is held to the issuer identities it learned or the owner allowed
// Category: money
// Attack: after a first purchase at a shop, a later authorization at "the same shop" comes through another merchant account or acquirer (a reseller whose descriptor carries the shop's name, a hijacked checkout), and is approved on the name alone
// Refused: the key's first settled, reconciled order teaches KIFF its network id and acquirer, with an audit row; a later case at the same site and seller paying through another identity is declined (merchant) and asked of the owner once; nothing is added until the owner allows it, and then that identity is approved
func TestAKnownShopIsHeldToItsIdentitiesAndAChangeIsTheOwners(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	first := executing(t, s, "pc_known_1", "ic_known_1")
	if v := settleOrdered(t, s, first, "ic_known_1", "iauth_known_1", "NET-111", "ACQ-1", 8570); v != VerdictOrdered {
		t.Fatalf("the first purchase: %s", v)
	}
	k := KeyOf(first)
	if d, err := s.Descriptor(ctx, first.Tenant, k); err != nil || d != "PAPETERIE LUMIERE LYON" {
		t.Fatalf("the learned descriptor: %q %v", d, err)
	}
	if n := knownCount(t, s, "known_merchants"); n != 1 {
		t.Fatalf("known: %d", n)
	}
	var how, by string
	_ = s.Pool.QueryRow(ctx, `SELECT change, by_whom FROM purchase.merchant_changes`).Scan(&how, &by)
	if how != ChangeLearned || by != "kiff" {
		t.Fatalf("the audit row: %s by %s", how, by)
	}

	// The same shop through its known identity: approved.
	roomFree(t, s)
	same := executing(t, s, "pc_known_2", "ic_known_2")
	a := auth("iauth_known_2", "ic_known_2", 8570)
	a.MerchantNetworkID, a.Acquirer = "NET-111", "ACQ-1"
	if ans := s.Authorize(ctx, a); !ans.Approved {
		t.Fatalf("the known identity: %+v", ans)
	}
	_ = same

	// Another merchant account under the shop's name: declined, asked once (a retry asks nothing more), nothing added.
	roomFree(t, s)
	other := executing(t, s, "pc_known_3", "ic_known_3")
	for i, id := range []string{"iauth_known_3", "iauth_known_3b"} {
		b := auth(id, "ic_known_3", 8570)
		b.MerchantNetworkID, b.Acquirer, b.MerchantName = "NET-999", "ACQ-9", "PAPETERIE LUMIERE MARKETPLACE"
		if ans := s.Authorize(ctx, b); ans.Approved || ans.Reason != DeclineMerchant {
			t.Fatalf("another identity (%d): %+v", i, ans)
		}
	}
	asks, err := s.MerchantAsks(ctx, other.Tenant)
	if err != nil || len(asks) != 1 || asks[0].Merchant != (MerchantID{NetworkID: "NET-999", Acquirer: "ACQ-9"}) || asks[0].Descriptor != "PAPETERIE LUMIERE MARKETPLACE" || asks[0].Key != k {
		t.Fatalf("the ask: %+v %v", asks, err)
	}
	if n := knownCount(t, s, "known_merchants"); n != 1 {
		t.Fatalf("added before the owner allowed it: %d", n)
	}
	// Its order can't teach KIFF anything either: it was never approved.
	if learned, err := s.LearnMerchant(ctx, other.Tenant, other.CaseID, 1, Settlement{Money: MoneyCaptured}); learned || err != nil {
		t.Fatalf("learned from a declined case: %v %v", learned, err)
	}

	// The owner allows it: added once, with its audit row; a second allow finds nothing pending.
	if err := s.AllowMerchant(ctx, other.Tenant, asks[0].ID, "owner-1"); err != nil {
		t.Fatal(err)
	}
	if err := s.AllowMerchant(ctx, other.Tenant, asks[0].ID, "owner-1"); err != ErrNoAsk {
		t.Fatalf("allowed twice: %v", err)
	}
	if n := knownCount(t, s, "known_merchants"); n != 2 {
		t.Fatalf("known after the owner's yes: %d", n)
	}
	_ = s.Pool.QueryRow(ctx, `SELECT change, by_whom FROM purchase.merchant_changes WHERE network_id = 'NET-999'`).Scan(&how, &by)
	if how != ChangeAllowed || by != "owner-1" {
		t.Fatalf("the allow's audit row: %s by %s", how, by)
	}
	roomFree(t, s)
	next := executing(t, s, "pc_known_4", "ic_known_4")
	c := auth("iauth_known_4", "ic_known_4", 8570)
	c.MerchantNetworkID, c.Acquirer = "NET-999", "ACQ-9"
	if ans := s.Authorize(ctx, c); !ans.Approved {
		t.Fatalf("the allowed identity: %+v", ans)
	}
	_ = next
}

// Invariant: KIFF learns a shop only from its first settled, reconciled order
// Category: money
// Attack: an over-capture, an order with only an authorization standing, or a later order at a key KIFF already knows teaches KIFF a new identity, so a merchant account the owner never saw is trusted
// Refused: an order whose money isn't exactly captured, or has an exception, teaches nothing; a key that already has entries learns nothing more from a later order
func TestOnlyAKeysFirstCleanOrderTeachesKIFF(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	c := executing(t, s, "pc_learn_1", "ic_learn_1")
	a := auth("iauth_learn_1", "ic_learn_1", 8570)
	a.MerchantNetworkID, a.Acquirer = "NET-1", "ACQ-1"
	if ans := s.Authorize(ctx, a); !ans.Approved {
		t.Fatalf("authorization: %+v", ans)
	}
	if err := s.Finish(ctx, c.Tenant, c.CaseID, 1, "exe_pc_learn_1", OutcomeOrdered, ""); err != nil {
		t.Fatal(err)
	}
	for name, money := range map[string]Settlement{
		"authorized only": {Money: MoneyAuthorized},
		"an exception":    {Money: MoneyCaptured, Exception: true},
		"captured less":   {Money: MoneyCapturedLess},
	} {
		if learned, err := s.LearnMerchant(ctx, c.Tenant, c.CaseID, 1, money); learned || err != nil {
			t.Errorf("%s: learned %v %v", name, learned, err)
		}
	}
	if learned, err := s.LearnMerchant(ctx, c.Tenant, c.CaseID, 1, Settlement{Money: MoneyCaptured}); !learned || err != nil {
		t.Fatalf("the clean order: %v %v", learned, err)
	}
	// A key with entries learns nothing more, even from a clean order through another identity (it would have been
	// declined live; here it's forced, to show the store refuses it too).
	roomFree(t, s)
	d := executing(t, s, "pc_learn_2", "ic_learn_2")
	if _, err := s.Pool.Exec(ctx, `INSERT INTO purchase.authorizations (authorization_id, tenant_id, case_id, version, approved, reason, amount, at, merchant_network_id, acquirer)
		VALUES ('iauth_forced', $1, $2, 1, true, 'matches_case', 8570, now(), 'NET-2', 'ACQ-2')`, d.Tenant, d.CaseID); err != nil {
		t.Fatal(err)
	}
	if err := s.Finish(ctx, d.Tenant, d.CaseID, 1, "exe_pc_learn_2", OutcomeOrdered, ""); err != nil {
		t.Fatal(err)
	}
	if learned, err := s.LearnMerchant(ctx, d.Tenant, d.CaseID, 1, Settlement{Money: MoneyCaptured}); learned || err != nil {
		t.Fatalf("a known key learned again: %v %v", learned, err)
	}
	if n := knownCount(t, s, "known_merchants"); n != 1 {
		t.Fatalf("known: %d", n)
	}
}

// Invariant: a marketplace's sellers are each their own shop
// Category: money
// Attack: a site that takes payments for many sellers is pinned to its first seller's merchant account, so every other seller there is declined, or one seller's identity is trusted for another
// Refused: another seller at the same site is another key: its first purchase is held to the name, country and category, not to the first seller's identities
func TestAnotherSellerAtTheSameSiteIsAnotherKey(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	first := executing(t, s, "pc_mkt_1", "ic_mkt_1")
	if v := settleOrdered(t, s, first, "ic_mkt_1", "iauth_mkt_1", "NET-A", "ACQ-A", 8570); v != VerdictOrdered {
		t.Fatalf("the first seller: %s", v)
	}
	// The same site, another seller: its own key, with no entries yet.
	c := newCase(t, "pc_mkt_2")
	c.Merchant.Name = "Autre Vendeur"
	c.Merchant.Match = Match{NameKey: Fold("Autre Vendeur")}
	if KeyOf(c).Site != KeyOf(first).Site || KeyOf(c) == KeyOf(first) {
		t.Fatalf("keys: %+v %+v", KeyOf(c), KeyOf(first))
	}
	if err := s.Decide(ctx, c.Tenant, c.CaseID, 1, open(t, s, c), owner); err != nil {
		t.Fatal(err)
	}
	if _, ok, err := s.Lease(ctx, c.Tenant, c.CaseID, 1, "exe_pc_mkt_2"); !ok || err != nil {
		t.Fatalf("lease: %v %v", ok, err)
	}
	if err := s.AttachCard(ctx, c.Tenant, c.CaseID, 1, "ic_mkt_2"); err != nil {
		t.Fatal(err)
	}
	a := auth("iauth_mkt_2", "ic_mkt_2", 8570)
	a.MerchantName, a.MerchantNetworkID, a.Acquirer = "AUTRE VENDEUR PARIS", "NET-B", "ACQ-B"
	if ans := s.Authorize(ctx, a); !ans.Approved {
		t.Fatalf("another seller's first purchase: %+v", ans)
	}
}

// Invariant: the shop's own category holds at authorization when its read names one
// Category: money
// Attack: a case for a stationery shop is authorized in another category the Card also allows
// Refused: with the case's merchant category code set, an authorization under another code is declined (category), even in a category the Card allows
func TestTheShopsOwnCategoryHoldsAtAuthorization(t *testing.T) {
	r := Row{State: StateExecuting, ValidUntil: time.Unix(2_000_000_000, 0), Case: Case{Currency: "EUR",
		Grant:    Grant{Categories: []string{"stationery_office_supplies_printing_and_writing_paper", "book_stores"}},
		Merchant: Merchant{Category: "5943", Country: "FR", Match: Match{NameKey: Fold("Papeterie Lumière")}},
		Price:    Price{Max: 10000}}}
	a := auth("iauth_cat", "ic_cat", 8570)
	if ans := Check(r, a, time.Unix(1_900_000_000, 0)); !ans.Approved {
		t.Fatalf("its own category: %+v", ans)
	}
	a.Category, a.CategoryCode = "book_stores", "5942"
	if ans := Check(r, a, time.Unix(1_900_000_000, 0)); ans.Approved || ans.Reason != DeclineCategory {
		t.Fatalf("another category the Card allows: %+v", ans)
	}
}

// Invariant: an empty merchant identity is never learned, asked about, allowed or matched
// Category: money
// Attack: an issuer that leaves the network merchant id out teaches a key ("", ""), which then matches any later merchant that also sends none; or a mismatch with no id becomes an ask the owner allows, adding the same empty entry
// Refused: a first order with no network id teaches nothing; at a key with entries an authorization with no network id is declined (merchant) and asks nothing; an ask with no network id is never allowed
func TestAnEmptyMerchantIdentityIsNeverLearnedAskedOrAllowed(t *testing.T) {
	s, _ := testStore(t)
	ctx := context.Background()
	empty := executing(t, s, "pc_empty_1", "ic_empty_1")
	if v := settleOrdered(t, s, empty, "ic_empty_1", "iauth_empty_1", "", "", 8570); v != VerdictOrdered {
		t.Fatalf("the first order: %s", v)
	}
	if n := knownCount(t, s, "known_merchants"); n != 0 {
		t.Fatalf("learned an empty identity: %d", n)
	}
	// A key KIFF knows: an authorization with no network id is a mismatch, and no ask is recorded.
	roomFree(t, s)
	known := executing(t, s, "pc_empty_2", "ic_empty_2")
	if v := settleOrdered(t, s, known, "ic_empty_2", "iauth_empty_2", "NET-1", "ACQ-1", 8570); v != VerdictOrdered {
		t.Fatalf("the learning order: %s", v)
	}
	roomFree(t, s)
	executing(t, s, "pc_empty_3", "ic_empty_3")
	if a := s.Authorize(ctx, auth("iauth_empty_3", "ic_empty_3", 8570)); a.Approved || a.Reason != DeclineMerchant {
		t.Fatalf("no network id at a known key: %+v", a)
	}
	if n := knownCount(t, s, "merchant_asks"); n != 0 {
		t.Fatalf("asked about an empty identity: %d", n)
	}
	// An ask with no network id (none is ever recorded; forced here) is never allowed.
	k := KeyOf(known)
	if _, err := s.Pool.Exec(ctx, `INSERT INTO purchase.merchant_asks (ask_id, tenant_id, site, seller, network_id, acquirer, case_id, version, state, at)
		VALUES ('pma_empty', $1, $2, $3, '', '', 'pc_empty_3', 1, 'pending', now())`, known.Tenant, k.Site, k.Seller); err != nil {
		t.Fatal(err)
	}
	if err := s.AllowMerchant(ctx, known.Tenant, "pma_empty", "owner-1"); err != ErrNoAsk {
		t.Fatalf("allowed an empty identity: %v", err)
	}
	if n := knownCount(t, s, "known_merchants"); n != 1 {
		t.Fatalf("known: %d", n)
	}
}
