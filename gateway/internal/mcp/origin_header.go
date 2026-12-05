package mcp

import (
	"context"
	"net/http"
	"strings"
)

// OriginHeader puts one header on every request to the origins it names
// (scheme://host[:port], lower case, a default port left out), and on no
// other: the control server's transport goes with each of its listings and
// calls, and a redirect to another origin doesn't carry it. A request whose
// context withholds it (WithoutOriginHeader: a tool call that isn't the
// control server's own) goes without it, there too. A request that already
// has the header (a caller's own) is sent without it, and with it only where
// named.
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
	_, withheld := req.Context().Value(withheldKey{}).(bool)
	named := o.Value != "" && !withheld && req.URL != nil && o.Origins[Origin(req.URL.Scheme, req.URL.Host)]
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

// withheldKey marks a context whose requests never carry the origin header.
type withheldKey struct{}

// WithoutOriginHeader returns ctx with the origin header withheld from its
// requests, wherever they go.
func WithoutOriginHeader(ctx context.Context) context.Context {
	return context.WithValue(ctx, withheldKey{}, true)
}

// Origin is scheme://host[:port] in lower case, without the scheme's default
// port (https://a:443 is https://a), as OriginHeader compares them.
func Origin(scheme, host string) string {
	scheme, host = strings.ToLower(scheme), strings.ToLower(host)
	if h, port, ok := strings.Cut(host, ":"); ok && !strings.Contains(port, ":") && (scheme == "https" && port == "443" || scheme == "http" && port == "80") {
		host = h
	}
	return scheme + "://" + host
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
