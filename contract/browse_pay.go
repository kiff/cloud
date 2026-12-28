package contract

import (
	"regexp"
	"strconv"
	"strings"
)

// BrowsePay is the connection server's call that pays a checkout, by its own
// name. A hosted browser's grant serves it as BrowsePay alone or with the
// grant's four-letter mark ("browse_pay_k3x9"), and registers it in KIFF under
// that served name, which is also the name a permit for it is bound to.
const BrowsePay = "browse_pay"

// BrowsePayPattern is IsBrowsePay's test as a regular expression, for a
// store that reads a pay's name in its own query (Postgres's ~).
const BrowsePayPattern = `^browse_pay(_[a-z0-9]{4})?$`

var (
	browsePayName = regexp.MustCompile(BrowsePayPattern)
	browsePayLike = regexp.MustCompile(`(?i)^browse_pay(_.*)?$`)
)

// IsBrowsePay says tool is the browser's pay, as the connection server names
// it for a grant: BrowsePay alone, or with the grant's mark. Every check that
// treats a pay as a purchase reads a tool's name through this one test, in
// KIFF's gateway and API alike (20 Dec, a test purchase: the gateway and the
// API compared to "browse_pay" exactly, so a grant's "browse_pay_<mark>" was
// never described, opened no case, and was held as a plain money call).
func IsBrowsePay(tool string) bool {
	return browsePayName.MatchString(tool)
}

// describeOf matches the ids DescribeID makes: a call's first describe, and its nth from 2 to 9999.
var describeOf = regexp.MustCompile(`^.+:describe(:([2-9]|[1-9][0-9]{1,3}))?$`)

// DescribeID names a pay's nth describe, each its own decision under its own permit: the first "<call>:describe", each
// describe again (a held pay whose checkout's block expired) "<call>:describe:<n>", n from 2. The connection server takes
// exactly these.
func DescribeID(call string, n int) string {
	if n <= 1 {
		return call + ":describe"
	}
	return call + ":describe:" + strconv.Itoa(n)
}

// IsDescribeID says id names a pay's describe (DescribeID), the first or a later one: a read of the checkout, and never the
// pay. The gateway makes the name and the API reads it, both here, so neither knows one the other doesn't.
func IsDescribeID(id string) bool {
	return describeOf.MatchString(id)
}

// ActBesidePay is the tool that fills in and clicks on the pages of the browser connection pay is of: the grant's mark at the
// end of both is one connection's. "" for a pay that names none.
func ActBesidePay(pay string) string {
	if !IsBrowsePay(pay) {
		return ""
	}
	return "browse_act" + strings.TrimPrefix(pay, BrowsePay)
}

var browseActName = regexp.MustCompile(`^browse_act(_[a-z0-9]{4})?$`)

// IsBrowseAct says tool is the browser's tool that fills in and clicks on a page, as the connection server names it for a
// grant: by its own name, or with the grant's mark (ActBesidePay).
func IsBrowseAct(tool string) bool {
	return browseActName.MatchString(tool)
}

// LooksBrowsePay says tool is named like the browser's pay ("browse_pay", or
// "browse_pay_" and anything, in any case) without being one IsBrowsePay
// reads: a pay KIFF can't tell from another tool, refused rather than
// treated as a plain call.
func LooksBrowsePay(tool string) bool {
	return browsePayLike.MatchString(tool) && !IsBrowsePay(tool)
}

// SmallNumbers says whether s is one to most whole numbers of at most three digits, as the browser's mark of a form writes the
// numbers that a name sends: "1", or "1, 3" where it's sent twice.
func SmallNumbers(s string, most int) bool {
	list := strings.Split(s, ", ")
	if len(list) > most {
		return false
	}
	for _, v := range list {
		if n, err := strconv.Atoi(v); err != nil || n < 0 || n > 999 || strconv.Itoa(n) != v {
			return false
		}
	}
	return true
}
