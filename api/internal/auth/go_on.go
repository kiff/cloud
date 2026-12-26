package auth

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"slices"
	"strconv"
)

// What a refusal for want of a person's signature says about going on (go_on): how the act can still be done.
const (
	// GoOnSign: this device signs it.
	GoOnSign = "sign"
	// GoOnAsk: this computer asks its person's phone (POST /v1/me/asks).
	GoOnAsk = "ask"
	// GoOnAddPhone: no phone of theirs approves yet. Adding one is the way.
	GoOnAddPhone = "add_phone"
	// GoOnNotYet: it may be asked for, and their phone's app doesn't draw it yet.
	GoOnNotYet = "not_yet"
	// GoOnOnPhone: it's never asked for from a computer. It's done on the phone, there.
	GoOnOnPhone = "on_phone"
)

// GoOn says how id can go on with KIFF's own route for method and path, or "" when nobody can say: an unread device, a route
// that wants no signature. signed: the refused request came signed, and KIFF verified it, so the same signature again is no way
// on.
type GoOn func(ctx context.Context, id Identity, method, path string, signed bool) string

// GoOnChecked says how id can go on with a request that another service had KIFF check (POST /v1/me/device-signature).
type GoOnChecked func(ctx context.Context, id Identity, method, path string) string

// WithGoOn has every refusal for want of a signature say how to go on.
func (p *RoutePolicy) WithGoOn(goOn GoOn) *RoutePolicy {
	p.goOn = goOn
	return p
}

// unsignedRefusals are the errors of a 403 that a person's signature would have met.
var unsignedRefusals = []string{"view_only", "approval_key_required", "critical_key_required", "signature_required"}

// maxRefusal bounds a refusal read to say how to go on. A longer answer goes out as it is.
const maxRefusal = 16 << 10

// goOnWriter holds back a 403 until its handler is done, and adds go_on when it's one of unsignedRefusals. Every other
// answer passes through as it's written. So the policy and every handler refuse as they do, and none can forget it.
type goOnWriter struct {
	http.ResponseWriter
	held bytes.Buffer
	is   bool
}

func (w *goOnWriter) WriteHeader(status int) {
	if status == http.StatusForbidden && !w.is {
		w.is = true
		return
	}
	if !w.is {
		w.ResponseWriter.WriteHeader(status)
	}
}

func (w *goOnWriter) Write(b []byte) (int, error) {
	if w.is {
		return w.held.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

// Unwrap lets http.ResponseController reach the writer below.
func (w *goOnWriter) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Flush sends what was written, for a stream. A 403 held back waits for its end.
func (w *goOnWriter) Flush() {
	if !w.is {
		_ = http.NewResponseController(w.ResponseWriter).Flush()
	}
}

// end sends a 403 held back, with how to go on where say knows.
func (w *goOnWriter) end(say func() string) {
	if !w.is {
		return
	}
	body := w.held.Bytes()
	var said map[string]json.RawMessage
	var code string
	if len(body) <= maxRefusal && json.Unmarshal(body, &said) == nil && json.Unmarshal(said["error"], &code) == nil &&
		slices.Contains(unsignedRefusals, code) && said["go_on"] == nil {
		if word := say(); word != "" {
			said["go_on"] = json.RawMessage(strconv.Quote(word))
			if with, err := json.Marshal(said); err == nil {
				body = append(with, '\n')
			}
		}
	}
	w.Header().Del("Content-Length")
	w.ResponseWriter.WriteHeader(http.StatusForbidden)
	_, _ = w.ResponseWriter.Write(body)
}
