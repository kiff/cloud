package handlers

import (
	"encoding/json"
	"slices"
	"strconv"
	"time"

	"github.com/kiff/cloud/api/internal/agentdrafts"
	"github.com/kiff/cloud/api/internal/mandate"
)

// newUnsaid is whether the i-th Card of the plan is a new one that says
// nothing of how long a question waits. A revision that leaves it out keeps
// the Card's own.
func (p draftPlan) newUnsaid(i int) bool {
	m := p.cards[i]
	return m.HoldExpiry == mandate.HoldExpiryKeep && !slices.ContainsFunc(p.revises, func(r agentdrafts.Revised) bool { return r.ID == m.ID })
}

// unsaidWaits are the plan's new Cards, by index, that ask their owner and
// don't say how long a question waits.
func (p draftPlan) unsaidWaits() []int {
	var out []int
	for i := range p.cards {
		if p.newUnsaid(i) && p.cards[i].OnExceed != mandate.OnExceedRefuse {
			out = append(out, i)
		}
	}
	return out
}

// withWaits writes KIFF's wait (mandate.DefaultHoldExpiry) on the Cards at
// waited, of raw, the plan's Cards as sent. So it's in what the draft's
// version holds: a question waits as long as the person read when they signed,
// whatever KIFF's default is by then.
func (p draftPlan) withWaits(raw []json.RawMessage, waited []int) []json.RawMessage {
	out := slices.Clone(raw)
	for _, i := range waited {
		var card map[string]json.RawMessage
		if i >= len(out) || json.Unmarshal(out[i], &card) != nil {
			continue
		}
		card["hold_expiry"], _ = json.Marshal(waitWord)
		if b, err := json.Marshal(card); err == nil {
			out[i], p.cards[i].HoldExpiry = b, mandate.DefaultHoldExpiry
		}
	}
	return out
}

// waitWord is mandate.DefaultHoldExpiry as a Card's body spells one.
var waitWord = strconv.FormatInt(int64(mandate.DefaultHoldExpiry/time.Hour), 10) + "h"
