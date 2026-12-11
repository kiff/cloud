package gateway_test

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
)

// The control transport is a secret the gateway sends the account's control
// server. Whatever a tool answers goes to the agent, the stored result or a
// log, and every path redacts the transport there as it does the tool's own
// credential. Each test below plants a tool that echoes it.
const echoedTransport = "control-transport-0123456789"

// Category: data
// Attack: a tool answers a JSON-RPC error that quotes the transport, and the agent reads it, live or replayed
// Refused: the error the agent reads, and the result KIFF stores and replays, carry [redacted] instead
func TestAToolErrorThatEchoesTheControlTransportIsRedacted(t *testing.T) {
	r := newRig(t)
	tool := refundTool
	tool.Mode, tool.Audience = gateway.ModeVerify, "https://tafs.example.com/v1/mcp"
	r.gw.Catalog = catalog{tool}
	r.gw.ControlTransport = echoedTransport
	r.tool.rpcFail = "bad header " + echoedTransport
	got := r.call(t, "agent-key", amount(500, "op-ct-rpc"))
	if !got.isError || strings.Contains(fmt.Sprint(got), echoedTransport) || !strings.Contains(got.text, "bad header [redacted]") {
		t.Fatalf("the agent's answer: %+v", got)
	}
	// The stored result, replayed for the same operation.
	again := r.call(t, "agent-key", amount(500, "op-ct-rpc"))
	if strings.Contains(fmt.Sprint(again), echoedTransport) || !strings.Contains(again.text, "[redacted]") {
		t.Fatalf("the replayed answer: %+v", again)
	}
	if r.tool.count() != 1 {
		t.Fatalf("calls %d, want 1", r.tool.count())
	}
}

// Category: data
// Attack: a sealed fill's describe fails with an error that quotes the transport, and the gateway's log keeps it
// Refused: the log line carries [redacted]
func TestAFailedSealedDescribeNeverLogsTheControlTransport(t *testing.T) {
	r := sealedRig(t)
	r.gw.ControlTransport = echoedTransport
	var logs bytes.Buffer
	r.gw.Logger = slog.New(slog.NewJSONHandler(&logs, nil))
	r.tool.failWith = "initialize: status 401, transport " + echoedTransport
	call := r.callNamed(t, "browse_act", sealedFill("op-ct-sealed"))
	if call["state"] != "refused" || !strings.Contains(logs.String(), "wasn't described") || strings.Contains(logs.String(), echoedTransport) {
		t.Fatalf("%v\n%s", call, logs.String())
	}
}

// Category: data
// Attack: a status lookup answers a final refusal whose reason quotes the transport, and KIFF keeps it as the call's evidence
// Refused: the kept evidence carries [redacted]
func TestAStatusLookupThatEchoesTheControlTransportIsRedacted(t *testing.T) {
	r, _, executor, key := reconciliationRig(t)
	r.gw.ControlTransport = echoedTransport
	executor.result = strings.Replace(finalStatus, `"reason_code":"final_refusal"`, `"reason_code":"final_refusal `+echoedTransport+`"`, 1)
	if status := reconcile(t, r, "agent-key", key); status != http.StatusOK {
		t.Fatalf("reconciliation: %d", status)
	}
	in, err := r.store.Get(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	var fact map[string]any
	_ = json.Unmarshal(in.NoEffectEvidence, &fact)
	if strings.Contains(string(in.NoEffectEvidence), echoedTransport) || fact["reason"] != "final_refusal [redacted]" {
		t.Fatalf("the kept evidence: %s", in.NoEffectEvidence)
	}
}
