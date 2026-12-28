package alert

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
)

// Invariant: "no phone was told" is said only where the app backend said that nobody took the alert, and only of an ask's alert
// Category: what a person is told
// Attack: a backend that answers nothing, or with other words, or a lost answer sent again, reads as nobody told
// Refused: each of those is nothing known
func TestWhetherAPhoneWasToldIsTheBackendsWord(t *testing.T) {
	yes, no := true, false
	for name, c := range map[string]struct {
		outcome, answer string
		want            *bool
	}{
		"one phone":              {AskWaiting, `{"sent": 1, "quiet": 0, "phone": "known"}`, &yes},
		"two, one of them quiet": {AskWaiting, `{"sent": 2, "quiet": 1, "phone": "known"}`, &yes},
		"none":                   {AskWaiting, `{"sent": 0, "quiet": 0, "phone": "known"}`, &no},
		"alerts off on each":     {AskWaiting, `{"sent": 2, "quiet": 2, "phone": "known"}`, &no},
		"none, and not known":    {AskWaiting, `{"sent": 0, "quiet": 0, "phone": "not_known"}`, &no},
		"which one isn't known":  {AskWaiting, `{"sent": 1, "quiet": 0, "phone": "not_known"}`, nil},
		"from before, one":       {AskWaiting, `{"sent": 1}`, nil},
		"from before, none":      {AskWaiting, `{"sent": 0}`, nil},
		"it had this one before": {AskWaiting, `{"duplicate": true}`, nil},
		"no body":                {AskWaiting, ``, nil},
		"a page":                 {AskWaiting, `<html>ok</html>`, nil},
		"a word for a number":    {AskWaiting, `{"sent": "0", "quiet": 0, "phone": "known"}`, nil},
		"another alert":          {AskEnded, `{"sent": 0, "quiet": 0, "phone": "known"}`, nil},
	} {
		t.Run(name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = io.WriteString(w, c.answer) }))
			defer srv.Close()
			var got *bool
			sink := NewHTTPSink(true).WithTold(func(_ context.Context, tenant, ask string, told bool) {
				if tenant != "t1" || ask != "ask_1" {
					t.Errorf("said of %s, %s", tenant, ask)
				}
				got = &told
			})
			payload, err := json.Marshal(webhookPayload{TenantID: "t1", Outcome: c.outcome, Ask: &Ask{ID: "ask_1", Phone: "dev_1"}})
			if err != nil {
				t.Fatal(err)
			}
			if err := sink.Send(t.Context(), Target{URL: srv.URL}, payload); err != nil {
				t.Fatal(err)
			}
			if (got == nil) != (c.want == nil) || got != nil && *got != *c.want {
				t.Errorf("told %v, want %v", got, c.want)
			}
		})
	}
}
