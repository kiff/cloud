// Package stepsend sends KIFF's own signed word (a step, permit) to a service of ours that acts on it. It's sent again until it's
// taken, so what fails says only how, and never what was sent.
package stepsend

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"github.com/kiff/cloud/api/internal/requestlog"
)

// Post sends body to url under step. A 2xx is taken; anything else is an error. client nil is one that waits ten seconds.
func Post(ctx context.Context, client *http.Client, to, url, step string, body any) error {
	b, err := json.Marshal(body)
	if err != nil {
		return err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, url, bytes.NewReader(b))
	if err != nil {
		return err
	}
	req.Header.Set("Authorization", "Bearer "+step)
	req.Header.Set("Content-Type", "application/json")
	if client == nil {
		client = &http.Client{Timeout: 10 * time.Second, Transport: requestlog.Onward{}}
	}
	res, err := client.Do(req)
	if err != nil {
		return fmt.Errorf("%s: unreachable", to)
	}
	defer res.Body.Close()
	_, _ = io.Copy(io.Discard, io.LimitReader(res.Body, 64<<10))
	if res.StatusCode/100 != 2 {
		return fmt.Errorf("%s: status %d", to, res.StatusCode)
	}
	return nil
}
