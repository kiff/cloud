package gateway

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"

	"github.com/kiff/cloud/contract"

	"github.com/kiff/cloud/gateway/internal/invocation"
)

const TerminalNoEffectV1 = contract.TerminalNoEffectV1

// This contract is an explicit owner choice for a trusted business executor.
// Its structured response guarantees that the exact operation had no effect
// and cannot execute later. Generic MCP errors and free text are not evidence.
func terminalNoEffect(t Tool, in invocation.Invocation, res json.RawMessage) json.RawMessage {
	return noEffectEvidence(t, in, res, true)
}

func noEffectEvidence(t Tool, in invocation.Invocation, res json.RawMessage, direct bool) json.RawMessage {
	if t.OutcomeContract != TerminalNoEffectV1 || t.IdempotencyArg == "" {
		return nil
	}
	var result struct {
		IsError    bool `json:"isError"`
		Structured struct {
			Outcome struct {
				Operation string `json:"operation_id"`
				Effect    string `json:"effect"`
				Terminal  bool   `json:"terminal"`
				Reason    string `json:"reason_code"`
			} `json:"kiff_outcome"`
		} `json:"structuredContent"`
	}
	if json.Unmarshal(res, &result) != nil || (direct && !result.IsError) || (!direct && result.IsError) {
		return nil
	}
	o := result.Structured.Outcome
	if o.Operation != in.Key || o.Effect != "none" || !o.Terminal || strings.TrimSpace(o.Reason) == "" || len(o.Reason) > 200 {
		return nil
	}
	e, _ := json.Marshal(map[string]any{"contract": TerminalNoEffectV1, "operation_id": in.Key, "agent_id": in.AgentID, "action": in.Tool, "reason": o.Reason})
	return e
}

// AppRefusedV1 is the evidence of a call its relay connection sent and the app refused with a definite no.
const AppRefusedV1 = "app_refused_v1"

// appRefusedEvidence is the evidence that a call did nothing, read from its relay connection's word on the app's answer
// (contract.AppRefused), or nil. Only a planque connection's tool for this account is read so, as connectionRefusal is:
// planque takes refused_by out of any app's own answer, so an app can't write it.
func appRefusedEvidence(t Tool, relays []string, tenant string, in invocation.Invocation, res json.RawMessage) json.RawMessage {
	if connectionGrant(t, relays, tenant) == "" || toolError(res) == "" {
		return nil
	}
	var r struct {
		Structured struct {
			RefusedBy string `json:"refused_by"`
			contract.AppRefused
		} `json:"structuredContent"`
	}
	if json.Unmarshal(res, &r) != nil || r.Structured.RefusedBy != contract.RefusedByApp || !r.Structured.NothingHappened() {
		return nil
	}
	e, _ := json.Marshal(map[string]any{"contract": AppRefusedV1, "operation_id": in.Key, "agent_id": in.AgentID, "action": in.Tool,
		"reason": fmt.Sprintf("the app refused it (%d)", r.Structured.Status)})
	return e
}

type effectReconciler interface {
	ReconcileEffects(context.Context, string, string) error
}

// Only after the terminal result/evidence commits can the API append release
// records. A failed reconciliation keeps budget charged and is retried when
// this result is collected again; it never causes another tool send.
func (a *agent) reconcileEffects(ctx context.Context, in invocation.Invocation) {
	// A vendor's larger figure is counted again on each collection until
	// apps/api has it: the surcharge is idempotent and reads only the
	// gateway's recorded verify read (verify.go).
	if vendorUsedMore(in.VerifyEvidence) {
		if s, ok := a.g.API.(effectSurcharger); ok {
			if err := s.SurchargeEffects(ctx, a.key, in.Key); err != nil && a.g.Logger != nil {
				a.g.Logger.WarnContext(ctx, "gateway: a surcharge is pending", slog.String("invocation", in.Key), slog.String("err", err.Error()))
			}
		}
	}
	// A call the gateway recorded as never sent (failed), or one its relay
	// connection refused saying it sent nothing (connection_refusal), is
	// evidence of no effect too: apps/api reads that record itself, never
	// this process's say-so (tooloutcome: not sent, refused by the
	// connection).
	// A send the connection handed to the person is such evidence only once
	// planque said the person declined it or let it lapse: until then they
	// may still send it, and once sent it's done.
	if in.ConnectionHeld != "" {
		if in.HeldEnd != HeldDeclined && in.HeldEnd != HeldExpired {
			return
		}
	} else if len(in.NoEffectEvidence) == 0 && in.State != invocation.StateFailed && in.ConnectionRefusal == "" {
		return
	}
	r, ok := a.g.API.(effectReconciler)
	if !ok {
		return
	}
	if err := r.ReconcileEffects(ctx, a.key, in.Key); err != nil && a.g.Logger != nil {
		a.g.Logger.WarnContext(ctx, "gateway: effect reconciliation pending", slog.String("invocation", in.Key), slog.String("err", err.Error()))
	}
}

// heldStore finds and ends held calls by their hand (invocation.Store).
type heldStore interface {
	HeldByHand(ctx context.Context, tenant, hand string) (invocation.Invocation, error)
	EndHeld(ctx context.Context, key, end string) (bool, error)
}

// endHeld ends the held call handed to the person as hand, as planque
// answered the read of it on t's connection: only a call held on that same
// grant, and only once. Declined or expired gives its Card's room back.
func (a *agent) endHeld(ctx context.Context, t Tool, hand, end string) {
	hs, ok := a.g.Store.(heldStore)
	if !ok {
		return
	}
	in, err := hs.HeldByHand(ctx, a.me.TenantID, hand)
	if err != nil {
		return
	}
	held, err := a.tool(ctx, in.Tool)
	if err != nil || connectionGrant(held, a.g.Relays, a.me.TenantID) != connectionGrant(t, a.g.Relays, a.me.TenantID) {
		return
	}
	won, err := hs.EndHeld(ctx, in.Key, end)
	if err != nil || !won {
		if err != nil && a.g.Logger != nil {
			a.g.Logger.WarnContext(ctx, "gateway: a handed send's end was not recorded", slog.String("invocation", in.Key), slog.String("err", err.Error()))
		}
		return
	}
	in.HeldEnd = end
	if a.g.Logger != nil {
		a.g.Logger.InfoContext(ctx, "gateway: a handed send ended", slog.String("event", "gateway_held_end"),
			slog.String("invocation", in.Key), slog.String("held_end", end))
	}
	a.reconcileEffects(ctx, in)
}
