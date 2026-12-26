package contract

import (
	"regexp"
	"slices"
	"strings"
)

// VendorCall is where a tool's calls go at its vendor, for one reached with a person's own key: the method, and the host and path
// as they're sent, with FilledPart for each whole part that a call fills in. Its name there says nothing that holds: it's what a
// description calls it. KIFF finds the reviewed row of such a call by this alone.
type VendorCall struct {
	Method  string `json:"method"`
	Address string `json:"address"`
}

// FilledPart stands in an address for a whole part of the path that each call fills in.
const FilledPart = "{}"

var (
	callHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$`)
	callPart = regexp.MustCompile(`^[A-Za-z0-9._~!$&'()*+,;=:@-]+$`)
	callHow  = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"}
)

// Fault is what keeps c from being one call, read one way by everybody, or "". An escape, a query, a step up or an empty part
// could be tidied into another address.
func (c VendorCall) Fault() string {
	parts := strings.Split(c.Address, "/")
	switch {
	case !slices.Contains(callHow, c.Method):
		return "calls names no method: GET, HEAD, POST, PUT, PATCH or DELETE"
	case len(c.Address) > 512 || len(parts) < 2 || !callHost.MatchString(parts[0]):
		return "calls names no address: a host in lower case and a path, such as api.example.com/v1/notes/{}"
	}
	for _, p := range parts[1:] {
		if p != FilledPart && (!callPart.MatchString(p) || p == "." || p == "..") {
			return "calls has a part of an address that isn't one: each is sent as it's written, or is {}"
		}
	}
	return ""
}
