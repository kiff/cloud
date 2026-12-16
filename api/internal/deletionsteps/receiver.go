// Package deletionsteps sends KIFF's deletion steps for an account deleted
// from its dashboard to tafs cloud and planque: each call carries KIFF's
// signed step for that one step on that one account, for that one receiver.
package deletionsteps

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/kiff/cloud/api/internal/permit"
	"github.com/kiff/cloud/api/internal/requestlog"
)

// Receiver is one service that takes the steps. URL is the route the steps
// go to, the step's name appended (tafs cloud:
// https://cloud.tafs.kiff.dev/v1/kiff-deletion; planque: its base plus
// /v1/accounts/{tenant}/kiff-deletion), and the step's audience. {tenant}
// in URL is replaced by the account.
type Receiver struct {
	ReceiverName string
	URL          string
	Key          *permit.Key
	Iss          string
	Client       *http.Client
	Now          func() time.Time
}

// Name is the receiver's name in the account's record of halts.
func (r Receiver) Name() string { return r.ReceiverName }

// Step sends step for tenantID. A 2xx is done; anything else is an error,
// and the step stays owed.
func (r Receiver) Step(ctx context.Context, tenantID, step string) error {
	now := time.Now
	if r.Now != nil {
		now = r.Now
	}
	aud := strings.ReplaceAll(r.URL, "{tenant}", url.PathEscape(tenantID))
	tok, err := r.Key.SignDeletionStep(r.Iss, aud, tenantID, step, now())
	if err != nil {
		return fmt.Errorf("sign %s: %w", step, err)
	}
	body, _ := json.Marshal(map[string]string{"tenant": tenantID})
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, aud+"/"+step, bytes.NewReader(body))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	client := r.Client
	if client == nil {
		// The request's trace goes on to our own services, tafs cloud and planque (requestlog.Onward).
		client = &http.Client{Timeout: 30 * time.Second, Transport: requestlog.Onward{}}
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: unreachable", r.ReceiverName, step)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("%s %s: status %d", r.ReceiverName, step, res.StatusCode)
	}
	return nil
}
