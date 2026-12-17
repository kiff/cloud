package contract

import "testing"

// Invariant: one rank of the classes, read to money, and any class not in the list ranks above money
// Category: authority
// Attack: a class the list doesn't hold ranked 0, below a read, so a gate or a floor reads it as ungated
// Refused: ClassRank gives an unknown class the strictest rank there is
func TestAnUnknownClassIsTheStrictest(t *testing.T) {
	for i, c := range []string{ClassRead, ClassWrite, ClassIrreversible, ClassDelete, ClassMoney} {
		if ClassRank(c) != i || !KnownClass(c) {
			t.Errorf("%s: rank %d, known %v", c, ClassRank(c), KnownClass(c))
		}
	}
	for _, c := range []string{"", "Money", "spend", "unknown"} {
		if ClassRank(c) <= ClassRank(ClassMoney) || KnownClass(c) {
			t.Errorf("%q: rank %d, known %v", c, ClassRank(c), KnownClass(c))
		}
	}
}
