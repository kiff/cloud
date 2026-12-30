package gateway

import (
	"context"

	"github.com/kiff/cloud/gateway/internal/mcp"

	"github.com/kiff/cloud/contract"
)

// Where a value a call types came from (gap 7, work's
// design/search-through-the-site-box.md §3.2). The agents runtime marks
// each browser act in the call's _meta, under MetaProvenance, by the ref
// of the field each value fills: "request" (the person's own words in this
// run), "records" (a value read from their records) or "unknown". The
// runtime sets it itself and strips any the model writes (kiff/agents
// agent/provenance.go); it carries no value.
//
// KIFF reads it in two places only:
//
//   - a fill whose own ref is marked request may submit nothing
//     (stepSubmitsNothing), so a search through a site's own box is a
//     write, not irreversible. The marks count only on a person's run, one
//     whose call carries the grant KIFF signed for them (KIFF-Run-Grant):
//     KIFF checks that grant when it decides, and refuses the call if it
//     fails. A call with no grant is no runtime run of ours, so its marks
//     are unknown;
//   - a call given an address with any value of it marked records is irreversible: an
//     address carrying a record's value asks, instead of opening as a
//     silent write. That raise holds on any call;
//   - a call with any value marked records, whatever the tool is called, asks its
//     owner every call (each_call), as a hand-out does: no Card's count
//     answers it, since the value leaves for the site. That holds on any
//     call too.
//
// Any other mark, or none, is unknown: today's careful rule.

// A server that asks no sign-in (Tool.NoSignIn) is told apart by one thing
// more: the runtime marks each top-level argument of a call to it, under
// contract.ArgMark and its name, and a call that sends one with no mark asks
// its owner every call too (sendsUnmarked). A mark there takes an ask away, so
// it counts as every other one does, on a person's run alone: on a call with no
// grant each argument is unmarked, and asks.

// MetaProvenance is the call's _meta key for the runtime's marks.
const MetaProvenance = "dev.kiff/provenance"

// ClassWordsParam is true when the runtime's request marks alone lowered
// the call's class (a box search that would be irreversible unmarked).
// KIFF then decides it only on a run grant it checked, and refuses it
// otherwise: the gateway reads the grant header but never trusts it.
const ClassWordsParam = contract.ParamClassWords

// loweredByWords says the marks lowered the call's class below what it
// is with none.
func (t Tool) loweredByWords(args map[string]any, marked Class) bool {
	if len(t.marks) == 0 {
		return false
	}
	bare, _, _ := t.callClassMarkedBy(args, nil)
	return bare.rank() > marked.rank()
}

// provenance is the request's marks as KIFF counts them: all of them on a
// person's run; only those marked records otherwise, since a raise is
// never a risk.
func (a *agent) provenance(ctx context.Context) map[string]string {
	marks := mcp.CallerFrom(ctx).Provenance
	if a.runGrant != "" || len(marks) == 0 {
		return marks
	}
	var records map[string]string
	for ref, m := range marks {
		if m == MarkRecords {
			if records == nil {
				records = map[string]string{}
			}
			records[ref] = m
		}
	}
	return records
}

// opensARecord says a call carries a record's value in the address it's given, as the runtime marked it: it asks, whatever the
// tool's class. By what the call carries and never by the tool's name, so one that's new or renamed is in it. What browse_act types
// is judged by its steps instead (callClassBy).
func (t Tool) opensARecord(marks map[string]string) bool {
	return t.classedName() != browseAct && t.carriesARecord(marks)
}

// mayCarryARecord says some calls of t can carry a value from the person's
// records out to a site: planque's browse_act (a fill), and each tool of its browser that
// opens an address, a read, a look or a search of a page among them. KIFF's served gate reads it as a tool that may hand out
// (HandsOutCalls "some"), so a Card that opens it is served "asks" for those
// calls, as a hand-out's are. It's what a Card shows; a call is decided by its marks (carriesARecord).
// So can a call of any tool on a server that asks no sign-in (NoSignIn).
func (t Tool) mayCarryARecord() bool {
	return t.NoSignIn || t.classedName() == browseAct || contract.OpensPages(t.classedName())
}

// sendsUnmarked says the call goes to a server that asks no sign-in (NoSignIn) with an argument whose value nobody says the source
// of: a runtime that marks none, or not that one, or a caller whose marks KIFF doesn't take (provenance). It may be from the person's
// records, so it asks, as one that's marked so does.
// What KIFF or the connection sets itself isn't the taf's to mark.
func (t Tool) sendsUnmarked(args map[string]any) bool {
	if !t.NoSignIn {
		return false
	}
	fixed, err := t.fixedArgs()
	for k := range args {
		if _, set := fixed[k]; set || k == t.IdempotencyArg && k != "" {
			continue
		}
		if m := t.marks[contract.ArgMark+k]; m != MarkRequest && m != MarkRecords && m != MarkUnknown {
			return true
		}
	}
	return err != nil
}

// carriesARecord says the call carries a value from the person's records,
// as the runtime marked it (any value marked records, on a run or not, on any tool):
// data leaving, so it asks its owner every call, as a hand-out does, whatever
// a Card counts (params). A mark KIFF can't place on a field still counts:
// unknown is closed.
func (t Tool) carriesARecord(marks map[string]string) bool {
	for _, m := range marks {
		if m == MarkRecords {
			return true
		}
	}
	return false
}
