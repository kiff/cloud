package mandate

import (
	"context"
	"slices"
	"time"
)

// issueCarrying writes ms, each with what its totals begin with (carried); s.mu must be held.
func (s *MemoryStore) issueCarrying(ms []Mandate, by string, at time.Time) error {
	if s.failDraws != nil && len(ms) > 0 {
		return s.failDraws // what was counted can't be read: nothing is written
	}
	was, lines := s.countedLocked(ms)
	for _, m := range ms {
		s.issueLocked(m, by)
	}
	for _, m := range ms {
		m = s.mandates[key(m.TenantID, m.ID)]
		more, _, err := carried(m, was, lines, at)
		if err != nil {
			return err
		}
		for _, l := range more {
			k := key(l.TenantID, l.MandateID, l.ProposalID, l.QuantityKey)
			s.draws[k] = l.Draw
			if l.Release != nil {
				if s.releases == nil {
					s.releases = map[string]EffectRelease{}
				}
				s.releases[k] = *l.Release
			}
			if l.Surcharge != nil {
				if s.surcharges == nil {
					s.surcharges = map[string]EffectSurcharge{}
				}
				s.surcharges[k] = *l.Surcharge
			}
		}
	}
	return nil
}

// countedLocked is the Cards of ms' holders, those that have ended among them, and the lines those holders' calls left on them.
func (s *MemoryStore) countedLocked(ms []Mandate) (was []Mandate, lines []CountedLine) {
	if len(ms) == 0 {
		return nil, nil
	}
	all := slices.Clone(ms)
	for _, m := range ms {
		if cur, ok := s.mandates[key(m.TenantID, m.ID)]; ok {
			all = append(all, cur)
		}
	}
	holders := holdersOfAll(all)
	for _, m := range s.mandates {
		if m.TenantID == ms[0].TenantID {
			was = append(was, m)
		}
	}
	for k, d := range s.draws {
		if d.TenantID != ms[0].TenantID || !slices.Contains(holders, d.Subject) {
			continue
		}
		l := CountedLine{Draw: d}
		if r, ok := s.releases[k]; ok {
			l.Release = &r
		}
		if sc, ok := s.surcharges[k]; ok {
			l.Surcharge = &sc
		}
		lines = append(lines, l)
	}
	return was, lines
}

// Beginnings is what each total of ms would begin with.
func (s *MemoryStore) Beginnings(_ context.Context, _ string, ms []Mandate, at time.Time) (map[string][]Beginning, error) {
	s.mu.RLock()
	defer s.mu.RUnlock()
	if s.failDraws != nil {
		return nil, s.failDraws
	}
	was, lines := s.countedLocked(ms)
	return beginnings(ms, was, lines, at)
}
