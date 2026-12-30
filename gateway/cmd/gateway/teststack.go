package main

import (
	"errors"
	"fmt"
	"strings"

	"github.com/kiff/cloud/contract"
)

// checkTestStack is why the test stack's gateway wouldn't start, or nil; any other KIFF's isn't looked at. The API's own check
// (api/cmd/api's testStackPosture) says the rest. Its resource and issuer default to people's, so one left out would have it take
// itself for theirs.
func checkTestStack(getenv func(string) string) error {
	if !contract.IsTestStack(getenv) {
		return nil
	}
	var errs []error
	for _, name := range []string{"KIFF_GATEWAY_RESOURCE", "KIFF_OAUTH_ISSUER"} {
		if !contract.TestStackAddress(getenv(name)) {
			errs = append(errs, fmt.Errorf("%s=%s needs %s: an https address of its own, and none of production's", contract.EnvName, contract.TestStack, name))
		}
	}
	if on := strings.TrimSpace(getenv("KIFF_PURCHASES_LIVE")); on != "" && !strings.EqualFold(on, "off") {
		errs = append(errs, fmt.Errorf("%s=%s buys with test money: leave KIFF_PURCHASES_LIVE out", contract.EnvName, contract.TestStack))
	}
	return errors.Join(errs...)
}
