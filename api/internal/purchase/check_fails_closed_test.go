package purchase

import (
	"testing"
	"time"
)

// approvable is a row Check approves for auth("iauth_k", "ic_k", 8570): the
// three tests below each change one thing and expect the decline.
func approvable() Row {
	return Row{State: StateExecuting, ValidUntil: time.Unix(2_000_000_000, 0), Case: Case{Currency: "EUR",
		Grant:    Grant{Categories: []string{"stationery_office_supplies_printing_and_writing_paper"}},
		Merchant: Merchant{Country: "FR", Match: Match{NameKey: Fold("Papeterie Lumière")}},
		Price:    Price{Max: 10000}}}
}

var checkNow = time.Unix(1_900_000_000, 0)

// Invariant: only an executing case's card is approved
// Category: money
// Attack: an authorization arrives on the card of a case that was withdrawn, refused, superseded, expired, ended or never leased; the card lookup has no state filter, so Check's state is the only thing in the way
// Refused: every state but executing is declined (case_not_executing), whatever else matches
func TestCheckDeclinesEveryStateButExecuting(t *testing.T) {
	a := auth("iauth_k", "ic_k", 8570)
	if ans := Check(approvable(), a, checkNow); !ans.Approved {
		t.Fatalf("executing: %+v", ans)
	}
	// Every state the case may be in, and none.
	for s := range next {
		if s == StateExecuting {
			continue
		}
		r := approvable()
		r.State = s
		if ans := Check(r, a, checkNow); ans.Approved || ans.Reason != DeclineState {
			t.Errorf("state %q: %+v", s, ans)
		}
	}
	r := approvable()
	r.State = ""
	if ans := Check(r, a, checkNow); ans.Approved || ans.Reason != DeclineState {
		t.Errorf("no state: %+v", ans)
	}
}

// Invariant: an incremental authorization is approved only after the case's first approval
// Category: money
// Attack: the merchant sends an incremental authorization or a re-authorization on a case's card before any first authorization was approved, to skip the first one's checks
// Refused: an incremental on a case never approved is declined (incremental_without_approval); after the first approval, one within the maximum is approved
func TestCheckDeclinesAnIncrementalBeforeTheFirstApproval(t *testing.T) {
	a := auth("iauth_k_inc", "ic_k", 1000)
	a.Incremental = true
	if ans := Check(approvable(), a, checkNow); ans.Approved || ans.Reason != DeclineNotFirst {
		t.Fatalf("incremental on a case never approved: %+v", ans)
	}
	r := approvable()
	r.ApprovedOnce, r.Authorized = true, 8570
	if ans := Check(r, a, checkNow); !ans.Approved {
		t.Fatalf("incremental after the first approval, within the maximum: %+v", ans)
	}
}

// Invariant: when the case has the merchant's network id, the shop matches on it alone
// Category: money
// Attack: another merchant takes the same country and a name that folds to the case's, under its own network id, and is authorized on the case's card
// Refused: an authorization from another network id at the same country and name is declined (merchant), and so is one with no network id
func TestCheckMatchesTheShopOnItsNetworkIDAlone(t *testing.T) {
	r := approvable()
	r.Case.Merchant.Match.NetworkID = "NET-A"
	a := auth("iauth_k_net", "ic_k", 8570)
	a.MerchantNetworkID = "NET-A"
	if ans := Check(r, a, checkNow); !ans.Approved {
		t.Fatalf("its own network id: %+v", ans)
	}
	for _, id := range []string{"NET-B", "", "net-a"} {
		a.MerchantNetworkID = id
		if ans := Check(r, a, checkNow); ans.Approved || ans.Reason != DeclineMerchant {
			t.Errorf("network id %q at the same country and name: %+v", id, ans)
		}
	}
}
