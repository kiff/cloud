package handlers

import (
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// kiffServes sets what KIFF serves on a Card read at now: active (for a
// call) and changeable (for a change), from the Card's own dates, as
// mandate.Active and mandate.Changeable compute them. Fixtures stand in for
// KIFF with it; the dashboard itself never derives either.
func kiffServes(now time.Time, cards ...apiclient.Mandate) []apiclient.Mandate {
	out := make([]apiclient.Mandate, len(cards))
	for i, m := range cards {
		revoked := m.RevokedAt != nil && !now.Before(*m.RevokedAt)
		ended := m.ValidUntil != nil && !now.Before(*m.ValidUntil)
		started := m.ValidFrom == nil || !now.Before(*m.ValidFrom)
		m.Active = !revoked && !ended && started
		m.Changeable = !revoked && !ended && m.ArchivedAt == nil
		m.ChangeableServed = true
		out[i] = m
	}
	return out
}
