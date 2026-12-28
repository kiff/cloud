package contract

import (
	"regexp"
	"slices"
	"strings"
)

// A browser connection's page tool fills in and clicks on a site's pages, so what one call does is known only at the call, and
// each asks. A search in the site's own box changes nothing and sends nobody anything but the person's own words: its owner may
// open that step alone, by a line that says so. Every other step of the tool asks as before.

// ClassArgStep is the argument that a page step's class goes with (ParamClassArgs), and that an opening of such a step names.
// The gateway writes it from what the step does, as the browser read the page, and never from a name or a call's own word.
const ClassArgStep = "step"

// The steps the gateway tells apart. A search is one text of the person's own words typed into a form that only fetches, sent to
// the page's own site, with nothing else filled, ticked or pressed. A scroll moves the view.
const (
	StepSearch = "search"
	StepScroll = "scroll"
)

// PageTool says whether action is a browser connection's page tool, by the name planque gives it: its own, and a key after it.
func PageTool(action string) bool {
	return action == "browse_act" || strings.HasPrefix(action, "browse_act_")
}

// OpensPages says whether action is the tool of a browser connection that opens the page at an address, by the name planque gives it.
func OpensPages(action string) bool {
	return action == "browse_open" || strings.HasPrefix(action, "browse_open_")
}

// NarrowOpening says whether an opening that names argument opens what one of the whole class doesn't: it says what is read, or
// which step goes by itself, and an owner who opened the class so that each call asks said neither.
func NarrowOpening(argument string) bool {
	return argument == ClassArgAbout || argument == ClassArgStep
}

// SitesNamed are the sites in the name of a browser's connection, as planque writes it: each host, with a comma between. None
// where it's no such list, or one that was cut short: what isn't named whole can't be told to its person.
func SitesNamed(name string) []string {
	var out []string
	for _, s := range strings.Split(name, ",") {
		if s = strings.TrimSpace(s); !siteName.MatchString(s) {
			return nil
		}
		out = append(out, s)
	}
	return out
}

var siteName = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]*[a-z0-9])?(\.[a-z0-9]([a-z0-9-]*[a-z0-9])?)+$`)

// OnSites says whether host is one of sites or under one, as planque opens them.
func OnSites(host string, sites []string) bool {
	return slices.ContainsFunc(sites, func(s string) bool { return host == s || strings.HasSuffix(host, "."+s) })
}
