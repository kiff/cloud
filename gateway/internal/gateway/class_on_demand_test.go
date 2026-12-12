package gateway

import "testing"

// onDemand are the tools of an app set up on demand, as KIFF receives them:
// a managed app with no reviewed table row and no reviewed catalog profile,
// so only its names and the universal rules class them. The api's
// TestAnAppSetUpOnDemandKeepsMoneyDeleteAndAccessClosed decides these same
// classes on a Card: keep the two lists equal.
var onDemand = []struct {
	name     string
	readOnly bool
	class    Class
	by       string
}{
	{"ACME_CREATE_REFUND", false, ClassMoney, ""},
	{"ACME_CREATE_PAYMENT", true, ClassMoney, ""},
	{"ACME_DELETE_RECORD", false, ClassDelete, ""},
	{"ACME_GET_SIGNED_URL_FOR_UPLOAD", true, ClassIrreversible, ""},
	{"ACME_CREATE_SHARED_LINK", false, ClassIrreversible, ""},
	{"ACME_UPDATE_RECORD", false, ClassIrreversible, ClassByUnproved},
}

// An app set up on demand is never reviewed: money stays money, a delete a
// delete, and a tool that hands out access irreversible, whatever its
// read-only mark says, and none of them is reviewed, so KIFF never lets a
// Card's count answer the first or the last. Planted: a reviewed mark on an
// unreviewed tool, or the read-only mark lowering any of them, fails here.
func TestAnAppSetUpOnDemandIsClassedWithoutReview(t *testing.T) {
	for _, c := range onDemand {
		tl := realTool{"acme", c.name, ""}.managed()
		tl.ReadOnly = c.readOnly
		got, by := tl.ClassBy()
		if got != c.class || by != c.by {
			t.Errorf("%s: %s by %q, want %s by %q", c.name, got, by, c.class, c.by)
		}
		if tl.classReviewed(got) || !tl.unproved() {
			t.Errorf("%s: reviewed, though no row or profile says what it does", c.name)
		}
	}
}
