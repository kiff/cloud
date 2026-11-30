package handlers

import "testing"

// KIFF_DRAFT_OPENINGS as a list: a draft gets its tools' openings only for
// an account named (test accounts first); "1" alone still means every
// account, as before; unset, none.
func TestDraftOpeningsAreForTheAccountsNamed(t *testing.T) {
	h := &MandatesHandler{}
	WithMandatesDraftOpeningsTenants(" t_test ", "", "t_other")(h)
	if !h.fillsOpenings("t_test") || !h.fillsOpenings("t_other") || h.fillsOpenings("t_owner") {
		t.Errorf("the list: %v", h.fillOpensTenants)
	}
	none := &MandatesHandler{}
	WithMandatesDraftOpeningsTenants("")(none)
	if none.fillsOpenings("t_test") {
		t.Error("unset filled openings")
	}
	all := &MandatesHandler{}
	WithMandatesDraftOpenings(true)(all)
	if !all.fillsOpenings("t_anyone") {
		t.Error(`"1" no longer fills every account`)
	}
}
