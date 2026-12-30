package contract

import (
	"net"
	"net/url"
	"strings"
)

// KIFF_ENV names the environment that each of KIFF's programs runs in, and TestStack is its value in the test stack: a KIFF of its
// own that tries run on, held at its start to all that people's is, with nothing of people's in it.
const (
	EnvName   = "KIFF_ENV"
	TestStack = "teststack"
)

// IsTestStack says whether getenv is the test stack's.
func IsTestStack(getenv func(string) string) bool {
	return strings.EqualFold(strings.TrimSpace(getenv(EnvName)), TestStack)
}

// TestStackAddress says raw is an https address that the test stack may have as its own, a path allowed: on a name, and one that isn't
// kiff.dev's or under it, where people's KIFF, tafs and planque are and where a cookie of theirs reaches.
func TestStackAddress(raw string) bool {
	u, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || u.Scheme != "https" || u.User != nil || u.RawQuery != "" || u.Fragment != "" {
		return false
	}
	host := u.Hostname()
	return host != "" && net.ParseIP(host) == nil && !peoples(host)
}

// peoples says host is kiff.dev or under it.
func peoples(host string) bool {
	host = strings.TrimSuffix(strings.ToLower(host), ".")
	return host == "kiff.dev" || strings.HasSuffix(host, ".kiff.dev")
}

// AtPeoples are the settings among names that hold an address of people's, one of several with commas between them included: a URL,
// or a bare host. A test stack's KIFF starts with none, so that no yes, alert or call of a try reaches somebody.
func AtPeoples(getenv func(string) string, names ...string) []string {
	var at []string
	for _, name := range names {
		for _, one := range strings.Split(getenv(name), ",") {
			host := strings.TrimSpace(one)
			if _, rest, ok := strings.Cut(host, "://"); ok {
				host = rest
			}
			// The host alone, whatever is written after it.
			if i := strings.IndexAny(host, "/?#"); i >= 0 {
				host = host[:i]
			}
			host = host[strings.LastIndex(host, "@")+1:]
			if h, _, err := net.SplitHostPort(host); err == nil {
				host = h
			}
			if peoples(host) {
				at = append(at, name)
				break
			}
		}
	}
	return at
}

// TestStackOrigin is TestStackAddress for an origin alone, written as a browser writes it, with no last slash: an issuer is held to it
// letter for letter by whoever checks what KIFF signed.
func TestStackOrigin(raw string) bool {
	u, err := url.Parse(raw)
	return TestStackAddress(raw) && err == nil && raw == "https://"+strings.ToLower(u.Host)
}
