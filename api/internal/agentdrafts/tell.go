package agentdrafts

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/stepsend"
)

// A yes is given on whatever device is in its person's hand, and what it sets going is made by tafs cloud. Told by the app that took
// the yes, nothing was made where that app was closed. So KIFF, which verified the yes, tells it.

// ToldFor is how long an approval's word is sent for. One that tafs cloud never took in that time is settled when somebody opens the
// chat it stands in: nothing starts by itself days after its person's yes.
const ToldFor = 24 * time.Hour

// YesGivenBack is who a draft says withdrew it, where its yes came to nothing and tafs cloud gave it back: no person did.
const YesGivenBack = "kiff:approved-step"

// toldAtOnce bounds one pass.
const toldAtOnce = 200

// Teller is who hears that a draft was approved: an error leaves it owed.
type Teller interface {
	Approved(ctx context.Context, d D) error
}

// TellApproved sends the word of each approval that's owed to to, once, and marks the ones it took. note hears how each went. It
// answers how many were taken.
func TellApproved(ctx context.Context, s Store, to Teller, now time.Time, note func(d D, err error)) (int, error) {
	owed, err := s.Untold(ctx, now.Add(-ToldFor), toldAtOnce)
	if err != nil {
		return 0, err
	}
	n := 0
	for _, d := range owed {
		if err := ctx.Err(); err != nil {
			return n, err
		}
		err := to.Approved(ctx, d)
		if err == nil {
			err = s.Told(ctx, d.TenantID, d.ID, now)
		}
		note(d, err)
		if err == nil {
			n++
		}
	}
	return n, nil
}

// TafsCloud is tafs cloud's route for an approval's word: URL is the route, and the step's audience.
type TafsCloud struct {
	URL    string
	Key    *permit.Key
	Iss    string
	Client *http.Client
	Now    func() time.Time
}

// Approved sends KIFF's step for d: that there's an approval to read, and nothing of what it says.
func (c TafsCloud) Approved(ctx context.Context, d D) error {
	now := time.Now
	if c.Now != nil {
		now = c.Now
	}
	step, err := c.Key.SignApprovedStep(c.Iss, c.URL, d.TenantID, d.ID, now())
	if err != nil {
		return fmt.Errorf("sign an approval's step: %w", err)
	}
	return stepsend.Post(ctx, c.Client, "tafs cloud", c.URL, step, map[string]string{"tenant": d.TenantID, "draft": d.ID})
}
