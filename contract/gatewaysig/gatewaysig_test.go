package gatewaysig

import (
	"crypto/ed25519"
	"encoding/base64"
	"errors"
	"testing"
	"time"
)

func testKey(t *testing.T, id string, b byte) Key {
	t.Helper()
	seed := make([]byte, ed25519.SeedSize)
	for i := range seed {
		seed[i] = b
	}
	k, err := ParseKey(id + ":" + base64.RawURLEncoding.EncodeToString(seed))
	if err != nil {
		t.Fatal(err)
	}
	return k
}

// Only the exact body, on the route, with the credential and within the
// window it was signed for, by a key the API was given, verifies.
func TestOnlyTheGatewaysExactBodyVerifies(t *testing.T) {
	now := time.Unix(1_800_000_000, 0)
	k := testKey(t, "gw-1", 1)
	other := testKey(t, "gw-1", 2)
	keys, err := ParsePublicKeys(" " + k.Public().String() + " ,")
	if err != nil {
		t.Fatal(err)
	}
	body := []byte(`{"action_name":"send_funds","parameters":{"kiff_class":"money"}}`)
	const cred = "Bearer agent-key-1"
	h := k.Sign(RouteDecide, cred, body, now)

	if err := Verify(h, RouteDecide, cred, body, keys, now.Add(MaxAge)); err != nil {
		t.Fatalf("the gateway's own body: %v", err)
	}
	cases := []struct {
		name   string
		header string
		route  string
		cred   string
		body   string
		at     time.Time
		want   error
	}{
		{"no signature", "", RouteDecide, cred, string(body), now, ErrUnsigned},
		{"another body", h, RouteDecide, cred, `{"action_name":"send_funds","parameters":{"kiff_class":"write"}}`, now, ErrInvalid},
		{"another route", h, RouteTrial, cred, string(body), now, ErrInvalid},
		{"too old", h, RouteDecide, cred, string(body), now.Add(MaxAge + time.Second), ErrInvalid},
		{"ahead", h, RouteDecide, cred, string(body), now.Add(-MaxAhead - time.Second), ErrInvalid},
		{"another credential", h, RouteDecide, "Bearer agent-key-2", string(body), now, ErrInvalid},
		{"another key, same id", other.Sign(RouteDecide, cred, body, now), RouteDecide, cred, string(body), now, ErrInvalid},
		{"unknown key id", testKey(t, "gw-2", 1).Sign(RouteDecide, cred, body, now), RouteDecide, cred, string(body), now, ErrInvalid},
		{"garbled", "kid=gw-1,t=x,sig=y", RouteDecide, cred, string(body), now, ErrInvalid},
		{"extra field", h + ",x=1", RouteDecide, cred, string(body), now, ErrInvalid},
	}
	for _, c := range cases {
		if err := Verify(c.header, c.route, c.cred, []byte(c.body), keys, c.at); !errors.Is(err, c.want) {
			t.Errorf("%s: %v, want %v", c.name, err, c.want)
		}
	}
	if err := Verify(h, RouteDecide, cred, body, nil, now); !errors.Is(err, ErrInvalid) {
		t.Errorf("no keys: %v, want ErrInvalid", err)
	}
}

func TestKeysParse(t *testing.T) {
	for _, s := range []string{"", "gw-1", "gw 1:AAAA", "gw-1:AAAA"} {
		if _, err := ParseKey(s); err == nil {
			t.Errorf("ParseKey(%q) accepted", s)
		}
	}
	for _, s := range []string{"gw-1", "gw-1:AAAA", "a,b:" + testKey(t, "x", 1).Public().String()} {
		if _, err := ParsePublicKeys(s); err == nil {
			t.Errorf("ParsePublicKeys(%q) accepted", s)
		}
	}
	if keys, err := ParsePublicKeys(""); err != nil || len(keys) != 0 {
		t.Errorf("empty: %v %v", keys, err)
	}
}
