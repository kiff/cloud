package gateway_test

import (
	"context"
	"encoding/json"
	"slices"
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
			hand := readTool("browse_hand_result")
			hand.InputSchema = json.RawMessage(`{"type":"object","properties":{"hand":{"type":"string"}}}`)
			r.gw.Catalog = catalog{onPlanque(governedRefund), onPlanque(readTool("get_account")), onPlanque(readTool("get_charge")), onPlanque(readTool("list_refunds")), onPlanque(hand)}
			r.gw.Relays = []string{"https://planque.example"}
			r.gw.Credentials = creds{"t1/issue_refund": "relay-transport", "t1/get_account": "relay-transport", "t1/get_charge": "relay-transport", "t1/list_refunds": "relay-transport", "t1/browse_hand_result": "relay-transport"}
			got := r.call(t, "agent-key", caseCall(200, "ticket-7", "op-held"))
			if !got.isError || r.proc.refundWrites() != 1 {
				t.Fatalf("isError=%v text=%q writes=%d", got.isError, got.text, r.proc.refundWrites())
			}
			if a := r.adjustment(t, "op-held"); a.Execution != tc.end {
				t.Fatalf("thune execution = %s, want %s", a.Execution, tc.end)
			}
			if tc.end == thune.ExecUnknown {
				// The person sends it from the hand: the refund's claim stays
				// unknown, for the vendor's own read to settle, never done on
				// planque's word alone.
				r.proc.handAnswer = handResult("hh_test1", "sent")
				r.callNamed(t, "browse_hand_result", map[string]any{"hand": "hh_test1"})
				if in := recorded(t, r.store, "op-held"); in.HeldEnd != "sent" {
					t.Fatalf("hand's end %q, want sent", in.HeldEnd)
				}
				if a := r.adjustment(t, "op-held"); a.Execution != thune.ExecUnknown {
					t.Fatalf("thune execution after sent = %s, want unknown", a.Execution)
				}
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

// handResult is planque's answer to browse_hand_result: the hand, and how it
// ended (planque chrome_hand.go, browseHandResult).
func handResult(hand, state string) json.RawMessage {
	return json.RawMessage(`{"content":[{"type":"text","text":"{}"}],"structuredContent":{"hand":"` + hand + `","state":"` + state + `"}}`)
}

// Invariant: a handed send ends where the person left it, and only on its own connection's word.
// Category: money
// Attack: a held send the person declines, or lets lapse, keeps its draw forever; or another connection's answer ends it
// Refused: planque's own answer for that hand, on the same grant, ends it once: declined or expired gives the draw back, sent keeps it
//
// The taf reads the person's answer with browse_hand_result, through KIFF.
// planque answers with the hand and its state; KIFF ends the held call by
// it, once. Waiting changes nothing, and an answer from another grant, or
// for another hand, never touches it.
func TestAHandsEndSettlesItsHeldCall(t *testing.T) {
	const grant, other = "https://planque.example/mcp/t1/grt_1", "https://planque.example/mcp/t1/grt_2"
	for _, tc := range []struct {
		name, url, hand, state, end string
		release                     bool
	}{
		{"declined", grant, "hh_test1", "declined", "declined", true},
		{"expired", grant, "hh_test1", "expired", "expired", true},
		{"sent", grant, "hh_test1", "sent", "sent", false},
		{"still waiting", grant, "hh_test1", "waiting", "", false},
		{"another grant's answer", other, "hh_test1", "declined", "", false},
		{"another hand", grant, "hh_test2", "declined", "", false},
		{"another tool's answer", grant, "hh_test1", "declined", "", false},
		{"an error answer", grant, "hh_test1", "declined", "", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			r := newRig(t)
			a := &reconciliationAPI{fakeAPI: r.api}
			onPlanque := func(tool gateway.Tool, url string) gateway.Tool {
				tool.Mode, tool.UpstreamURL, tool.Audience = gateway.ModeRelay, url, url
				return tool
			}
			read := gateway.Tool{Name: "browse_hand_result", InputSchema: json.RawMessage(`{"type":"object","properties":{"hand":{"type":"string"}}}`),
				UpstreamTool: "browse_hand_result", ReadOnly: true}
			if tc.name == "another tool's answer" {
				// Another planque read whose answer carries a hand and a state.
				read.UpstreamTool = "browse_page"
			}
			r.gw.API, r.gw.Relays = a, []string{"https://planque.example"}
			r.gw.Catalog = catalog{onPlanque(refundTool, grant), onPlanque(read, tc.url)}
			r.gw.Credentials = creds{"t1/issue_refund": "relay-transport", "t1/browse_hand_result": "relay-transport"}
			r.tool.answer = heldSend(true, false)
			r.call(t, "agent-key", amount(500, "op-held"))
			if in := recorded(t, r.store, "op-held"); in.ConnectionHeld != "held_send" || in.HeldHand != "hh_test1" {
				t.Fatalf("held %q, hand %q", in.ConnectionHeld, in.HeldHand)
			}
			r.tool.answer = handResult(tc.hand, tc.state)
			if tc.name == "an error answer" {
				// planque's error carrying a hand and a state never ends a hold.
				r.tool.answer = json.RawMessage(`{"isError":true,"content":[{"type":"text","text":"Refused by planque."}],"structuredContent":{"hand":"` + tc.hand + `","state":"` + tc.state + `"}}`)
			}
			r.callNamed(t, "browse_hand_result", map[string]any{"hand": tc.hand})
			in := recorded(t, r.store, "op-held")
			if in.HeldEnd != tc.end {
				t.Fatalf("held call ended %q, want %q", in.HeldEnd, tc.end)
			}
			a.mu.Lock()
			released := slices.Contains(a.releases, in.Key)
			a.mu.Unlock()
			if released != tc.release {
				t.Fatalf("releases %v, want the held call's: %v", a.releases, tc.release)
			}
			// Once: a second answer never changes how it ended.
			r.tool.answer = handResult(tc.hand, "sent")
			r.callNamed(t, "browse_hand_result", map[string]any{"hand": tc.hand})
			if again := recorded(t, r.store, "op-held"); again.HeldEnd != tc.end && tc.end != "" {
				t.Fatalf("ended again: %q, was %q", again.HeldEnd, tc.end)
			}
			// The store records an end once, whoever asks second.
			in = recorded(t, r.store, "op-held")
			want := in.HeldEnd
			if want == "" {
				want = "declined"
			}
			first, err := r.store.EndHeld(context.Background(), in.Key, "declined")
			if err != nil || first != (in.HeldEnd == "") {
				t.Fatalf("store's end: %v %v, want recorded only when none was", first, err)
			}
			if second, err := r.store.EndHeld(context.Background(), in.Key, "sent"); err != nil || second {
				t.Fatalf("store's second end: %v %v", second, err)
			}
			if again := recorded(t, r.store, "op-held"); again.HeldEnd != want {
				t.Fatalf("ended %q after two ends", again.HeldEnd)
			}
		})
	}
}

// Invariant: a call the connection stopped part of the way is kept with the connection's reason, and counts as before
// Category: failure-modes
// Attack: a form's steps ran, and the connection stopped before the press that may place an order: its person approved it, and reads
// that the app refused it and gave no reason; or it's kept as refused before anything was sent, and the Card gets its room back
// Refused: the code is kept as where it stopped, never as a refusal; no evidence of no effect, and nothing released
func TestACallStoppedPartOfTheWaySaysWhy(t *testing.T) {
	answer := func(by, sent string) json.RawMessage {
		return json.RawMessage(`{"content":[{"type":"text","text":"Refused by planque: no."}],"isError":true,"structuredContent":{"refused_by":"` + by + `","code":"may_place_an_order","sent":` + sent + `}}`)
	}
	for name, tc := range map[string]struct {
		answer           json.RawMessage
		url              string
		stopped, refusal string
		release          bool
	}{
		"after steps that ran":     {answer("connection", "true"), "https://planque.example/mcp/t1/grt_1", "may_place_an_order", "", false},
		"before anything":          {answer("connection", "false"), "https://planque.example/mcp/t1/grt_1", "", "may_place_an_order", true},
		"it doesn't say":           {answer("connection", `"true"`), "https://planque.example/mcp/t1/grt_1", "", "", false},
		"the app's own word":       {answer("app", "true"), "https://planque.example/mcp/t1/grt_1", "", "", false},
		"a server that isn't ours": {answer("connection", "true"), "https://vendor.example/mcp/t1/grt_1", "", "", false},
		"another account's grant":  {answer("connection", "true"), "https://planque.example/mcp/t2/grt_1", "", "", false},
	} {
		t.Run(name, func(t *testing.T) {
			r := newRig(t)
			a := &reconciliationAPI{fakeAPI: r.api}
			relay := refundTool
			relay.Mode, relay.UpstreamURL, relay.Audience = gateway.ModeRelay, tc.url, tc.url
			r.gw.API, r.gw.Catalog, r.gw.Relays = a, catalog{relay}, []string{"https://planque.example"}
			r.gw.Credentials = creds{"t1/issue_refund": "relay-transport"}
			r.tool.answer = tc.answer
			if got := r.call(t, "agent-key", amount(500, "op-stopped")); !got.isError || r.tool.count() != 1 {
				t.Fatalf("%+v, tool calls = %d", got, r.tool.count())
			}
			in := recorded(t, r.store, "op-stopped")
			if in.State != invocation.StateForwarded || in.ConnectionStopped != tc.stopped || in.ConnectionRefusal != tc.refusal {
				t.Fatalf("recorded %s, stopped %q, refusal %q; want stopped %q, refusal %q", in.State, in.ConnectionStopped, in.ConnectionRefusal, tc.stopped, tc.refusal)
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			if released := len(a.releases) > 0; released != tc.release {
				t.Fatalf("releases %v, want a release: %v", a.releases, tc.release)
			}
		})
	}
}
