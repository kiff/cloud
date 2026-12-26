package contract

import (
	"regexp"
	"slices"
	"strings"
)

// VendorCall is where a tool's calls go at its vendor, for one reached with a person's own key: the method, and the host and path
// as they're sent, with FilledPart for each whole part that a call fills in. Its name there says nothing that holds: it's what a
// description calls it. KIFF finds the reviewed row of such a call by this alone.
//
// Where the vendor's own server makes the call (an app's sign-in), nobody here sends a method. What's sent is one tool of that
// server's and the operation it's to run: then Tool and Operation say those, Address is the server, and Method is left out.
type VendorCall struct {
	Method    string `json:"method,omitempty"`
	Address   string `json:"address"`
	Tool      string `json:"tool,omitempty"`
	Operation string `json:"operation,omitempty"`
}

// FilledPart stands in an address for a whole part of the path that each call fills in.
const FilledPart = "{}"

var (
	callHost = regexp.MustCompile(`^[a-z0-9]([a-z0-9.-]*[a-z0-9])?(:[0-9]{1,5})?$`)
	callPart = regexp.MustCompile(`^[A-Za-z0-9._~!$&'()*+,;=:@-]+$`)
	callName = regexp.MustCompile(`^[A-Za-z0-9_.-]{1,128}$`)
	callHow  = []string{"GET", "HEAD", "POST", "PUT", "PATCH", "DELETE"}
)

// Fault is what keeps c from being one call, read one way by everybody, or "". An escape, a query, a step up or an empty part
// could be tidied into another address.
func (c VendorCall) Fault() string {
	parts := strings.Split(c.Address, "/")
	if c.Tool != "" || c.Operation != "" {
		switch {
		case c.Method != "":
			return "calls says a method, or a tool and its operation, never both"
		case !callName.MatchString(c.Tool) || !callName.MatchString(c.Operation):
			return "calls names a tool of the vendor's server and the operation it runs, both as they're sent"
		case len(c.Address) > 512 || !callHost.MatchString(parts[0]):
			return "calls names no server: its host in lower case, and its path if it has one, such as mcp.example.com"
		}
		return badPart(parts[1:])
	}
	switch {
	case !slices.Contains(callHow, c.Method):
		return "calls names no method: GET, HEAD, POST, PUT, PATCH or DELETE"
	case len(c.Address) > 512 || len(parts) < 2 || !callHost.MatchString(parts[0]):
		return "calls names no address: a host in lower case and a path, such as api.example.com/v1/notes/{}"
	}
	return badPart(parts[1:])
}

func badPart(parts []string) string {
	for _, p := range parts {
		if p != FilledPart && (!callPart.MatchString(p) || p == "." || p == "..") {
			return "calls has a part of an address that isn't one: each is sent as it's written, or is {}"
		}
	}
	return ""
}
