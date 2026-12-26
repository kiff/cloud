package main

import "github.com/kiff/cloud/api/internal/asks"

// missingAskHosts are the settings of h that aren't there, by name. Without
// one, every ask a computer makes of that service is refused as not askable,
// and nothing else says why: production ran without two of them, and nobody's
// computer could ask for an app's connection.
func missingAskHosts(h asks.Hosts) []string {
	var out []string
	for _, s := range []struct{ name, host string }{
		{envAskHostKIFF, h.KIFF}, {envAskHostTafs, h.Tafs}, {envAskHostGateway, h.Gateway}, {envAskHostPlanque, h.Planque},
	} {
		if s.host == "" {
			out = append(out, s.name)
		}
	}
	return out
}
