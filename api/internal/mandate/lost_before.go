package mandate

import (
	"errors"
	"time"

	"github.com/kiff/cloud/contract"
)

// A change like one whose answer was lost, or that waits at its app for its owner's approval, waits, unsent, until its person says whether the first went through
// (Request.LostBefore). The question is of the first and is answered there ("Did this happen?"), so this hold is no approval:
// it can't be approved, and a Card changed for it answers nothing.
//
//	Yes: the first is done, so this one ends unsent, and its agent is told that.
//	No:  this one is decided anew, by its Cards as they stand. The answer waives nothing of theirs.
//	Neither, until the hold runs out: it ends unsent, as any hold nobody answered.

// NoteDoneBefore is what the agent of a call that waited reads once the first turned out to be done.
const NoteDoneBefore = "the first one went through, so this is done already and wasn't sent a second time"

const lostBeforeWhy = "a call like this one was sent and nobody knows yet what became of it, so this one waits until the owner says whether that one went through"

// waitsOnLost says that req is held for what became of an earlier call. What asks nobody, and what KIFF only observes, isn't.
func (req Request) waitsOnLost() bool {
	return req.LostBefore != "" && !req.CaseRead && !req.Observe && !req.AsksNoOne && req.TrialDraft == ""
}

// lostBreaches are what such a hold stands on: each covering Card in force, by which it has its wait and ends with them.
func lostBreaches(ms []Mandate, req Request, now time.Time) []Breach {
	req.OwnerAsk, req.OwnerAskWhy, req.OwnerAskValues = contract.OwnerAskAnswerLost, lostBeforeWhy, nil
	return withOwnerAsk(nil, ms, req, now)
}

// WaitsOnLost says that e is held for what became of an earlier call, and for nothing its owner approves on it.
func (e Exception) WaitsOnLost() bool {
	return e.Request.LostBefore != "" && len(e.Breaches) > 0 && e.Breaches[0].OwnerAsk == contract.OwnerAskAnswerLost
}

// answerLost is AnswerLost's rule for one hold, shared by the stores.
func answerLost(e *Exception, proposal string, happened bool, by string, now time.Time) error {
	switch {
	case !e.WaitsOnLost() || e.Request.LostBefore != proposal || e.Status != ExceptionHeld:
		return ErrExceptionState
	case e.Expired(now):
		return ErrExceptionExpired
	case happened:
		resolve(e, ExceptionRejected, by, now)
		e.Refusal = &Refusal{Note: NoteDoneBefore}
	default:
		resolve(e, ExceptionChanged, by, now)
	}
	return nil
}

// notWaiting is a hold that stopped waiting on its own while its answer was on its way.
func notWaiting(err error) bool {
	return errors.Is(err, ErrExceptionState) || errors.Is(err, ErrExceptionExpired) || errors.Is(err, ErrExceptionNotFound)
}
