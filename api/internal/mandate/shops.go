package mandate

import (
	"net/url"
	"regexp"
	"slices"
	"strings"

	"golang.org/x/net/idna"
	"golang.org/x/net/publicsuffix"
)

// MaxShops bounds the shops one purchase rule names.
const MaxShops = 20

var (
	hostName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)
	allDigit = regexp.MustCompile(`^[0-9]+$`)
)

// ShopNamed is said, a shop's host or its https address, as a Card keeps it: the host as a browser writes it, with no "www." in
// front, so that whoever names www.stationer.example has named its checkout.stationer.example too (contract.OnSites). "" where it
// names no one shop: another scheme or port, an address by number, a name of one word, or one under which anybody may have a shop
// of their own (a public suffix, a shop builder's own domain among them), which would stand for them all.
func ShopNamed(said string) string {
	host := strings.TrimSpace(said)
	if strings.Contains(host, "://") {
		u, err := url.Parse(host)
		if err != nil || !strings.EqualFold(u.Scheme, "https") || u.User != nil || u.Port() != "" && u.Port() != "443" {
			return ""
		}
		host = u.Hostname()
	}
	host, err := idna.Lookup.ToASCII(host)
	if err != nil || len(host) > 253 || !hostName.MatchString(host) || allDigit.MatchString(host[strings.LastIndex(host, ".")+1:]) {
		return ""
	}
	if bare, had := strings.CutPrefix(host, "www."); had && strings.Contains(bare, ".") {
		host = bare
	}
	if suffix, _ := publicsuffix.PublicSuffix(host); suffix == host {
		return ""
	}
	return host
}

// ShopsProblem is why shops can't stand on a rule, or "": at most MaxShops, each once and as ShopNamed keeps it.
func ShopsProblem(shops []string) string {
	if len(shops) > MaxShops {
		return "at most 20 shops"
	}
	for i, s := range shops {
		if s == "" || ShopNamed(s) != s {
			return "each shop is its web address's host, such as stationer.example, and never one that many shops share"
		}
		if slices.Contains(shops[:i], s) {
			return "each shop once"
		}
	}
	return ""
}
