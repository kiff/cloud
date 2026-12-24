package contract

import (
	"crypto/sha256"
	_ "embed"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"slices"
	"strconv"
	"strings"
)

// Coach's own tools, and how KIFF writes each. Being on this list gives no
// right: an account's tools are the ones its person gave, and KIFF renews
// those with no new signature (the gateway's POST /v1/connections/coach). One
// added here later is asked for. It is KIFF's list, reviewed: a tool goes on it only by a pull request to this file with the
// Security read, so tafs cloud alone can never widen it. On it are a read, a draft, an
// explanation, a trial that sends nothing, a stop or a pause, and what has a
// taf do more or puts a change live: the last two ask the owner at every
// call. A tool that sends outside, moves money, deletes, shares data or acts
// in an app stays a person's yes, behind the fingerprint, whatever its name.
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
	// CoachAct has a taf do more, or changes what's live. As with CoachReduce,
	// its Card asks the owner on every call.
	CoachAct CoachKind = "act"
)

// AsksEveryCall says whether a listed tool's calls are each held for the owner.
func (t CoachTool) AsksEveryCall() bool { return t.Kind == CoachReduce || t.Kind == CoachAct }

// CoachTool is one entry of the list.
type CoachTool struct {
	Name string    `json:"name"`
	Kind CoachKind `json:"kind"`
	// Why says, for its reviewer, why the tool is a helping kind.
	Why string `json:"why"`
	// WithJob are its terms where it comes with a job's one yes; nil for a tool that's asked for at the first thing that
	// needs it.
	WithJob *CoachTerms `json:"with_job,omitempty"`
}

// CoachTerms are what a tool's Card says: the Card's id, which tools may share, its calls a day, and what happens past
// them (asks, or refused). With 0 a day every call asks.
type CoachTerms struct {
	Card string `json:"card"`
	ADay int64  `json:"a_day"`
	Past string `json:"past"`
}

// Asks says whether each call waits for its person.
func (t CoachTerms) Asks() bool { return t.ADay == 0 }

// CoachGiven is one tool a person gives Coach with a job, as they're shown it and as their account keeps it.
type CoachGiven struct {
	Tool string    `json:"tool"`
	Kind CoachKind `json:"kind"`
	CoachTerms
}

// CoachWithJob are the tools a job's one yes also gives Coach, in the list's order.
func CoachWithJob() []CoachGiven {
	var out []CoachGiven
	for _, t := range coachTools {
		if t.WithJob != nil {
			out = append(out, CoachGiven{t.Name, t.Kind, *t.WithJob})
		}
	}
	return out
}

// CoachDigest is what a person signs of given: a SHA-256 over every tool of it, its kind and each of its terms, whatever
// their order. Another tool, or another term, is another digest.
func CoachDigest(given []CoachGiven) string {
	given = slices.SortedFunc(slices.Values(given), func(a, b CoachGiven) int { return strings.Compare(a.Tool, b.Tool) })
	h := sha256.New()
	put := func(s string) { h.Write([]byte(s)); h.Write([]byte{0}) }
	put("kiff.coach.v1")
	put(strconv.Itoa(len(given)))
	for _, g := range given {
		put(g.Tool)
		put(string(g.Kind))
		put(g.Card)
		put(strconv.FormatInt(g.ADay, 10))
		put(g.Past)
	}
	return hex.EncodeToString(h.Sum(nil))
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
	seen, cards := map[string]bool{}, map[string]CoachTerms{}
	for _, t := range tools {
		if !ValidToolName(t.Name) || ReservedToolName(t.Name) {
			return fmt.Errorf("%q isn't a tool name", t.Name)
		}
		if seen[t.Name] {
			return fmt.Errorf("%q is listed twice", t.Name)
		}
		seen[t.Name] = true
		if !slices.Contains([]CoachKind{CoachRead, CoachDraft, CoachTrial, CoachReduce, CoachAct}, t.Kind) {
			return fmt.Errorf("%q has kind %q: only read, draft, trial, reduce or act", t.Name, t.Kind)
		}
		if t.Why == "" {
			return fmt.Errorf("%q says no why", t.Name)
		}
		w := t.WithJob
		if w == nil {
			continue
		}
		switch {
		case w.Card == "" || w.ADay < 0 || (w.Past != "asks" && w.Past != "refused"):
			return fmt.Errorf("%q comes with a job on no terms: a Card, how many a day, and asks or refused past them", t.Name)
		case w.Asks() && w.Past != "asks", t.AsksEveryCall() && !w.Asks():
			return fmt.Errorf("%q asks at every call: 0 a day, and asks", t.Name)
		}
		if had, ok := cards[w.Card]; ok && had != *w {
			return fmt.Errorf("%q shares the Card %s on other terms", t.Name, w.Card)
		}
		cards[w.Card] = *w
	}
	return nil
}

// CoachOperationArg is the argument each of Coach's tools takes its call's operation id in.
const CoachOperationArg = "tafs_op"

// CoachListed returns the listed tool named name, if it is on the list.
func CoachListed(name string) (CoachTool, bool) {
	for _, t := range coachTools {
		if t.Name == name {
			return t, true
		}
	}
	return CoachTool{}, false
}
