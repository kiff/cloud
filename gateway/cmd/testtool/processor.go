package main

import (
	"encoding/json"
	"fmt"
	"log"
	"sync"

	"github.com/kiff/cloud/gateway/internal/mcp"
)

// processor is a payment processor's test mode behind one server
// (-processor): one account, one charge of 100.00 EUR (ch_1, in minor
// units), and the refunds made on it. A refund keeps the marker KIFF sends
// in its idempotency argument, and every read of the refunds lists it, so
// a refund's case can find what was already sent.
type processor struct {
	mu      sync.Mutex
	refunds []procRefund
	// reads count each read tool's calls; writes the refunds received.
	reads  map[string]int
	writes int
}

type procRefund struct {
	ID, Charge, Marker string
	Amount             int64
}

func newProcessor() *processor { return &processor{reads: map[string]int{}} }

// processorTools are the processor's tools as its server lists them.
var processorTools = []mcp.Tool{
	{Name: "get_account", Description: "Read the processor account", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: json.RawMessage(`{"type":"object","properties":{"idempotency_key":{"type":"string"}}}`)},
	{Name: "get_charge", Description: "Read a charge", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: json.RawMessage(`{"type":"object","properties":{"charge":{"type":"string"},"idempotency_key":{"type":"string"}},"required":["charge"]}`)},
	{Name: "list_refunds", Description: "List a charge's refunds", Annotations: &mcp.ToolAnnotations{ReadOnlyHint: true},
		InputSchema: json.RawMessage(`{"type":"object","properties":{"charge":{"type":"string"},"idempotency_key":{"type":"string"}},"required":["charge"]}`)},
	{Name: "issue_refund", Description: "Refund a charge",
		InputSchema: json.RawMessage(`{"type":"object","properties":{"charge":{"type":"string"},"amount":{"type":"integer"},"idempotency_key":{"type":"string"}},"required":["charge","amount"]}`)},
}

// call answers the processor's tools; false for any other name.
func (p *processor) call(name string, args json.RawMessage) (json.RawMessage, bool) {
	var a struct {
		Charge string `json:"charge"`
		Amount int64  `json:"amount"`
		Key    string `json:"idempotency_key"`
	}
	_ = json.Unmarshal(args, &a)
	answer := func(v any) (json.RawMessage, bool) {
		b, _ := json.Marshal(v)
		return mcp.TextResult(string(b), false), true
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	switch name {
	case "get_account":
		p.reads[name]++
		return answer(map[string]any{"id": "acct_e2e_1"})
	case "get_charge":
		p.reads[name]++
		if a.Charge != "ch_1" {
			return mcp.TextResult("no such charge: "+a.Charge, true), true
		}
		return answer(map[string]any{"id": a.Charge, "currency": "eur", "amount_captured": 10000, "disputed": false})
	case "list_refunds":
		p.reads[name]++
		data := []map[string]any{}
		for i := len(p.refunds) - 1; i >= 0; i-- { // newest first
			r := p.refunds[i]
			if r.Charge == a.Charge {
				data = append(data, map[string]any{"id": r.ID, "amount": r.Amount, "status": "succeeded", "metadata": map[string]any{"kiff_op": r.Marker}})
			}
		}
		return answer(map[string]any{"data": data})
	case "issue_refund":
		p.writes++
		r := procRefund{ID: fmt.Sprintf("re_%d", len(p.refunds)+1), Charge: a.Charge, Amount: a.Amount, Marker: a.Key}
		p.refunds = append(p.refunds, r)
		log.Printf("refund %s: %d on %s (marker %q)", r.ID, r.Amount, r.Charge, r.Marker)
		return answer(map[string]any{"id": r.ID, "amount": r.Amount, "status": "succeeded"})
	}
	return nil, false
}

// counts is what reached the processor, for GET /processor.
func (p *processor) counts() map[string]int {
	p.mu.Lock()
	defer p.mu.Unlock()
	out := map[string]int{"issue_refund": p.writes}
	for k, v := range p.reads {
		out[k] = v
	}
	return out
}
