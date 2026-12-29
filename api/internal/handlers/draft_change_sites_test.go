package handlers

import (
	"testing"

	"github.com/kiff/cloud/api/internal/cardwords"
	"github.com/kiff/cloud/api/internal/tooloutcome"
	"github.com/kiff/cloud/api/internal/words"
)

// Invariant: two tools of one title on a change are told apart by the site each is for, and never by one that fits both
// Category: words, authority
// Attack: a change from one site to another says "No longer: Open a page · browse open adsw"; or it names a site that both have, or
// that one of them doesn't say, and its person can't tell which goes
// Refused: the name in words stands wherever the sites don't tell them apart
func TestToolsOfOneTitleAreToldApartByTheirSites(t *testing.T) {
	w := words.Of(words.EN)
	grants := []cardwords.Grant{{Action: "browse_open_adsw", Title: "Open a page"}, {Action: "browse_open_k2m4", Title: "Open a page"}, {Action: "browse_read_k2m4", Title: "Read a page"}}
	of := func(old, new []string) map[string]tooloutcome.ToolClass {
		return map[string]tooloutcome.ToolClass{"browse_open_adsw": {Sites: old}, "browse_open_k2m4": {Sites: new}, "browse_read_k2m4": {Sites: new}}
	}
	for name, c := range map[string]struct {
		old, new []string
		want     [2]string
	}{
		"one site each":      {[]string{"jma.example"}, []string{"tenki.example"}, [2]string{"jma.example", "tenki.example"}},
		"two sites on one":   {[]string{"jma.example", "wind.example"}, []string{"tenki.example"}, [2]string{"jma.example, wind.example", "tenki.example"}},
		"the same site":      {[]string{"jma.example"}, []string{"jma.example"}, [2]string{"browse open adsw", "browse open k2m4"}},
		"one that says none": {nil, []string{"tenki.example"}, [2]string{"browse open adsw", "browse open k2m4"}},
		"a name dressed up":  {[]string{"jm\u0430.example"}, []string{"tenki.example"}, [2]string{`jm\u0430.example`, "tenki.example"}},
	} {
		classes := of(c.old, c.new)
		for i, want := range c.want {
			if got := apart(grants, i, classes, w); got != want {
				t.Errorf("%s, %s: %q, want %q", name, grants[i].Action, got, want)
			}
		}
	}
}
