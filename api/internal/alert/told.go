package alert

import (
	"context"
	"encoding/json"
	"io"
)

// Told is what the app backend says of an ask's alert (AskWaiting), once it has handed it on: whether any of its person's phones
// took it. It's called only where the backend says so, by how many took it ("sent"): an answer that says nothing of it, or that it
// had this alert before, is nothing known, and never "no phone was told".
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
		Sent *int `json:"sent"`
	}
	b, err := io.ReadAll(io.LimitReader(answer, maxToldAnswer))
	if err != nil || json.Unmarshal(b, &said) != nil || said.Sent == nil || *said.Sent < 0 {
		return
	}
	s.told(ctx, ev.Tenant, ev.Ask.ID, *said.Sent > 0)
}
