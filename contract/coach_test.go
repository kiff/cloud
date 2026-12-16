package contract

import "testing"

// The list is the Security read's: only helping kinds, and never a tool that
// sends, moves money, deletes, shares, acts in an app or makes a version live.
func TestCoachsListHoldsOnlyHelpingKinds(t *testing.T) {
	// taf_resume restarts what runs, and runs the mail held during a halt
	// first: a send, so never a reduction.
	never := []string{"version_install", "taf_task", "taf_results", "app_act", "taf_resume"}
	for _, n := range never {
		if _, ok := CoachListed(n); ok {
			t.Fatalf("%s is on Coach's list, but it stays a person's yes", n)
		}
	}
	if len(CoachTools()) == 0 {
		t.Fatal("the list is empty")
	}
	for _, tool := range CoachTools() {
		if tool.Kind != CoachRead && tool.Kind != CoachDraft && tool.Kind != CoachTrial && tool.Kind != CoachReduce {
			t.Fatalf("%s is a %q", tool.Name, tool.Kind)
		}
	}
}

func TestCoachsListRefusesAnEntryOutsideItsKinds(t *testing.T) {
	for _, bad := range [][]CoachTool{
		{{Name: "send_mail", Kind: "send", Why: "x"}},
		{{Name: "taf_run", Kind: CoachRead, Why: "x"}, {Name: "taf_run", Kind: CoachRead, Why: "x"}},
		{{Name: "kiff_card", Kind: CoachRead, Why: "x"}},
		{{Name: "taf_run", Kind: CoachRead}},
	} {
		if checkCoachTools(bad) == nil {
			t.Fatalf("accepted %+v", bad)
		}
	}
}

// A stop and a pause are on the list only as held on every call: that's
// what lets them be connected with no new signature.
func TestCoachsStopAndPauseAreAskedEveryCall(t *testing.T) {
	for _, n := range []string{"run_stop", "taf_pause"} {
		tool, ok := CoachListed(n)
		if !ok || !tool.AsksEveryCall() {
			t.Fatalf("%s: listed %v, asks every call %v", n, ok, tool.AsksEveryCall())
		}
	}
	for _, tool := range CoachTools() {
		if tool.Kind != CoachReduce && tool.AsksEveryCall() {
			t.Fatalf("%s asks every call but isn't a reduce", tool.Name)
		}
	}
}
