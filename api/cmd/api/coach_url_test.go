package main

import "testing"

// Coach's tools are said to be at one of the platform's own control hosts, or the API doesn't start: a yes to them anywhere
// else couldn't be carried out.
func TestCoachsAddressIsOnAControlHost(t *testing.T) {
	const hosts = "https://tafs.example, https://other.example/"
	for at, ok := range map[string]bool{"": true, "https://tafs.example/v1/mcp": true, "https://OTHER.example/mcp": true,
		"http://tafs.example/v1/mcp": false, "https://tafs.example.org/v1/mcp": false, "https://elsewhere.example/mcp": false, "tafs.example": false, "/v1/mcp": false} {
		err := checkCoachURL(func(k string) string { return map[string]string{envCoachURL: at, "KIFF_CONTROL_HOSTS": hosts}[k] })
		if (err == nil) != ok {
			t.Errorf("%q: %v", at, err)
		}
	}
	if checkCoachURL(func(k string) string { return map[string]string{envCoachURL: "https://tafs.example/v1/mcp"}[k] }) == nil {
		t.Error("taken with no control host")
	}
}
