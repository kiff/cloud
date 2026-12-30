package contract

import (
	"slices"
	"testing"
)

func TestAnAddressOfTheTestStacksIsNoneOfPeoples(t *testing.T) {
	for raw, want := range map[string][2]bool{ // an address, an origin
		"https://api.test.example":      {true, true},
		"https://api.test.example:8443": {true, true},
		"https://mcp.test.example/mcp":  {true, false},
		"https://test.example/":         {true, false},
		"https://TEST.example":          {true, false},
		"":                              {}, "test.example": {}, "http://test.example": {}, "https://": {}, "https://a@test.example": {},
		"https://test.example?x=1": {}, "https://test.example#x": {}, "https://kiff.dev": {}, "https://API.kiff.dev": {}, "https://api.kiff.dev.": {},
		"https://mcp.kiff.dev:8443/mcp": {}, "https://www.kiff.dev": {}, "https://cloud.tafs.kiff.dev": {}, "https://127.0.0.1": {}, "https://[::1]:8443": {},
		"https://notkiff.dev": {true, true}, "https://kiff.dev.test.example": {true, true},
	} {
		if got := [2]bool{TestStackAddress(raw), TestStackOrigin(raw)}; got != want {
			t.Errorf("%q: %v, not %v", raw, got, want)
		}
	}
}

func TestASettingAtPeoplesIsNamed(t *testing.T) {
	env := map[string]string{"ALERTS": "https://a.test.example/x, https://cloud.tafs.kiff.dev/v1/kiff/alerts", "HOST": "API.kiff.dev.", "PORT": "mcp.kiff.dev:443", "OWN": "https://notkiff.dev/x,web.test.example,web.test.example:8443", "NONE": "",
		"PATH": "planque.kiff.dev/v1", "PATHPORT": "own.test.example,planque.kiff.dev:443/v1?x=1", "QUERY": "https://planque.kiff.dev?x=1", "DOT": ".kiff.dev"}
	got := AtPeoples(func(k string) string { return env[k] }, "ALERTS", "HOST", "PORT", "OWN", "NONE", "UNSET", "PATH", "PATHPORT", "QUERY", "DOT")
	if !slices.Equal(got, []string{"ALERTS", "HOST", "PORT", "PATH", "PATHPORT", "QUERY", "DOT"}) {
		t.Errorf("at people's: %v", got)
	}
}
