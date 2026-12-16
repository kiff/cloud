package gateway_test

import (
	"context"
	"encoding/json"
	"testing"

	"github.com/kiff/cloud/gateway/internal/gateway"
	"github.com/kiff/cloud/gateway/internal/invocation"
	"github.com/kiff/cloud/gateway/internal/thune"
)

// heldSend is planque's answer when a hosted browser's step tried to send and
// planque held it (planque send_hand.go, heldSendAnswer): isError, refused_by
// "connection", code held_send, sent true only when earlier steps ran. Handed,
// it also names the hand and state "handed": the person sees what it would
// send on their phone and sends it exactly as held, or not.
func heldSend(handed, sent bool) json.RawMessage {
	text := "Refused by planque: step 2: the page tried to send (POST to https://desk.example), and planque held it before it left the browser"
	extra := ""
	if handed {
		text += ". It's handed to the person, who sees what it would send and sends it exactly as held, or not; nothing has left yet"
		extra = `,"hand":"hh_test1","state":"handed","next":"The person decides on their phone."`
	}
	s := "false"
	if sent {
		s = "true"
	}
	return json.RawMessage(`{"content":[{"type":"text","text":"` + text + `."}],"isError":true,` +
		`"structuredContent":{"refused_by":"connection","code":"held_send","sent":` + s + `,"steps_run":1,` +
		`"held":{"method":"POST","origin":"https://desk.example"}` + extra + `}}`)
}

// Invariant: a send planque handed to the person is never read as refused or as never sent.
// Category: failure-modes
// Attack: planque holds a hosted browser's send and hands it to the person, who may still send it
// Refused: the gateway records it held for the person, never a connection refusal: the Card's room stays drawn
//
// Try 6 (16 Dec): planque held the desk reply's Send and handed it to the
// person, and KIFF filed it as connection_refusal held_send, so its draw was
// given back as if nothing could ever leave, and the apps said "Not sent: the
// connection refused it". A held send that isn't handed (it can't be shown,
// or there's no hold) is never sent, and stays a refusal.
func TestAHandedSendIsHeldForThePersonNotRefused(t *testing.T) {
	for _, tc := range []struct {
		name          string
		answer        json.RawMessage
		held, refusal string
		release       bool
	}{
		{"handed, nothing ran before it", heldSend(true, false), "held_send", "", false},
		{"handed, after a step that ran", heldSend(true, true), "held_send", "", false},
		{"not handed: never sent", heldSend(false, false), "", "held_send", true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			a := &reconciliationAPI{fakeAPI: r.api}
			relay := refundTool
			relay.Mode, relay.UpstreamURL = gateway.ModeRelay, "https://planque.example/mcp/t1/grt_1"
			relay.Audience = relay.UpstreamURL
			r.gw.API, r.gw.Catalog, r.gw.Relays = a, catalog{relay}, []string{"https://planque.example"}
			r.gw.Credentials = creds{"t1/issue_refund": "relay-transport"}
			r.tool.answer = tc.answer
			got := r.call(t, "agent-key", amount(500, "op-held"))
			if !got.isError || r.tool.count() != 1 {
				t.Fatalf("%+v, tool calls = %d", got, r.tool.count())
			}
			in := recorded(t, r.store, "op-held")
			if in.State != invocation.StateForwarded || in.ConnectionHeld != tc.held || in.ConnectionRefusal != tc.refusal {
				t.Fatalf("recorded %s, held %q, refusal %q; want forwarded, held %q, refusal %q",
					in.State, in.ConnectionHeld, in.ConnectionRefusal, tc.held, tc.refusal)
			}
			if len(in.NoEffectEvidence) != 0 {
				t.Fatalf("no-effect evidence recorded: %s", in.NoEffectEvidence)
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			if released := len(a.releases) > 0; released != tc.release {
				t.Fatalf("releases %v, want a release: %v", a.releases, tc.release)
			}
		})
	}
}

// Invariant: a refund planque handed to the person keeps its request's claim.
// Category: money
// Attack: a refund's send is held and handed to the person, and a second taf takes the same request
// Refused: thune ends it unknown, never not sent: the claim isn't released, and KIFF never sends it again
func TestAHandedRefundKeepsItsClaim(t *testing.T) {
	for _, tc := range []struct {
		name   string
		answer json.RawMessage
		end    string
		second bool
	}{
		{"handed", heldSend(true, false), thune.ExecUnknown, false},
		{"not handed", heldSend(false, false), thune.ExecNotSent, true},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRefundRig(t)
			r.proc.refundAnswer = tc.answer
			onPlanque := func(t gateway.Tool) gateway.Tool {
				t.Mode, t.UpstreamURL = gateway.ModeRelay, "https://planque.example/mcp/t1/grt_1"
				t.Audience = t.UpstreamURL
				return t
			}
			r.gw.Catalog = catalog{onPlanque(governedRefund), onPlanque(readTool("get_account")), onPlanque(readTool("get_charge")), onPlanque(readTool("list_refunds"))}
			r.gw.Relays = []string{"https://planque.example"}
			r.gw.Credentials = creds{"t1/issue_refund": "relay-transport", "t1/get_account": "relay-transport", "t1/get_charge": "relay-transport", "t1/list_refunds": "relay-transport"}
			got := r.call(t, "agent-key", caseCall(200, "ticket-7", "op-held"))
			if !got.isError || r.proc.refundWrites() != 1 {
				t.Fatalf("isError=%v text=%q writes=%d", got.isError, got.text, r.proc.refundWrites())
			}
			if a := r.adjustment(t, "op-held"); a.Execution != tc.end {
				t.Fatalf("thune execution = %s, want %s", a.Execution, tc.end)
			}
			r.proc.refundAnswer = nil
			r.call(t, "agent-key-2", caseCall(200, "ticket-7", "op-2"))
			if sent := r.proc.refundWrites() == 2; sent != tc.second {
				t.Fatalf("second taf, same request: sent %v, want %v", sent, tc.second)
			}
		})
	}
}

// recorded is the gateway's record of the call with operation id op.
func recorded(t *testing.T, s *invocation.Store, op string) invocation.Invocation {
	t.Helper()
	var key string
	if err := s.Pool().QueryRow(context.Background(), `SELECT key FROM gateway.invocations WHERE operation_id=$1`, op).Scan(&key); err != nil {
		t.Fatalf("no call %s: %v", op, err)
	}
	in, err := s.Get(context.Background(), key)
	if err != nil {
		t.Fatal(err)
	}
	return in
}
