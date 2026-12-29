package alert

import (
	"context"
	"encoding/json"
	"io"
)

// Told is what the app backend says of an ask's alert (AskWaiting), once it has handed it on: whether the phone that's asked shows
// it. The backend says how many phones took it (sent), how many of those show nothing, with their alerts off (quiet), and whether
// it knows which of them is the one asked (phone). None that shows it is "no phone was told"; some, and the one asked isn't known,
// is nothing known. So is an answer without all three, and one that it had this alert before.
type Told func(ctx context.Context, tenant, ask string, told bool)

// maxToldAnswer bounds what's read of a backend's answer: a few words.
const maxToldAnswer = 4 << 10

// WithTold has the sink hand on what a backend answers of an ask's alert, the first time and each time it's sent again.
func (s *HTTPSink) WithTold(told Told) *HTTPSink {
	s.told = told
	return s
}

func (s *HTTPSink) tell(ctx context.Context, payload []byte, answer io.Reader) {
	if s.told == nil {
		return
	}
	var ev struct {
		Outcome string `json:"outcome"`
		Tenant  string `json:"tenant_id"`
		Ask     *Ask   `json:"ask"`
	}
	if json.Unmarshal(payload, &ev) != nil || ev.Outcome != AskWaiting || ev.Ask == nil {
		return
	}
	var said struct {
		Sent  *int   `json:"sent"`
		Quiet *int   `json:"quiet"`
		Phone string `json:"phone"`
	}
	b, err := io.ReadAll(io.LimitReader(answer, maxToldAnswer))
	if err != nil || json.Unmarshal(b, &said) != nil || said.Sent == nil || said.Quiet == nil || *said.Quiet < 0 || *said.Quiet > *said.Sent {
		return
	}
	shown := *said.Sent > *said.Quiet
	if shown && said.Phone != "known" {
		return
	}
	s.told(ctx, ev.Tenant, ev.Ask.ID, shown)
}
