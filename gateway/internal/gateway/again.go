package gateway

import (
	"context"
	"encoding/json"
	"log/slog"

	"github.com/kiff/cloud/gateway/internal/invocation"
)

// One thing is one question. A taf that works by itself meets the same open
// work at each run and makes the same call again, under a new operation id,
// while the first still waits for its person; or it makes it twice in one turn.
// Asked anew each time, one refund would be ten questions by morning, and ten
// yeses would pay it ten times. So the same tool with the same arguments, from the same key and the
// same person's run (or nobody's), joins the question that waits: one answer
// for both, and the call is done once.

// joinedNote is what a call that joined a waiting question is told beside it,
// so its taf says what happened and never counts it as a second one. It holds
// for the same call made twice in one turn too: it says no run was earlier.
const joinedNote = "This same call was already waiting for the person, so KIFF joined the two: it is one question, " +
	"and it is done once. If a second one is really meant, say so to the person, and make it after they have answered this one."

// joinWaiting joins c to the same call already waiting for its person, when
// KIFF says it is the same question, and returns its result; nil when c is a
// call of its own. What KIFF can't say joins nothing: the call then asks for
// itself, as it would alone.
//
// A trial's call never joins, since the question that waits is a real one;
// nor does KIFF's own read for a refund's case, which asks nobody and whose
// answer the taf never gets.
func (a *agent) joinWaiting(ctx context.Context, t Tool, c invocation.Call, params map[string]any) (json.RawMessage, string, error) {
	if a.trial != "" || t.caseRead {
		return nil, "", nil
	}
	waiting, err := a.g.Store.Waiting(ctx, c)
	if err != nil {
		return nil, "", err
	}
	work := context.WithoutCancel(ctx)
	for _, in := range waiting {
		if !sameRevision(in.ProfileRevision, t.ProfileRevision) {
			continue // its answer no longer applies (retry)
		}
		hold, same, err := a.g.API.AskAgain(work, a.key, in.ExceptionID, a.runGrant)
		if err != nil {
			if a.g.Logger != nil {
				a.g.Logger.WarnContext(work, "gateway: KIFF couldn't say whether a call joins one that waits",
					slog.String("invocation", in.Key), slog.String("err", err.Error()))
			}
			return nil, "", nil
		}
		if !same {
			continue
		}
		if err := a.g.Store.Join(work, c, in); err != nil {
			return nil, "", err
		}
		var out json.RawMessage
		if hold.Status == "approved" {
			// Answered already and not collected yet: this run collects it, as
			// a later try of the first would.
			out, err = a.retry(work, t, in, params)
		} else {
			out, err = a.replay(work, in.Key)
		}
		if err != nil {
			return nil, "", err
		}
		return withNote(out, joinedNote), in.Key, nil
	}
	return nil, "", nil
}
