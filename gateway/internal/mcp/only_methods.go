package mcp

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"slices"
)

// OnlyMethods is a transport that sends a JSON-RPC request only when its
// method is one of Methods, and refuses anything else before it leaves: a
// client built on it can't call a tool, whatever its caller asks. Only POST
// is sent, and a batch is refused whole if any of its methods isn't listed.
type OnlyMethods struct {
	Base    http.RoundTripper
	Methods []string
}

// ListOnly are the methods a list of a server's tools sends: the protocol's
// discovery and handshake, and tools/list.
var ListOnly = []string{"server/discover", "initialize", "notifications/initialized", "tools/list"}

func (o OnlyMethods) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method != http.MethodPost || req.Body == nil {
		return nil, fmt.Errorf("mcp: only a JSON-RPC POST is sent on this client")
	}
	body, err := io.ReadAll(req.Body)
	req.Body.Close()
	if err != nil {
		return nil, err
	}
	var one struct {
		Method string `json:"method"`
	}
	var many []struct {
		Method string `json:"method"`
	}
	methods := []string{}
	switch {
	case json.Unmarshal(body, &one) == nil:
		methods = append(methods, one.Method)
	case json.Unmarshal(body, &many) == nil && len(many) > 0:
		for _, m := range many {
			methods = append(methods, m.Method)
		}
	default:
		return nil, fmt.Errorf("mcp: a request whose method can't be read isn't sent on this client")
	}
	for _, m := range methods {
		if !slices.Contains(o.Methods, m) {
			return nil, fmt.Errorf("mcp: %q isn't sent on this client", m)
		}
	}
	req.Body = io.NopCloser(bytes.NewReader(body))
	req.ContentLength = int64(len(body))
	base := o.Base
	if base == nil {
		base = http.DefaultTransport
	}
	return base.RoundTrip(req)
}
