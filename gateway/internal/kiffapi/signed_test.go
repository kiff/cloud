package kiffapi

import (
	"context"
	"crypto/ed25519"
	"io"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/kiff/cloud/contract/gatewaysig"
)

// The gateway signs the exact body of its decide and trial calls, and
// nothing else: the API reads the facts the gateway adds to a call only
// from a body it signed (gatewaysig).
func TestTheGatewaySignsItsDecideAndTrialCalls(t *testing.T) {
	key := gatewaysig.Key{ID: "gw-1", Priv: ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))}
	keys := []gatewaysig.PublicKey{key.Public()}
	seen := map[string]bool{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		body, _ := io.ReadAll(r.Body)
		route := r.Method + " " + r.URL.Path
		h := r.Header.Get(gatewaysig.Header)
		switch route {
		case gatewaysig.RouteDecide, gatewaysig.RouteTrial:
			if err := gatewaysig.Verify(h, route, r.Header.Get("Authorization"), body, keys, time.Now()); err != nil {
				t.Errorf("%s: %v", route, err)
			}
		default:
			if h != "" {
				t.Errorf("%s is signed", route)
			}
		}
		seen[route] = true
		switch route {
		case gatewaysig.RouteDecide:
			_, _ = w.Write([]byte(`{"outcome":"allowed"}`))
		case gatewaysig.RouteTrial:
			_, _ = w.Write([]byte(`{"decision":"allowed"}`))
		default:
			_, _ = w.Write([]byte(`{"status":"trying"}`))
		}
	}))
	defer srv.Close()
	c := New(srv.URL, srv.Client())
	c.SignWith(key)
	ctx := context.Background()
	if _, err := c.Decide(ctx, "key", Proposal{ID: "tc-1", ActionName: "send_funds", Parameters: map[string]any{"kiff_class": "money"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.Trial(ctx, "key", TrialCall{ActionName: "send_funds", Draft: "live", Run: "run-1"}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.TrialOpen(ctx, "key", "drf_1"); err != nil {
		t.Fatal(err)
	}
	if !seen[gatewaysig.RouteDecide] || !seen[gatewaysig.RouteTrial] || len(seen) != 3 {
		t.Fatalf("requests: %v", seen)
	}
}
