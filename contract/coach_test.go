package contract

import (
	"slices"
	"testing"
)

// The list is the Security read's: never a tool that acts in an app, and one that has a taf do more, or changes what's live,
// only as one that asks at every call.
func TestCoachsListHoldsOnlyItsKinds(t *testing.T) {
	for _, n := range []string{"version_install", "taf_task", "taf_results", "taf_resume"} {
		if tool, ok := CoachListed(n); !ok || tool.Kind != CoachAct || !tool.AsksEveryCall() || tool.WithJob == nil || !tool.WithJob.Asks() {
			t.Errorf("%s: %+v", n, tool)
		}
	}
	for _, n := range []string{"app_act"} {
		if _, ok := CoachListed(n); ok {
			t.Fatalf("%s is on Coach's list, but it stays a person's yes", n)
		}
	}
	if len(coachTools) == 0 {
		t.Fatal("the list is empty")
	}
	for _, tool := range coachTools {
		if tool.Kind != CoachRead && tool.Kind != CoachDraft && tool.Kind != CoachTrial && tool.Kind != CoachReduce && tool.Kind != CoachAct {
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
	for _, tool := range coachTools {
		if tool.Kind != CoachReduce && tool.Kind != CoachAct && tool.AsksEveryCall() {
			t.Fatalf("%s asks every call but neither stops nor acts", tool.Name)
		}
	}
}

// Invariant: a job's one yes gives Coach what was drawn, on the terms drawn, and nothing else on the list
// Category: authority
// Attack: a tool nobody drew (the plans, a public page, the app on the screen, the business's notes) comes along; a stop, a
// task or a version put live goes ahead by itself; or a tool or a term changes under a digest that stands
// Refused: only the tools marked so are given, those that stop or act ask at every call, and each change is another digest
func TestAJobsYesGivesCoachWhatWasDrawn(t *testing.T) {
	given := CoachWithJob()
	var names []string
	for _, g := range given {
		names = append(names, g.Tool)
		if (g.Kind == CoachReduce || g.Kind == CoachAct) != g.Asks() {
			t.Errorf("%s: asks at every call %v", g.Tool, g.Asks())
		}
	}
	// The table the card is drawn from.
	if want := []string{"tafs_state", "taf_run", "taf_check", "taf_estimate", "taf_dial", "taf_labels", "version_try", "run_stop", "taf_pause", "taf_task", "taf_resume", "version_install", "taf_results"}; !slices.Equal(names, want) {
		t.Errorf("given with a job: %v, want %v", names, want)
	}
	was := CoachDigest(given)
	turned := slices.Clone(given)
	slices.Reverse(turned)
	if CoachDigest(turned) != was {
		t.Error("another order is another digest")
	}
	for name, change := range map[string]func(g []CoachGiven) []CoachGiven{
		"a tool more": func(g []CoachGiven) []CoachGiven {
			return append(g, CoachGiven{"web_read", CoachRead, CoachTerms{"coach-web", 50, "refused"}})
		},
		"a tool less":    func(g []CoachGiven) []CoachGiven { return g[1:] },
		"another kind":   func(g []CoachGiven) []CoachGiven { g[0].Kind = CoachDraft; return g },
		"another Card":   func(g []CoachGiven) []CoachGiven { g[0].Card = "coach-more"; return g },
		"more a day":     func(g []CoachGiven) []CoachGiven { g[0].ADay++; return g },
		"another answer": func(g []CoachGiven) []CoachGiven { g[0].Past = "asks"; return g },
	} {
		if CoachDigest(change(slices.Clone(given))) == was {
			t.Errorf("%s: the same digest", name)
		}
	}
	for name, w := range map[string]CoachTool{
		"a stop that goes ahead": {Name: "run_stop", Kind: CoachReduce, Why: "w", WithJob: &CoachTerms{"c", 5, "asks"}},
		"a version put live":     {Name: "version_install", Kind: CoachAct, Why: "w", WithJob: &CoachTerms{"c", 5, "asks"}},
		"none a day, refused":    {Name: "taf_dial", Kind: CoachDraft, Why: "w", WithJob: &CoachTerms{"c", 0, "refused"}},
		"no answer past it":      {Name: "taf_dial", Kind: CoachDraft, Why: "w", WithJob: &CoachTerms{"c", 5, ""}},
	} {
		if checkCoachTools([]CoachTool{w}) == nil {
			t.Errorf("%s: taken", name)
		}
	}
	if checkCoachTools([]CoachTool{{Name: "a_one", Kind: CoachRead, Why: "w", WithJob: &CoachTerms{"c", 5, "refused"}}, {Name: "a_two", Kind: CoachRead, Why: "w", WithJob: &CoachTerms{"c", 6, "refused"}}}) == nil {
		t.Error("two terms on one Card: taken")
	}
}
