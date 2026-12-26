package gateway

import (
	"context"
	"encoding/json"
	"log/slog"
	"strings"

	"github.com/kiff/cloud/gateway/internal/kiffapi"
	"github.com/kiff/cloud/gateway/internal/mcp"
)

// Trials (kiff/tafs#107). A trial of an agent's next version runs with
// the KIFF-Trial header on its requests, and the gateway declares that it
// understands it (TrialCapability), so a client never sends a trial to a
// gateway that would send its calls for real.
//
// A trial's call is decided by apps/api against the agent's Cards (POST
// /v1/gateway/trial) and never sent: it creates no invocation, asks for no
// proposal, and reaches no tool. Its result says what KIFF would do, as a
// plain result the agent reads and goes on from. A read is an exception only
// where KIFF itself is sure of it, never on the tool's read-only flag alone
// (practice.go): a "read" that writes must not run in a trial.

// TrialHeader carries a trial's draft: "live" for the agent's Cards as
// they stand, or the id of the draft whose Cards decide.
const TrialHeader = "KIFF-Trial"

// TrialRunHeader names a trial's run: KIFF counts its earlier allowed
// writes toward the Cards' limits, as a live queue would.
const TrialRunHeader = "KIFF-Trial-Run"

// TrialCapability is the experimental capability that says this gateway
// decides trials without sending them.
const TrialCapability = "dev.kiff/trial"

// TrialSendsCapability says this gateway sends the calls of a trial its
// owner started (kiff/tafs#173): with KIFF-Trial naming a draft being
// tried, a call goes the normal path, decided on the trial's own Cards,
// and its result's _meta carries trial_draft. A client must not start such
// a trial through a gateway without it, which would only decide its calls.
// KIFF-Trial-Run is ignored on those calls: the trial Cards keep their own
// counters.
const TrialSendsCapability = "dev.kiff/trial-sends"

// trialSends reports whether the request's trial is one its owner started,
// whose calls are sent: KIFF-Trial names a draft KIFF says is being tried.
// "live", or a draft only waiting, is a trial that sends nothing.
func (a *agent) trialSends(ctx context.Context) (bool, error) {
	if a.waits || !strings.HasPrefix(a.trial, "drf_") {
		return false, nil
	}
	return a.g.API.TrialOpen(ctx, a.key, a.trial)
}

// TrialDecision is KIFF's decision on a trial's write, in the call's
// result _meta.
type TrialDecision struct {
	// Decision is "allowed", "held" or "refused".
	Decision string `json:"decision"`
	Reason   string `json:"reason,omitempty"`
	// Title is the tool's name for people.
	Title string `json:"title,omitempty"`
}

// trialResult decides a trial's call and sends nothing. When KIFF can't
// be asked, the call counts as refused; it is never sent either way. read says
// the call is a read to make for real: one KIFF is sure of, allowed on the
// Cards of the draft being tried and on those in force, which nobody would be
// asked about.
func (a *agent) trialResult(ctx context.Context, t Tool, params map[string]any) (out json.RawMessage, read bool) {
	td := a.trialDecision(ctx, t, params, a.trial)
	sure := t.surelyReads(params)
	if sure && td.Decision == "allowed" && a.trial != trialLive {
		// A version's wider read waits for its signature: what's read is what
		// the person signed already.
		td = a.trialDecision(ctx, t, params, trialLive)
	}
	if sure && td.Decision == "allowed" {
		return nil, true
	}
	var text string
	switch td.Decision {
	case "allowed":
		text = "Trial: KIFF would allow this call."
	case "held":
		text = "Trial: KIFF would hold this call for its owner's approval: " + td.Reason + "."
	default:
		td.Decision = "refused"
		text = "Trial: KIFF would refuse this call: " + strings.TrimSuffix(td.Reason, ".") + "."
	}
	if t.ReadOnly {
		text += " It wasn't looked at in this practice run, so you have no data from it. Say what you couldn't look at, and never make up what it holds."
	} else {
		text += " Nothing was sent; go on as if it were done."
	}
	return withCall(mcp.TextResult(text, false),
		Call{State: "trial", Sent: "no", Retry: "none", Trial: &td}), false
}

// trialLive is a trial decided on the Cards in force.
const trialLive = "live"

// trialDecision is KIFF's decision on a trial's call on draft's Cards.
func (a *agent) trialDecision(ctx context.Context, t Tool, params map[string]any, draft string) TrialDecision {
	if a.trialRun == "" {
		// Without its run its earlier writes can't be counted: each would
		// look like the first, overstating what the version can do.
		return TrialDecision{Decision: "refused", Reason: "this trial names no run (" + TrialRunHeader + "), so its earlier writes can't be counted", Title: t.Title}
	}
	d, err := a.g.API.Trial(ctx, a.key, kiffapi.TrialCall{ActionName: t.Name, Parameters: a.withHold(params), Draft: draft, Run: a.trialRun})
	if err != nil {
		if a.g.Logger != nil {
			a.g.Logger.WarnContext(ctx, "gateway: trial call not decided", slog.String("tool", t.Name), slog.String("err", err.Error()))
		}
		return TrialDecision{Decision: "refused", Reason: "KIFF couldn't decide this call", Title: t.Title}
	}
	return TrialDecision{Decision: d.Decision, Reason: d.Message, Title: t.Title}
}
