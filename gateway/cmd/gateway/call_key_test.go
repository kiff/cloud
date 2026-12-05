package main

import (
	"crypto/ed25519"
	"encoding/base64"
	"strings"
	"testing"
	"time"

	"github.com/kiff/cloud/contract/gatewaysig"
)

func callKey(t *testing.T, id string, b byte) (signing string, k gatewaysig.Key) {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = b
	}
	signing = id + ":" + base64.RawURLEncoding.EncodeToString(seed)
	k, err := gatewaysig.ParseKey(signing)
	if err != nil {
		t.Fatal(err)
	}
	return signing, k
}

// The deploy checks the pair before it installs anything: only a signing key
// whose public half the API holds passes, and no error carries a key's value.
func TestTheDeployChecksTheCallKeyPair(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	signing, k := callKey(t, "gw-1", 1)
	_, other := callKey(t, "gw-1", 2)
	_, next := callKey(t, "gw-2", 3)

	for name, verify := range map[string]string{
		"its own half":      k.Public().String(),
		"during a rotation": next.Public().String() + "," + k.Public().String(),
	} {
		if kid, err := checkCallKey(signing, verify, now); err != nil || kid != "gw-1" {
			t.Errorf("%s: %q %v", name, kid, err)
		}
	}
	for name, c := range map[string]struct{ signing, verify string }{
		"another key, same id":  {signing, other.Public().String()},
		"only the next key":     {signing, next.Public().String()},
		"no verify keys":        {signing, ""},
		"no signing key":        {"", k.Public().String()},
		"a garbled verify list": {signing, "gw-1:AAAA"},
	} {
		_, err := checkCallKey(c.signing, c.verify, now)
		if err == nil {
			t.Errorf("%s: passed", name)
			continue
		}
		seed := strings.SplitN(signing, ":", 2)[1]
		if strings.Contains(err.Error(), seed) {
			t.Errorf("%s: the error carries the signing key: %v", name, err)
		}
	}
}
