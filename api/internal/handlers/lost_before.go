package handlers

import (
	"context"
	"log/slog"
	"maps"
	"net/http"

	kiffproposal "github.com/kiff/kiff/pkg/kiff/proposal"

	"github.com/kiff/cloud/contract"
)

// A change isn't sent twice because its first answer was lost. The gateway names the calls like it whose answer was lost
// (contract.ParamLostBefore); KIFF knows which of them their person has spoken of, and holds this one for the newest that
// nobody has (mandate.Request.LostBefore).

// LostCalls says which of an account's lost calls nobody has said yet of whether it went through (tooloutcome.Postgres).
type LostCalls interface {
	StillLost(ctx context.Context, tenant string, keys []string) (string, error)
}

// WithProposalsLostCalls binds what's known of lost calls. Without it, or where it can't be read, one the gateway names isn't
// known: the call waits.
func WithProposalsLostCalls(l LostCalls) ProposalsOption {
	return func(h *ProposalsHandler) { h.lostCalls = l }
}

// takeLostBefore takes the calls the gateway names out of its call's parameters, leaving the caller's map as it was.
func takeLostBefore(inGateway bool, prop kiffproposal.ActionProposal) ([]string, kiffproposal.ActionProposal) {
	v, ok := prop.Parameters[contract.ParamLostBefore]
	if !ok {
		return nil, prop
	}
	prop.Parameters = maps.Clone(prop.Parameters)
	delete(prop.Parameters, contract.ParamLostBefore)
	if !inGateway {
		return nil, prop
	}
	var keys []string
	list, _ := v.([]any)
	for _, x := range list {
		if k, _ := x.(string); k != "" && k != prop.ID {
			keys = append(keys, k)
		}
	}
	return keys, prop
}

type lostBeforeKey struct{}

// withLostBefore marks ctx as deciding a call like keys, of which the newest that nobody has spoken of holds it.
func (h *ProposalsHandler) withLostBefore(ctx context.Context, tenant string, keys []string) context.Context {
	if len(keys) == 0 {
		return ctx
	}
	key := keys[0]
	if h.lostCalls != nil {
		still, err := h.lostCalls.StillLost(ctx, tenant, keys)
		if err != nil {
			h.logger.WarnContext(ctx, "proposals: what became of a lost call couldn't be read, so one like it waits",
				slog.String("tenant", tenant), slog.String("err", err.Error()))
		} else if key = still; key == "" {
			return ctx
		}
	}
	return context.WithValue(ctx, lostBeforeKey{}, key)
}

func lostBeforeFrom(ctx context.Context) string {
	k, _ := ctx.Value(lostBeforeKey{}).(string)
	return k
}

// refuseWaitsOnLost refuses a yes to a call that waits to hear what became of an earlier one like it: only that answer sends it,
// and a yes here would send it on a guess. Refusing it stays open, since that sends nothing.
func (h *MandatesHandler) refuseWaitsOnLost(w http.ResponseWriter, r *http.Request, tenant, id string) bool {
	e, err := h.store.Exception(r.Context(), tenant, id)
	if err != nil || !e.WaitsOnLost() {
		return false // no such hold is answered for below
	}
	writeJSON(w, http.StatusConflict, map[string]string{"error": "waits_on_lost_call", "proposal": e.Request.LostBefore,
		"detail": "a call like this one was sent and nobody knows yet what became of it: say whether that one went through (Did this happen?), and this one goes or ends by it"})
	return true
}
