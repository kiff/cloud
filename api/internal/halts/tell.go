package halts

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/stepsend"
)

// OwedFor is how long a resume's word is sent for. One that tafs cloud never
// took in that time is settled when somebody opens the taf: a taf doesn't
// start by itself days after its person's yes.
const OwedFor = 24 * time.Hour

// owedAtOnce bounds one pass.
const owedAtOnce = 200

// Teller is who hears that a halt was lifted: an error leaves it owed.
type Teller interface {
	Resumed(ctx context.Context, tenant, agent string) error
}

// TellOwed sends each owed resume's word to to, once, and marks the ones it
// took. note hears how each went. It answers how many were taken.
func TellOwed(ctx context.Context, s Store, to Teller, now time.Time, note func(h Halt, err error)) (int, error) {
	owed, err := s.Owed(ctx, now.Add(-OwedFor), owedAtOnce)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, h := range owed {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		err := to.Resumed(ctx, h.TenantID, h.AgentID)
		if err == nil {
			err = s.Told(ctx, h.TenantID, h.AgentID, *h.ResumedAt, now)
		}
		note(h, err)
		if err == nil {
			n++
		}
	}
	return n, nil
}

// TafsCloud is tafs cloud's route for a resume's word: URL is the route, and
// the step's audience.
type TafsCloud struct {
	URL    string
	Key    *permit.Key
	Iss    string
	Client *http.Client
	Now    func() time.Time
}

// Resumed sends KIFF's step for tenant's agent. A 2xx is taken; anything else
// is an error, and the word stays owed.
func (c TafsCloud) Resumed(ctx context.Context, tenant, agent string) error {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	tok, err := c.Key.SignResumeStep(c.Iss, c.URL, tenant, agent, now())
	if err != nil {
		return fmt.Errorf("sign a resume's step: %w", err)
	}
	return stepsend.Post(ctx, c.Client, "tafs cloud", c.URL, tok, map[string]string{"tenant": tenant, "agent": agent})
}
