package handlers_test

import (
	"crypto/ed25519"
	"net/http"
	"time"

	"github.com/kiff/cloud/contract/gatewaysig"

	"github.com/kiff/cloud/api/internal/handlers"
)

// testGatewayKey is the gateway's call key in these tests: drivePost signs
// every decide and trial with it, as the gateway does, and a handler given
// gatewaySigned() verifies with its public half.
var testGatewayKey = gatewaysig.Key{ID: "gw-test", Priv: ed25519.NewKeyFromSeed(make([]byte, ed25519.SeedSize))}

func gatewaySigned() handlers.ProposalsOption {
	return handlers.WithProposalsGatewayKeys([]gatewaysig.PublicKey{testGatewayKey.Public()})
}

// signAsGateway signs req's body as the gateway would, when it is a decide
// or a trial.
func signAsGateway(req *http.Request, body []byte) {
	if route := req.Method + " " + req.URL.Path; route == gatewaysig.RouteDecide || route == gatewaysig.RouteTrial {
		req.Header.Set(gatewaysig.Header, testGatewayKey.Sign(route, req.Header.Get("Authorization"), body, time.Now()))
	}
}
