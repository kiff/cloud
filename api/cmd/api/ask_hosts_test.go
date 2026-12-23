package main

import (
	"reflect"
	"slices"
	"testing"

	"github.com/kiff/cloud/api/internal/asks"
)

// Every service a computer may ask its phone about has a setting, and one that isn't there is named.
func TestAMissingAskHostIsNamed(t *testing.T) {
	all := asks.Hosts{KIFF: "api.kiff.test", Tafs: "tafs.kiff.test", Gateway: "mcp.kiff.test", Planque: "planque.kiff.test"}
	if got := missingAskHosts(all); len(got) != 0 {
		t.Errorf("all there: %v", got)
	}
	if got := missingAskHosts(asks.Hosts{KIFF: "api.kiff.test", Tafs: "tafs.kiff.test"}); !slices.Equal(got, []string{envAskHostGateway, envAskHostPlanque}) {
		t.Errorf("two missing: %v", got)
	}
	if got, fields := missingAskHosts(asks.Hosts{}), reflect.TypeOf(asks.Hosts{}).NumField(); len(got) != fields {
		t.Errorf("none there: %v, for %d services", got, fields)
	}
}
