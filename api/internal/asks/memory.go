package asks

import (
	"context"
	"slices"
	"sync"
	"time"
)

// MemoryStore is the Store for tests and a single process.
type MemoryStore struct {
	mu     sync.Mutex
	asks   map[string]Ask
	lifted map[string]time.Time // tenant/computer → the last pause lifted
	yes    map[string]Ask       // tenant/computer → the last yes of a phone it had moved to
	slips  map[string][]byte    // ask → the hash of its slip, while its act runs
}

// NewMemoryStore returns an empty store.
func NewMemoryStore() *MemoryStore {
	return &MemoryStore{asks: map[string]Ask{}, lifted: map[string]time.Time{}, yes: map[string]Ask{}, slips: map[string][]byte{}}
}

// end leaves a open as status, at at, with its body deleted. Under mu.
func (s *MemoryStore) end(a Ask, status string, at time.Time) Ask {
	a.Status, a.Body = status, nil
	at = at.UTC()
	a.EndedAt = &at
	s.asks[a.ID] = a
	return a
}

// expire marks expired the open asks past their time. Under mu.
func (s *MemoryStore) expire(now time.Time) {
	for _, a := range s.asks {
		if a.Pending() && !now.Before(a.ExpiresAt) {
			s.end(a, StatusExpired, a.ExpiresAt)
		}
	}
}

func copyAsk(a Ask) Ask {
	a.Body = slices.Clone(a.Body)
	return a
}

func (s *MemoryStore) paused(tenant, computer string) bool {
	lifted := s.lifted[tenant+"/"+computer]
	var misses []time.Time
	for _, a := range s.asks {
		if a.Tenant == tenant && a.Computer == computer && a.Missed() && a.EndedAt != nil && a.EndedAt.After(lifted) {
			misses = append(misses, *a.EndedAt)
		}
	}
	return pausedBy(misses)
}

// unpaired is whether a person's computers nobody paired may ask now. Under mu.
func (s *MemoryStore) unpaired(tenant, subject string, now time.Time) error {
	since := s.lifted[tenant+"/"+UnpairedPause(subject)]
	var theirs []Ask
	for _, a := range s.asks {
		if a.Tenant != tenant || a.Subject != subject || !a.counted() {
			continue
		}
		if a.Pending() {
			return ErrOpen
		}
		if a.Status == StatusDone && a.EndedAt != nil && a.EndedAt.After(since) {
			since = *a.EndedAt
		}
		theirs = append(theirs, a)
	}
	var misses []time.Time
	for _, a := range theirs {
		if a.Missed() && a.EndedAt != nil && a.EndedAt.After(since) {
			misses = append(misses, *a.EndedAt)
		}
	}
	return unpairedHeld(misses, now)
}

func (s *MemoryStore) Open(_ context.Context, a Ask, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	for _, o := range s.asks {
		if o.Tenant == a.Tenant && o.Computer == a.Computer && o.Pending() {
			return ErrOpen
		}
	}
	if a.From != "" && s.wentOn(a.From, a.Tenant, a.Computer) {
		return ErrWentOn
	}
	if a.counted() {
		if err := waited(a, s.unpaired(a.Tenant, a.Subject, now)); err != nil {
			return err
		}
	} else if s.paused(a.Tenant, a.Computer) {
		return ErrPaused
	}
	var stales []time.Time
	for _, o := range s.asks {
		if o.Tenant == a.Tenant && o.Computer == a.Computer && o.Status == StatusStale && o.EndedAt != nil {
			stales = append(stales, *o.EndedAt)
		}
	}
	if staleCapped(stales, now) {
		return ErrStaleCapped
	}
	if a.Rests > 0 {
		var missed time.Time
		for _, o := range s.asks {
			if o.sameThing(a) && o.Pending() {
				return ErrOpenElsewhere
			}
			if o.same(a) && o.Computer == a.Computer && o.Missed() && o.EndedAt != nil && o.EndedAt.After(missed) {
				missed = *o.EndedAt
			}
		}
		if until := missed.Add(a.Rests); now.Before(until) && a.From == "" {
			return &WaitError{Until: until.UTC(), Same: true}
		}
	}
	a.Status, a.EndedAt = StatusOpen, nil
	s.asks[a.ID] = copyAsk(a)
	return nil
}

func (s *MemoryStore) Get(_ context.Context, id string, now time.Time) (Ask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	a, ok := s.asks[id]
	if !ok {
		return Ask{}, ErrNotFound
	}
	return copyAsk(a), nil
}

// wentOn is WentOn, under mu.
func (s *MemoryStore) wentOn(id, tenant, computer string) bool {
	for _, a := range s.asks {
		if a.From == id && a.Tenant == tenant && a.Computer == computer {
			return true
		}
	}
	return false
}

func (s *MemoryStore) WentOn(_ context.Context, id, tenant, computer string) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.wentOn(id, tenant, computer), nil
}

func (s *MemoryStore) OpenFor(_ context.Context, tenant, phone string, now time.Time) ([]Ask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	var out []Ask
	for _, a := range s.asks {
		if a.Tenant == tenant && a.Phone == phone && a.Status == StatusOpen {
			out = append(out, copyAsk(a))
		}
	}
	slices.SortFunc(out, func(a, b Ask) int { return a.CreatedAt.Compare(b.CreatedAt) })
	return out, nil
}

func (s *MemoryStore) Decline(_ context.Context, id, tenant, phone string, now time.Time) (Ask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	a, ok := s.asks[id]
	if !ok || a.Tenant != tenant || a.Phone != phone {
		return Ask{}, ErrNotFound
	}
	if a.Status != StatusOpen {
		return copyAsk(a), ErrNotOpen
	}
	return s.end(a, StatusDeclined, now), nil
}

func (s *MemoryStore) Stale(_ context.Context, id, tenant, phone string, now time.Time) (Ask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	a, ok := s.asks[id]
	if !ok || a.Tenant != tenant || a.Phone != phone {
		return Ask{}, ErrNotFound
	}
	if a.Status != StatusOpen || a.Service != ServicePlanque {
		return copyAsk(a), ErrNotOpen
	}
	return s.end(a, StatusStale, now), nil
}

func (s *MemoryStore) Close(_ context.Context, id, phone, method, path, bodySHA256 string, now time.Time) (Ask, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	a, ok := s.asks[id]
	if !ok || a.Phone != phone {
		return Ask{}, false, ErrNotFound
	}
	if !a.Pending() || a.Method != method || a.Path != path || a.BodySHA256 != bodySHA256 {
		return copyAsk(a), false, nil
	}
	a = s.end(a, StatusDone, now)
	if a.keeps() {
		s.yes[a.Tenant+"/"+a.Computer] = a
	}
	return a, true, nil
}

func (s *MemoryStore) Acting(_ context.Context, id, service string, slipSum []byte) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.asks[id]
	if !ok || a.Status != StatusDone || a.Service != service || a.CameTo != "" {
		return false, nil
	}
	a.CameTo = CameToActing
	s.asks[id], s.slips[id] = a, slipSum
	return true, nil
}

func (s *MemoryStore) CameTo(_ context.Context, id, tenant, service string, slipSum []byte, cameTo string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.asks[id]
	if !ok || a.Tenant != tenant || a.Service != service || a.CameToAt(now) != CameToActing || !sameSlip(s.slips[id], slipSum) {
		return false, nil
	}
	a.CameTo = cameTo
	s.asks[id] = a
	delete(s.slips, id)
	return true, nil
}

func (s *MemoryStore) AnsweredBy(_ context.Context, tenant, computer string) (string, time.Time, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.yes[tenant+"/"+computer]
	if !ok {
		return "", time.Time{}, ErrNotFound
	}
	return a.Phone, *a.EndedAt, nil
}

func (s *MemoryStore) SetTold(_ context.Context, id, tenant string, told bool) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if a, ok := s.asks[id]; ok && a.Tenant == tenant && (told || a.Told == nil) {
		a.Told = &told
		s.asks[id] = a
	}
	return nil
}

func (s *MemoryStore) EndFor(_ context.Context, tenant, device string, now time.Time) (ended []Ask, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	for _, a := range s.asks {
		if a.Tenant == tenant && a.Pending() && (a.Computer == device || a.Phone == device) {
			ended = append(ended, copyAsk(s.end(a, StatusEnded, now)))
		}
	}
	return ended, nil
}

func (s *MemoryStore) Paused(_ context.Context, tenant, computer string, now time.Time) (bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	if subject, ok := unpairedSubject(computer); ok {
		return s.unpaired(tenant, subject, now) == ErrPaused, nil
	}
	return s.paused(tenant, computer), nil
}

func (s *MemoryStore) LiftPause(_ context.Context, tenant, computer string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	s.lifted[tenant+"/"+computer] = now.UTC()
	return nil
}

func (s *MemoryStore) Cancel(_ context.Context, id, tenant, computer string, now time.Time) (Ask, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	a, ok := s.asks[id]
	if !ok || a.Tenant != tenant || a.Computer != computer {
		return Ask{}, ErrNotFound
	}
	if a.Status != StatusOpen {
		return copyAsk(a), ErrNotOpen
	}
	return s.end(a, StatusCancelled, now), nil
}

func (s *MemoryStore) Take(_ context.Context, id, phone, method, path, bodySHA256 string, now time.Time) (Ask, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	a, ok := s.asks[id]
	if !ok || a.Phone != phone {
		return Ask{}, false, ErrNotFound
	}
	if a.Status != StatusOpen || a.Method != method || a.Path != path || a.BodySHA256 != bodySHA256 {
		return copyAsk(a), false, nil
	}
	a.Status = StatusAnswering
	s.asks[id] = a
	return copyAsk(a), true, nil
}

func (s *MemoryStore) Release(_ context.Context, id, phone string, now time.Time) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.expire(now)
	if a, ok := s.asks[id]; ok && a.Phone == phone && a.Status == StatusAnswering {
		a.Status = StatusOpen
		s.asks[id] = a
	}
	return nil
}
