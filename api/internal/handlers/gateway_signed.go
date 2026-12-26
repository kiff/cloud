package handlers

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	"github.com/kiff/cloud/contract/gatewaysig"

	"github.com/kiff/cloud/api/internal/domain"
)

// Only KIFF's gateway decides a call in the gateway's domain. It decides
// with the agent's own credential, and adds facts only it knows: the tool's
// class (GatewayClassParam and the rest), whether its owner asks each call
// (GatewayOwnerAskParam), the unit it read (GatewayUnitParam). Whoever holds
// the agent's credential could send the same request, with facts of its
// choosing, and take the permit a verify-mode tool accepts alone.
//
// So the gateway signs the exact body it sends (gatewaysig), and a decide
// or trial in its domain whose body it didn't sign is refused: never decided
// as if it carried fewer facts, where a call with no class is a write.

// unsignedGatewayCall says a call in the gateway's domain reached a decision
// without the mark its verified signature sets: refused, never decided.
func unsignedGatewayCall(ctx context.Context, spec domain.Spec) bool {
	return spec.Domain == gatewayDomain && !gatewaySignedFrom(ctx)
}

// reasonGatewayUnsigned is the refusal's reason.
const reasonGatewayUnsigned = "gateway_signature"

const gatewayUnsignedMessage = "a call in the gateway's domain is decided only as KIFF's gateway sends it; nothing was decided"

// WithProposalsGatewayKeys gives the keys the gateway's calls are verified
// with (KIFF_GATEWAY_VERIFY_KEYS). With none, every call in the gateway's
// domain is refused.
func WithProposalsGatewayKeys(keys []gatewaysig.PublicKey) ProposalsOption {
	return func(h *ProposalsHandler) { h.gatewayKeys = keys }
}

// gatewaySigned says whether body, sent to route, is the gateway's own.
func (h *ProposalsHandler) gatewaySigned(r *http.Request, route string, body []byte) bool {
	err := gatewaysig.Verify(r.Header.Get(gatewaysig.Header), route, r.Header.Get("Authorization"), body, h.gatewayKeys, h.now())
	if err != nil && !errors.Is(err, gatewaysig.ErrUnsigned) {
		h.logger.WarnContext(r.Context(), "proposals: a gateway call's signature isn't valid", slog.String("route", route))
	}
	return err == nil
}

// gatewaySignedKey marks a request whose body KIFF verified as the
// gateway's own (gatewaySigned), on the route it was checked for.
type gatewaySignedKey struct{}

// withGatewaySigned marks ctx as carrying a call the gateway signed: only
// then are the facts it adds about the call read (takeClass).
func withGatewaySigned(ctx context.Context) context.Context {
	return context.WithValue(ctx, gatewaySignedKey{}, true)
}

// gatewaySignedFrom says whether ctx carries a call the gateway signed.
func gatewaySignedFrom(ctx context.Context) bool {
	signed, _ := ctx.Value(gatewaySignedKey{}).(bool)
	return signed
}

// maxDecideBody is the largest body decide and trial read. The gateway takes
// an agent's request of up to 1 MiB (its MCP endpoint reads no more) and
// sends the arguments on, re-encoded: Go's encoder writes <, > and & as
// \u003c and the like, six bytes for one, so the gateway's own body can be
// up to about 6 MiB. 8 MiB leaves that room and still bounds what one
// request holds in memory.
const maxDecideBody = 8 << 20

// MaxDecideBody is maxDecideBody, the largest body any route reads, for the
// server's own cap on every body (cmd/api), which is never below it.
const MaxDecideBody = maxDecideBody

type ownLookKey struct{}

// withOwnLook marks ctx as deciding the gateway's own look at a checkout
// before a pay (contract.DescribeID), signed by it: a decision, and no call of
// the taf's (proposals.DecisionRow.OwnLook).
func withOwnLook(ctx context.Context) context.Context {
	return context.WithValue(ctx, ownLookKey{}, true)
}

func ownLook(ctx context.Context) bool {
	is, _ := ctx.Value(ownLookKey{}).(bool)
	return is
}
