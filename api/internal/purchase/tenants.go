package purchase

import "strings"

// Tenants are the accounts purchases are on for (KIFF_PURCHASES_TENANTS): the
// accounts it names, or every account with "all", which only the live phase
// allows (Scope). An empty list is no account: an unset variable never opens
// purchases to everyone. Any other account behaves as with purchases off.
type Tenants map[string]bool

// AllTenants, as KIFF_PURCHASES_TENANTS, opens purchases to every account, in
// the live phase only.
const AllTenants = "all"

// NoTestAccount is why purchases are off for every account in a test phase
// that names no account.
const NoTestAccount = "the test phase names no account in KIFF_PURCHASES_TENANTS, so purchases are off for every account"

// NoLiveAccount is why purchases are off for every account in a live phase
// that names none: every account is "all", said, never an empty list.
const NoLiveAccount = "the live phase names no account in KIFF_PURCHASES_TENANTS (\"all\" for every account), so purchases are off for every account"

// NoAllInTest is why "all" is refused in the test phase: there it would be
// every account, the owner's real one included.
const NoAllInTest = "the test phase can't open purchases to every account (\"all\" in KIFF_PURCHASES_TENANTS): name its test accounts, so purchases are off for every account"

// Scope is the accounts purchases are on for, from KIFF_PURCHASES_TENANTS's
// list, in the live phase or not (KIFF_PURCHASES_LIVE). A list naming no
// account is none, in either phase, and off says why; "all" is every account
// in the live phase, and refused in the test phase.
func Scope(live bool, list string) (t Tenants, off string) {
	t = ParseTenants(list)
	switch {
	case len(t) == 0 && live:
		return nil, NoLiveAccount
	case len(t) == 0:
		return nil, NoTestAccount
	case t[AllTenants] && !live:
		return nil, NoAllInTest
	}
	return t, ""
}

// ParseTenants reads a comma-separated list of account ids, or "all".
func ParseTenants(list string) Tenants {
	t := Tenants{}
	for _, id := range strings.Split(list, ",") {
		if id = strings.TrimSpace(id); id != "" {
			t[id] = true
		}
	}
	return t
}

// Allows says purchases are on for tenant: named, or every account ("all").
func (t Tenants) Allows(tenant string) bool {
	return t[AllTenants] || (tenant != "" && t[tenant])
}

// All says purchases are on for every account.
func (t Tenants) All() bool {
	return t[AllTenants]
}

// PlatformAccount, as a tenant's entry in KIFF_PURCHASE_ACCOUNTS
// ("tenant=platform"), is the issuer platform's own account: that tenant's
// cards are issued on the platform, not on a connected account, so its
// events carry no account. Only in the test phase, for a test tenant, while
// the issuer can't yet issue on its connected accounts: in the live phase
// it's never read (purchaseStore refuses it, and accountMatches matches
// nothing for it), and it comes out once connected accounts can issue.
const PlatformAccount = "platform"

// ParseAccounts reads the tenants' issuing connected accounts
// (KIFF_PURCHASE_ACCOUNTS: "tenant=acct_…", or "tenant=platform",
// comma-separated). An entry that isn't one of those is skipped and counted
// in bad.
func ParseAccounts(list string) (accounts map[string]string, bad int) {
	accounts = map[string]string{}
	for _, entry := range strings.Split(list, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		tenant, account, ok := strings.Cut(entry, "=")
		tenant, account = strings.TrimSpace(tenant), strings.TrimSpace(account)
		if !ok || tenant == "" || (!strings.HasPrefix(account, "acct_") && account != PlatformAccount) {
			bad++
			continue
		}
		accounts[tenant] = account
	}
	return accounts, bad
}
