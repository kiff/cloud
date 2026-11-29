package purchase

import "strings"

// Tenants are the accounts purchases are on for, while they're on for some
// accounts only (KIFF_PURCHASES_TENANTS: a test phase on one test account,
// never the owner's real one). Empty is every account, which only the live
// phase allows (Scope). Any other account behaves as with purchases off.
type Tenants map[string]bool

// NoTestAccount is why purchases are off for every account in a test phase
// that names no account: there, an empty list would be every account, the
// owner's real one included.
const NoTestAccount = "the test phase names no account in KIFF_PURCHASES_TENANTS, so purchases are off for every account"

// Scope is the accounts purchases are on for, from KIFF_PURCHASES_TENANTS's
// list, in the live phase or not (KIFF_PURCHASES_LIVE). In the test phase,
// an empty list is no account: purchases are off, and off says why. Only in
// the live phase is an empty list every account.
func Scope(live bool, list string) (t Tenants, off string) {
	t = ParseTenants(list)
	if !live && len(t) == 0 {
		return nil, NoTestAccount
	}
	return t, ""
}

// ParseTenants reads a comma-separated list of account ids.
func ParseTenants(list string) Tenants {
	t := Tenants{}
	for _, id := range strings.Split(list, ",") {
		if id = strings.TrimSpace(id); id != "" {
			t[id] = true
		}
	}
	return t
}

// Allows says purchases are on for tenant.
func (t Tenants) Allows(tenant string) bool {
	return len(t) == 0 || t[tenant]
}

// ParseAccounts reads the tenants' issuing connected accounts
// (KIFF_PURCHASE_ACCOUNTS: "tenant=acct_…", comma-separated). An entry that
// isn't "tenant=account" is skipped and counted in bad.
func ParseAccounts(list string) (accounts map[string]string, bad int) {
	accounts = map[string]string{}
	for _, entry := range strings.Split(list, ",") {
		entry = strings.TrimSpace(entry)
		if entry == "" {
			continue
		}
		tenant, account, ok := strings.Cut(entry, "=")
		tenant, account = strings.TrimSpace(tenant), strings.TrimSpace(account)
		if !ok || tenant == "" || !strings.HasPrefix(account, "acct_") {
			bad++
			continue
		}
		accounts[tenant] = account
	}
	return accounts, bad
}
