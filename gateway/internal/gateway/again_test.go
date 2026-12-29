package gateway_test

import (
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

func (r *rig) approve(t *testing.T, held result) {
	t.Helper()
	key, _ := held.call["invocation"].(string)
	if key == "" {
		t.Fatalf("not a held call: %+v", held)
	}
	r.api.mu.Lock()
	r.api.approved[key] = true
	r.api.mu.Unlock()
}

func (r *rig) held(t *testing.T, args map[string]any) result {
	t.Helper()
	got := r.call(t, "agent-key", args)
	if got.call["state"] != "held" {
		t.Fatalf("want it held: %+v", got)
	}
	return got
}

// Invariant: while a call waits for its person, the same call by another run of the same taf is the same question: one answer, and it's sent once, whoever collects it and however often either run tries again.
// Category: authority
// Attack: a taf that works every open request asks for one refund each hour; by morning its person says yes to each, or one run tries again under its own id after the other's was sent
// Refused: no second question is opened, and the tool is called once
func TestTheSameCallAskedAgainIsOneQuestionAndIsSentOnce(t *testing.T) {
	t.Run("a tool KIFF calls", func(t *testing.T) { oneQuestion(t, newRig(t)) })
	t.Run("a tool sent on a permit", func(t *testing.T) {
		r := newRig(t)
		relayed := refundTool
		relayed.Mode, relayed.Audience = gateway.ModeRelay, "https://relay.example.com"
		r.gw.Catalog = catalog{relayed}
		oneQuestion(t, r)
		if len(r.api.permits) != 1 {
			t.Fatalf("%d permits for one call", len(r.api.permits))
		}
	})
}

func oneQuestion(t *testing.T, r *rig) {
	first := r.held(t, amount(5000, "run1-c1"))
	*r.now = r.now.Add(8 * time.Hour) // far past the identical-call window
	second := r.held(t, amount(5000, "run2-c1"))
	if second.call["invocation"] != first.call["invocation"] || second.call["exception_id"] != first.call["exception_id"] {
		t.Fatalf("a second question: %v, then %v", first.call, second.call)
	}
	// The second run is told what to collect, and that it's one.
	if second.call["operation_id"] != "run1-c1" || !strings.Contains(second.text, "it is one question") {
		t.Fatalf("the second run is told %+v", second)
	}
	if len(r.api.again) != 1 {
		t.Fatalf("KIFF was told %d times it was asked again", len(r.api.again))
	}
	// Its own retry while they wait is its retry, not a third ask.
	r.held(t, amount(5000, "run2-c1"))
	if len(r.api.again) != 1 {
		t.Fatalf("a retry counted as another ask: %v", r.api.again)
	}

	r.approve(t, first)
	for _, op := range []string{"run1-c1", "run2-c1", "run1-c1", "run2-c1"} {
		if got := r.call(t, "agent-key", amount(5000, op)); got.isError || got.call["state"] != "forwarded" {
			t.Fatalf("%s: %+v", op, got)
		}
	}
	if n := r.tool.count(); n != 1 {
		t.Fatalf("sent %d times", n)
	}
	// It's over: the next one asks for itself.
	if next := r.held(t, amount(5000, "run3-c1")); next.call["invocation"] == first.call["invocation"] {
		t.Fatal("a new call joined one that was sent")
	}
}

// Invariant: two same calls of one question end alike, whichever is collected, and nothing is sent where it wasn't allowed.
// Category: authority
// Attack: a taf writes one call twice in a turn; its person says no, or never answers, and the second call asks again or goes out
// Refused: both read that end, no new question is opened, and the tool is never called
func TestTwoSameCallsOfOneTurnEndAlike(t *testing.T) {
	for name, why := range map[string]string{"their person said no": "mandate_owner_rejected", "nobody answered in time": "mandate_owner_expired"} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			r.api.holdTools = map[string]bool{refundTool.Name: true}
			first, second := r.held(t, amount(500, "turn-c1")), r.held(t, amount(500, "turn-c2"))
			if second.call["exception_id"] != first.call["exception_id"] || strings.Contains(second.text, "earlier") {
				t.Fatalf("not one question, or told of an earlier run: %+v", second)
			}
			r.api.holdsEnded = why
			for _, op := range []string{"turn-c2", "turn-c1", "turn-c2"} {
				got := r.call(t, "agent-key", amount(500, op))
				if reasons, _ := got.call["reasons"].([]any); got.call["state"] != "refused" || got.call["invocation"] != first.call["invocation"] || len(reasons) != 1 || reasons[0] != why {
					t.Fatalf("%s: %+v", op, got)
				}
			}
			if n := r.tool.count(); n != 0 || len(r.api.again) != 1 {
				t.Fatalf("sent %d times, joined %d times", n, len(r.api.again))
			}
		})
	}
}

// A yes given before the first run collects it: the second run collects it, once.
func TestAnAnsweredQuestionIsCollectedByTheRunThatAsksAgain(t *testing.T) {
	r := newRig(t)
	r.approve(t, r.held(t, amount(5000, "run1-c1")))
	if got := r.call(t, "agent-key", amount(5000, "run2-c1")); got.isError || got.call["state"] != "forwarded" {
		t.Fatalf("the second run: %+v", got)
	}
	r.call(t, "agent-key", amount(5000, "run1-c1"))
	if n := r.tool.count(); n != 1 {
		t.Fatalf("sent %d times", n)
	}
}

// Invariant: a call joins only a question that is exactly its own: the same arguments, the same person's run, still open, and really asked.
// Category: authority
// Attack: a call a cent apart, another person's run on the same taf, a question already answered or over, a trial's call, or KIFF out of reach, taken for the question that waits
// Refused: each asks for itself, and nothing joins
func TestWhatIsntTheSameQuestionAsksForItself(t *testing.T) {
	expiry := t0.Add(10 * time.Minute)
	for name, c := range map[string]struct {
		change func(r *rig, first result)
		args   map[string]any
	}{
		"a cent apart":       {func(*rig, result) {}, amount(5001, "run2-c1")},
		"another person's":   {func(r *rig, _ result) { r.runGrant = "krg_ana" }, amount(5000, "run2-c1")},
		"answered already":   {func(r *rig, f result) { r.api.answered = map[string]bool{f.call["exception_id"].(string): true} }, amount(5000, "run2-c1")},
		"over, unanswered":   {func(r *rig, _ result) { r.api.holdExpiry = &expiry; *r.now = expiry.Add(time.Minute) }, amount(5000, "run2-c1")},
		"KIFF out of reach":  {func(r *rig, _ result) { r.api.againFails = true }, amount(5000, "run2-c1")},
		"another credential": {func(r *rig, _ result) {}, nil},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			first := r.held(t, amount(5000, "run1-c1"))
			c.change(r, first)
			key, args := "agent-key", c.args
			if args == nil {
				key, args = "agent-key-2", amount(5000, "run2-c1")
			}
			got := r.call(t, key, args)
			if got.call["state"] != "held" || got.call["invocation"] == first.call["invocation"] || strings.Contains(got.text, "one question") {
				t.Fatalf("it joined: %+v", got)
			}
			if len(r.api.again) != 0 {
				t.Fatalf("counted as asked again: %v", r.api.again)
			}
		})
	}
}

// A question of another person's, newer, doesn't hide one's own.
func TestAnothersNewerQuestionDoesntHideOnesOwn(t *testing.T) {
	r := newRig(t)
	mine := r.held(t, amount(5000, "run1-c1"))
	*r.now = r.now.Add(time.Minute)
	r.runGrant = "krg_ana"
	r.held(t, amount(5000, "ana-c1"))
	r.runGrant = ""
	if got := r.held(t, amount(5000, "run2-c1")); got.call["invocation"] != mine.call["invocation"] {
		t.Fatalf("joined %v, want %v", got.call["invocation"], mine.call["invocation"])
	}
}

// A trial is decided on its own Cards, so its call never joins a question asked on the Cards in force: neither a trial
// that sends nothing nor one of a draft being tried, whose calls are sent.
func TestATrialsCallJoinsNoQuestion(t *testing.T) {
	for _, trial := range []string{"live", "drf_try"} {
		r := newRig(t)
		first := r.held(t, amount(5000, "run1-c1"))
		r.api.trying["drf_try"] = true
		r.headers = map[string]string{gateway.TrialHeader: trial}
		got := r.call(t, "agent-key", amount(5000, "try-c1"))
		if len(r.api.again) != 0 || got.call["invocation"] == first.call["invocation"] {
			t.Fatalf("%s: a trial's call joined a real one: %+v", trial, got)
		}
	}
}

// The id that joined names that call for good: other arguments under it are refused, as under any id.
func TestAJoinedIdIsntReusedForAnotherCall(t *testing.T) {
	r := newRig(t)
	r.held(t, amount(5000, "run1-c1"))
	r.held(t, amount(5000, "run2-c1"))
	got := r.call(t, "agent-key", amount(500, "run2-c1"))
	if reasons, _ := got.call["reasons"].([]any); !got.isError || len(reasons) != 1 || reasons[0] != gateway.ReasonOperationIDReused || r.tool.count() != 0 {
		t.Fatalf("%+v", got)
	}
}
