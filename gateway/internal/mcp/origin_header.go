package mcp

import (
	"net/http"
	"strings"
)

// OriginHeader puts one header on every request to the origins it names
// (scheme://host[:port], lower case), and on no other: the control server's
// transport goes with each of its listings and calls, and a redirect to
// another origin doesn't carry it. A request that already has the header
// (a caller's own) is sent without it there and with it only where named.
type OriginHeader struct {
	Next    http.RoundTripper
	Origins map[string]bool
	Name    string
	Value   string
}

// RoundTrip implements http.RoundTripper.
func (o *OriginHeader) RoundTrip(req *http.Request) (*http.Response, error) {
	next := o.Next
	if next == nil {
		next = http.DefaultTransport
	}
	named := o.Value != "" && req.URL != nil && o.Origins[strings.ToLower(req.URL.Scheme+"://"+req.URL.Host)]
	if !named && req.Header.Get(o.Name) == "" {
		return next.RoundTrip(req)
	}
	r := req.Clone(req.Context())
	r.Header.Del(o.Name)
	if named {
		r.Header.Set(o.Name, o.Value)
	}
	return next.RoundTrip(r)
}

// WithOriginHeader returns a copy of c whose requests carry name: value to
// origins, and only there; c itself is unchanged. With no value or no
// origins it returns c.
func WithOriginHeader(c *http.Client, origins map[string]bool, name, value string) *http.Client {
	if value == "" || len(origins) == 0 {
		return c
	}
	out := *c
	out.Transport = &OriginHeader{Next: c.Transport, Origins: origins, Name: name, Value: value}
	return &out
}
