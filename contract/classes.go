package contract

import "slices"

// The classes of a call (K4), least strict first: what the worst call of a
// tool can do. The gateway reads its tables into them, the api decides by
// them, and planque pins the tables. read and write run within a Card's
// limits; irreversible, delete and money are refused until a grant opens
// them.
const (
	ClassRead         = "read"
	ClassWrite        = "write"
	ClassIrreversible = "irreversible" // finalise, send or share: can't be undone
	ClassDelete       = "delete"
	ClassMoney        = "money"
)

// classes is the one order of the classes, least strict first.
var classes = []string{ClassRead, ClassWrite, ClassIrreversible, ClassDelete, ClassMoney}

// ClassRank is how strict class is, from read (0) to money (4). A class not
// in the list ranks above money: an unknown class is the strictest there is,
// so nothing unread is ever ranked as a read.
func ClassRank(class string) int {
	if i := slices.Index(classes, class); i >= 0 {
		return i
	}
	return len(classes)
}

// KnownClass says whether class is one of the list.
func KnownClass(class string) bool { return slices.Contains(classes, class) }
