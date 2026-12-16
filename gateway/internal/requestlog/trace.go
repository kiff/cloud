package requestlog

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"net/url"
	"regexp"
)

// A request's W3C trace: the
// trace id the caller sent in `traceparent`, or a new one, with this hop's own
// span id. It's a label for following one request across our own services,
// never an authority: nothing authorizes, deduplicates or looks anything up by
// it, and it isn't the request_id this package also logs (a per-hop id).
//
// Only the header's W3C shape is taken: version 00, a 32-hex trace id and a
// 16-hex parent id, neither all zeros, and 2-hex flags. Anything else is
// dropped and a new trace is made; the raw header is never logged or kept.
// `tracestate` and `baggage` are never read.
type Trace struct {
	ID     string // 32 lowercase hex
	Span   string // this hop's span id, 16 lowercase hex
	Parent string // the caller's span id; empty when the trace began here
}

// Header is the trace's `traceparent` for a call to our next service, with
// this hop's span as the parent.
func (t Trace) Header() string { return "00-" + t.ID + "-" + t.Span + "-01" }

var traceparent = regexp.MustCompile(`^00-([0-9a-f]{32})-([0-9a-f]{16})-[0-9a-f]{2}$`)

// traceOf is the request's trace: the caller's, when its header has the W3C
// shape, else a new one.
func traceOf(r *http.Request) Trace {
	if m := traceparent.FindStringSubmatch(r.Header.Get("traceparent")); m != nil && !allZero(m[1]) && !allZero(m[2]) {
		return Trace{ID: m[1], Span: newID(8), Parent: m[2]}
	}
	return Trace{ID: newID(16), Span: newID(8)}
}

func allZero(s string) bool {
	for _, c := range s {
		if c != '0' {
			return false
		}
	}
	return true
}

// newID is n random bytes as lowercase hex, never all zeros.
func newID(n int) string {
	b := make([]byte, n)
	for {
		if _, err := rand.Read(b); err == nil && !allZero(hex.EncodeToString(b)) {
			return hex.EncodeToString(b)
		}
	}
}

// TraceFrom is the trace Wrap gave the request ctx belongs to, if any.
func TraceFrom(ctx context.Context) (Trace, bool) {
	if info, ok := ctx.Value(contextKey{}).(*requestInfo); ok {
		return info.trace, true
	}
	return Trace{}, false
}

// Onward is a transport that sends the request's trace on, for a client that
// calls our own next service (planque, kiff/agents, KIFF's own api) and no
// one else: a vendor's API, a model provider or a page never gets it. With no
// trace in the request's context, nothing is added.
//
// Only, when set, narrows it to the requests it accepts: a client that calls
// our own services and vendors alike (the gateway's tool client) sends the
// trace to ours alone.
type Onward struct {
	Base http.RoundTripper
	Only func(*url.URL) bool
}

func (o Onward) RoundTrip(r *http.Request) (*http.Response, error) {
	base := o.Base
	if base == nil {
		base = http.DefaultTransport
	}
	if t, ok := TraceFrom(r.Context()); ok && (o.Only == nil || o.Only(r.URL)) {
		r = r.Clone(r.Context())
		r.Header.Set("traceparent", t.Header())
	}
	return base.RoundTrip(r)
}
