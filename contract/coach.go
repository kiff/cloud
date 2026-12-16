package contract

import (
	_ "embed"
	"encoding/json"
	"fmt"
	"slices"
)

// Coach's own tools that KIFF connects with no new signature, once the
// account's first consent gave Coach its tools (design: Coach's tools are on
// by default; the Security read's conditions (i) to (v)). It is KIFF's list,
// reviewed: a tool goes on it only by a pull request to this file with the
// Security read, so tafs cloud alone can never widen it. Only Coach's helping
// kinds are on it: a read, a draft, an explanation, a trial that sends
// nothing, and a stop or a pause, each held for the owner. A tool that sends outside, moves money, deletes, shares data,
// acts in an app or makes a version live stays a person's yes, behind the
// fingerprint, whatever its name.
//
//go:embed coach.json
var coachJSON []byte

// CoachKind is what a listed Coach tool does.
type CoachKind string

const (
	CoachRead  CoachKind = "read"
	CoachDraft CoachKind = "draft"
	CoachTrial CoachKind = "trial"
	// CoachReduce only stops or pauses. Its Card asks the owner on every
	// call (a count of 0), and a Card that lowers that is a widening, so it
	// is never re-issued without the approval key.
	CoachReduce CoachKind = "reduce"
)

// AsksEveryCall says whether a listed tool's calls are each held for the owner.
func (t CoachTool) AsksEveryCall() bool { return t.Kind == CoachReduce }

// CoachTool is one entry of the list.
type CoachTool struct {
	Name string    `json:"name"`
	Kind CoachKind `json:"kind"`
	// Why says, for its reviewer, why the tool is a helping kind.
	Why string `json:"why"`
}

var coachTools = func() []CoachTool {
	var f struct {
		Tools []CoachTool `json:"tools"`
	}
	if err := json.Unmarshal(coachJSON, &f); err != nil {
		panic("contract: coach.json: " + err.Error())
	}
	if err := checkCoachTools(f.Tools); err != nil {
		panic("contract: coach.json: " + err.Error())
	}
	return f.Tools
}()

// checkCoachTools refuses a list with an entry that isn't a valid, unique
// tool name of one of the three kinds, with its reason.
func checkCoachTools(tools []CoachTool) error {
	seen := map[string]bool{}
	for _, t := range tools {
		if !ValidToolName(t.Name) || ReservedToolName(t.Name) {
			return fmt.Errorf("%q isn't a tool name", t.Name)
		}
		if seen[t.Name] {
			return fmt.Errorf("%q is listed twice", t.Name)
		}
		seen[t.Name] = true
		if !slices.Contains([]CoachKind{CoachRead, CoachDraft, CoachTrial, CoachReduce}, t.Kind) {
			return fmt.Errorf("%q has kind %q: only read, draft, trial or reduce", t.Name, t.Kind)
		}
		if t.Why == "" {
			return fmt.Errorf("%q says no why", t.Name)
		}
	}
	return nil
}

// CoachListed returns the listed tool named name, if it is on the list.
func CoachListed(name string) (CoachTool, bool) {
	for _, t := range coachTools {
		if t.Name == name {
			return t, true
		}
	}
	return CoachTool{}, false
}

// CoachTools returns a copy of the list.
func CoachTools() []CoachTool { return slices.Clone(coachTools) }
