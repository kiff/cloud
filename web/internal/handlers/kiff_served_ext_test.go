package handlers_test

import (
	"time"

	"github.com/kiff/cloud/web/internal/apiclient"
)

// kiffServes (as in the internal tests) sets what KIFF serves on a Card read at now: active (for a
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

// kiffServesJSON is kiffServes for a fixture written as a JSON map: it
// copies each Card and sets active and changeable from its revoked_at,
// valid_from, valid_until and archived_at.
func kiffServesJSON(now time.Time, cards ...map[string]any) []map[string]any {
	at := func(m map[string]any, k string) *time.Time {
		switch v := m[k].(type) {
		case time.Time:
			return &v
		case *time.Time:
			return v
		case string:
			if t, err := time.Parse(time.RFC3339, v); err == nil {
				return &t
			}
		}
		return nil
	}
	out := make([]map[string]any, len(cards))
	for i, c := range cards {
		m := apiclient.Mandate{RevokedAt: at(c, "revoked_at"), ValidFrom: at(c, "valid_from"), ValidUntil: at(c, "valid_until"), ArchivedAt: at(c, "archived_at")}
		m = kiffServes(now, m)[0]
		cp := make(map[string]any, len(c)+2)
		for k, v := range c {
			cp[k] = v
		}
		cp["active"], cp["changeable"] = m.Active, m.Changeable
		out[i] = cp
	}
	return out
}
